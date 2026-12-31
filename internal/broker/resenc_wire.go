package broker

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/jsonc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/vault"
)

// Encryption-at-rest for resource data (plans/vault-data.md). There is no
// plaintext resource path: file-backed resources (filesystem/sqlite/blob) are
// ALWAYS stored as a per-resource gocryptfs mount keyed by a vault subkey, and
// kv values are ALWAYS envelope-encrypted per bucket. When encryption can't run
// (no gocryptfs binary, or the vault is sealed/absent) the resource is
// unavailable — the component that uses it is held — never silently plaintext.
//
// A volume is mounted by whoever uses it, for as long as he does and a while
// after (volumes.go, internal/resenc). Neither a boot, an unseal nor a save
// mounts one.

// initResEnc builds the resource-encryption manager and clears any stale mounts
// left by a previous xbind. Called from New (after the barrier is opened).
func (b *Broker) initResEnc() {
	bin := resenc.Resolve()
	b.resenc = resenc.New(b.Reg.Root, bin, b.barrier.DeriveKey)
	b.resenc.OnEvent = b.volumeEvent // volumeevents.go
	b.resenc.RecoverStale()
	b.resenc.WatchIdle() // until Close: who has a volume says so (volumes.go)
	if bin == "" {
		slog.Warn("resource encryption: gocryptfs not found — a component that uses a filesystem/sqlite/blob resource will be HELD until it's available (build it via `make build`, or set XBIN_GOCRYPTFS)")
	}
}

// fileBackedType: resource types stored as a gocryptfs mount (a dir on disk).
// kv is the exception — it lives in the shared bbolt db and is envelope-encrypted
// per bucket instead.
func fileBackedType(t string) bool {
	switch t {
	case "filesystem", "sqlite", "blob":
		return true
	}
	return false
}

// resLabel is the stable key-derivation / mount identity for a resource.
func resLabel(scopeKey, name string) string { return scopeKey + "/" + name }

// resSingleTenant decides whether a file-backed resource is mounted in
// gocryptfs single-tenant mode (hack/gocryptfs-patches/): filesystem
// resources of a scope hosting a cap:containers component. A container layer
// store needs full uid/mode/whiteout round-trip, which a normal unprivileged
// gocryptfs mount structurally cannot give (the daemon is the I/O actor);
// single-tenant mode virtualizes that identity into encrypted xattrs and
// skips in-mount permission checks — sound here because a scoped resenc
// mount serves exactly that scope's sandboxes, which already share the
// resource rw. Conservative on purpose: never workspace-level resources,
// never sqlite/blob.
func (b *Broker) resSingleTenant(scope, rtype string) bool {
	if rtype != "filesystem" || scope == "" {
		return false
	}
	for _, g := range b.Reg.Workspace().Grants { // the grant is never implied: who has it has a row
		if g.Target != ContainersCap {
			continue
		}
		if c, ok := b.Reg.Component(g.From); ok && c.Scope == scope && b.ContainersFor(c) {
			return true
		}
	}
	return false
}

// resType looks up a declared resource's type ("" when unknown).
func (b *Broker) resType(scope, name string) string {
	if scope == "" {
		if r, ok := b.Reg.Workspace().Resources[name]; ok {
			return r.Type
		}
		return ""
	}
	if sm, ok := b.Reg.Scope(scope); ok {
		if r, ok := sm.Resources[name]; ok {
			return r.Type
		}
	}
	return ""
}

// encryptionReady reports whether a volume can mount now: gocryptfs present
// and a vault configured and unsealed.
func (b *Broker) encryptionReady() bool { return b.volumesDown() == "" }

// resMount returns the decrypted mount of a file-backed resource: the path
// handed to a same-scope backend for a filesystem resource, and the one
// blobAccess serves. With sqlite, the .sqlite file inside the mount.
func (b *Broker) resMount(k resKeys, sqlite bool) string {
	dir := b.resenc.MountDir(k.DirKey, k.Name)
	if sqlite {
		return filepath.Join(dir, k.Name+".sqlite")
	}
	return dir
}

// fsResPath is resMount of main's keys for scope's resource name: "" for a
// name the key function refuses, which is never provisioned.
func (b *Broker) fsResPath(scope, name string, sqlite bool) string {
	k, err := b.resKeys(resTarget{Scope: scope, Name: name}, util.MainDeployment)
	if err != nil {
		return ""
	}
	return b.resMount(k, sqlite)
}

// EncryptionHold reports whether the tile's primary may not start because the
// data it depends on isn't accessible: a file or kv resource while the vault
// is sealed or gocryptfs is missing, or data that an act is changing. Whether
// its volumes can be mounted is no part of it: a start finds that out, and one
// that failed for it keeps nobody from trying again.
func (b *Broker) EncryptionHold(comp string) bool { return b.EncryptionHoldReason(comp) != "" }

// EncryptionHoldReason is why EncryptionHold holds comp ("" when it doesn't):
// what a refused call to its backend says, instead of a bare "not enabled".
func (b *Broker) EncryptionHoldReason(comp string) string {
	return b.deploymentHoldReason(comp, b.primaryOf(comp))
}

// DeploymentEncryptionHold is EncryptionHold for deployment dep of tile, per
// data namespace (08-data §3.6): each resource its uses name resolves in the
// namespace dep reaches (its own scope's in dep's, any other in the scope
// primary's), against that namespace's declared set (D127n).
func (b *Broker) DeploymentEncryptionHold(tile, dep string) bool {
	return b.deploymentHoldReason(tile, dep) != ""
}

// deploymentHoldReason is why DeploymentEncryptionHold holds deployment dep
// of tile ("" when it doesn't).
func (b *Broker) deploymentHoldReason(tile, dep string) string {
	return b.holdReasonIn(tile, dep, "")
}

// holdReasonIn is deploymentHoldReason for user partition pkey of dep ("" is
// the deployment's own): its own scope's resources that aren't shared are in
// the partition's namespace (plans/partitions/03 §B.6).
func (b *Broker) holdReasonIn(tile, dep, pkey string) string {
	c, ok := b.Reg.Component(tile)
	if !ok {
		return ""
	}
	return b.holdReasonOf(c, dep, pkey)
}

// dataHeld reports whether an act on data has the namespaces of deployment
// dep of c, or of person pkey's partition of it, or left one partial. A
// person's partition also waits for an act on the namespace its shared
// resources are in (dep's own, at today's keys).
func (b *Broker) dataHeld(c *registry.Component, dep, pkey string) bool {
	if pkey == "" {
		return b.nsHeld(c.Path, c.Scope, dep)
	}
	return c.Scope != "" && (b.nsStartBlockedID(partNS(c.Scope, dep, pkey)) != nil || b.nsStartBlocked(c.Scope, dep) != nil)
}

// holdReasonOf is holdReasonIn for component c, the registry's own or the
// view of a checkpoint that is about to start (PrepareStart), whose own code
// says what it uses and declares.
//
// It only answers. Every request to the tile asks it, also those to a backend
// that runs, some of them under a lock of the runner: it mounts nothing, waits
// for nothing and looks into no view. So it can't say whether a volume will
// mount: who starts finds that out (HoldVolumes).
func (b *Broker) holdReasonOf(c *registry.Component, dep, pkey string) string {
	dep = cmp.Or(dep, util.MainDeployment)
	if b.dataHeld(c, dep, pkey) {
		return "is held: " + errDataHeld.Error()
	}
	down := b.volumesDown()
	sealedVault := b.barrier != nil && b.barrier.Initialized() && b.barrier.Sealed()
	for _, u := range b.usedBy(c, dep) {
		rt, res, ok := b.envTarget(c, dep, u.Target)
		if !ok {
			continue
		}
		switch {
		case fileBackedType(res.Type):
			ns := partNS(rt.Scope, dep, pkey)
			if rt.Scope == "" || rt.Scope != c.Scope {
				ns = nsOf(rt.Scope, b.scopePrimary(rt.Scope))
			} else if sharedRes(*res) {
				ns.pkey = "" // today's volume
			}
			if _, err := b.resKeysIn(rt, ns.dep, ns.pkey); err != nil {
				return "is held: it uses the encrypted resource " + u.Target + ", whose name is refused" // never mounted
			}
			if down != "" {
				return "is held: it uses the encrypted resource " + u.Target + ", and " + down
			}
		case res.Type == "kv":
			if sealedVault { // can't decode kv values while sealed
				return "is held: it uses the kv resource " + u.Target + ", and the vault is sealed"
			}
		}
	}
	return ""
}

// nsVolume recovers the scope and deployment of a volume's directory key
// beyond main, ".deployments/<escS>/<d>/fs"; false for any other key.
func nsVolume(dirKey string) (scope, dep string, ok bool) {
	rest, ok := strings.CutPrefix(dirKey, deploymentsLevel+"/")
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 3 || parts[2] != "fs" || !util.DeploymentNameOK(parts[1]) {
		return "", "", false
	}
	scope, ok = unescS(parts[0])
	return scope, parts[1], ok
}

// SealResources stops the components that depend on file resources and unmounts
// every decrypted view, so a sealed vault leaves only ciphertext on disk. Called
// from the seal API after the barrier is sealed. A tile stops when any of its
// deployments addresses a file-backed volume; StopBackend stops every
// deployment of it. The tile sandboxes with a resource mounted are stopped
// too, and waited for, before the views go: a sandbox's bind would keep one
// alive (tilesbx_hooks.go). A view still in use then is detached and its
// gocryptfs ended (resenc.UnmountAll); one that would not end is the
// error, logged here and answered by the seal (resourcesError).
func (b *Broker) SealResources() error {
	if b.resenc == nil {
		return nil
	}
	b.sealSandboxes()
	if b.StopBackend != nil {
		var stopped sync.WaitGroup // all at once: each may take some seconds to end
		for _, c := range b.Reg.Components() {
			_, deps := b.deploymentsOf(c.Path)
			if slices.ContainsFunc(deps, func(dep string) bool { return b.componentUsesFileRes(c, dep) }) {
				stopped.Go(func() { b.StopBackend(c.Path) })
			}
		}
		stopped.Wait()
	}
	if err := b.resenc.UnmountAll(); err != nil {
		slog.Error("vault seal: a resource's decrypted view could not be ended", "err", err)
		return err
	}
	return nil
}

// componentUsesFileRes reports whether deployment dep of c addresses a
// file-backed resource.
func (b *Broker) componentUsesFileRes(c *registry.Component, dep string) bool {
	for _, u := range b.usedBy(c, dep) {
		if _, res, ok := b.envTarget(c, dep, u.Target); ok && fileBackedType(res.Type) {
			return true
		}
	}
	return false
}

// eachMainVolume calls fn for every volume that main's namespaces declare, the
// workspace's and its scopes', each as main's own code does (declaredFrom).
func (b *Broker) eachMainVolume(fn func(scope, typ string, k resKeys)) {
	do := func(scope string, resources map[string]registry.Resource) {
		for name, res := range resources {
			if !fileBackedType(res.Type) {
				continue
			}
			if k, err := b.resKeys(resTarget{Scope: scope, Name: name}, util.MainDeployment); err == nil { // (a refused name has none)
				fn(scope, res.Type, k)
			}
		}
	}
	do("", b.Reg.Workspace().Resources)
	for scope, sm := range b.Reg.Scopes() {
		if b.inertSealedScope(scope) || b.scopeHeldForDelete(scope) {
			continue // a sealed tile no one has used yet; data that is moving into or out of the holding area
		}
		res, _ := b.declaredFrom(scope, sm, util.MainDeployment)
		do(scope, res)
	}
}

// tryMount mounts an empty volume of xbind's own for a moment, if any tile has
// files or a database: a server that allows no such mounts says so in the log
// at the unseal, and not only once somebody opens a tile.
func (b *Broker) tryMount() {
	any, single := false, false
	b.eachMainVolume(func(scope, typ string, _ resKeys) { any, single = true, single || b.resSingleTenant(scope, typ) })
	if any && b.resenc.Probe(false) == nil && single { // (a container store needs a line of /etc/fuse.conf as well)
		_ = b.resenc.Probe(true)
	}
}

// ---- tile deployments: each namespace's declarations and volumes ----

// DeploymentEnv is the runner's EnvFor hook (runner.DeploymentHooks): the env
// of deployment dep's generation of c, its view, is EnvFor's, the same values
// in every deployment for every resource both declare (D127j). main's remap is
// nil: every resource path is backed by itself. Every other deployment's says
// what backs each folder its env names in dep's namespace (volumesOf). A
// workspace-level filesystem or sqlite resource of a workspace-scope tile is an
// edge: main's data at its own path for the primary (D127a), no bind at all
// for the others, whose env var stays (D127o). It mounts nothing: HoldVolumes
// does, and answers the same.
func (b *Broker) DeploymentEnv(c *registry.Component, dep string) ([]string, map[string]runner.ResBind) {
	dep = cmp.Or(dep, util.MainDeployment)
	c = b.viewIn(c, dep)
	env := b.EnvFor(c)
	if dep == util.MainDeployment {
		return env, nil
	}
	if c.Scope != "" {
		if _, err := b.declaredIn(c.Scope, dep); err != nil {
			slog.Warn("resources: not provisioned", "tile", c.Path, "deployment", dep, "err", err)
		}
	}
	uses, _ := b.volumesOf(c, dep, "") // (a folder without an entry ends its start)
	return env, remapOf(uses)
}

// remapOf is what backs the folders of uses, by their paths.
func remapOf(uses []volumeUse) map[string]runner.ResBind {
	out := map[string]runner.ResBind{}
	for _, u := range uses {
		out[u.path] = u.bind
	}
	return out
}

// declaredIn is D(scope, dep), the resources scope's data namespace in
// deployment dep has (08-data §6.7) (D127n); declaredFrom reads it.
func (b *Broker) declaredIn(scope, dep string) (map[string]registry.Resource, error) {
	if scope == "" {
		return b.Reg.Workspace().Resources, nil // for every deployment: never split
	}
	sm, _ := b.Reg.Scope(scope)
	return b.declaredFrom(scope, sm, dep)
}

// declaredFrom is D(scope, dep) for the scope whose registry manifest is sm,
// read from the code that owns scope's declarations for dep:
//   - a scope no tile roots (a plain directory): its scope.json, for every
//     deployment;
//   - a scope rooted by tile R: the registry's for R's primary, for a
//     deployment R doesn't have (a sibling's, which shares the primary's
//     declarations), and always for a tile without a record; that is R's
//     primary's code, its checkpoint's scope.json while pinned. For another
//     deployment of R, that deployment's own code (deploymentDeclares).
//
// Beyond main a name must also pass the namespace name rule, and at most
// maxNSResources are declared, in name order; the error names what was
// skipped, or why nothing is declared. The map is never to be written.
func (b *Broker) declaredFrom(scope string, sm *registry.ScopeManifest, dep string) (map[string]registry.Resource, error) {
	return b.declaredAs(scope, sm, dep, "")
}

// declaredAs is declaredFrom with the root tile's code named: the checkpoint
// materialized at codeRoot, whatever dep's record says it runs; "" is what
// the record says.
func (b *Broker) declaredAs(scope string, sm *registry.ScopeManifest, dep, codeRoot string) (map[string]registry.Resource, error) {
	if sm == nil {
		return nil, nil
	}
	if !b.Reg.HoldsScopeKey(scope) {
		// A scope whose data key another scope holds (D118; a tile named
		// xbin~<name> beside the sealed component xbin/<name>) declares
		// nothing — in any deployment: the registry empties its primary's
		// set, and a deployment's own scope.json, read below, must not
		// bring the names back over the holder's data.
		return nil, nil
	}
	dep = cmp.Or(dep, util.MainDeployment)
	res := sm.Resources
	if codeRoot != "" {
		var err error
		if res, err = checkpointDeclares(codeRoot); err != nil {
			return nil, err
		}
	} else if root, isTile := b.Reg.Component(scope); isTile && dep != b.primaryOf(scope) && b.hasDeployment(scope, dep) {
		var err error
		if res, err = b.deploymentDeclares(root, dep); err != nil {
			return nil, err
		}
	}
	if dep == util.MainDeployment {
		return res, nil
	}
	names := make([]string, 0, len(res))
	for n := range res {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make(map[string]registry.Resource, min(len(names), maxNSResources))
	var refused, over []string
	for _, n := range names {
		switch {
		case !mainResNameOK(n) || !nsResNameOK(n):
			refused = append(refused, strconv.Quote(n))
		case len(out) == maxNSResources:
			over = append(over, n)
		default:
			out[n] = res[n]
		}
	}
	var errs []error
	if len(refused) > 0 {
		errs = append(errs, fmt.Errorf("resource names %s in %s/scope.json are not plain relative paths: not provisioned for %q",
			strings.Join(refused, ", "), scope, dep))
	}
	if len(over) > 0 {
		errs = append(errs, fmt.Errorf("%s/scope.json declares %d resources for %q, over the %d a deployment beyond main takes: %s not provisioned",
			scope, len(res), dep, maxNSResources, strings.Join(over, ", ")))
	}
	return out, errors.Join(errs...)
}

// deploymentDeclares is what deployment dep of the scope root tile c declares
// in its own code's scope.json: its checkpoint's, read beneath the
// materialized tree and checked (registry.ReadCheckpoint), or the work tree's
// while it follows it. Nothing, with the reason, when its code can't be
// read: never another deployment's declarations in its place.
func (b *Broker) deploymentDeclares(c *registry.Component, dep string) (map[string]registry.Resource, error) {
	if b.DeploymentCodeRoot == nil {
		return nil, fmt.Errorf("%s: deployment %q's code can't be read without the deployments plane", c.Path, dep)
	}
	root, pinned, err := b.DeploymentCodeRoot(c, dep)
	switch {
	case err != nil:
		return nil, err
	case pinned:
		return checkpointDeclares(root)
	}
	return workTreeDeclares(b.Reg.Root, c.Path)
}

// declaredFiles caches the scope.json declarations read from deployments'
// code, by the tree they were read from: a checkpoint's materialized tree
// never changes; a work tree's file is read again when its size or
// modification time moves.
var declaredFiles struct {
	sync.Mutex
	m map[string]declaredFile
}

type declaredFile struct {
	size int64
	mod  time.Time
	res  map[string]registry.Resource
	uses []registry.Use // a checkpoint's: what its xbin.json uses
	err  error          // the names it refused
}

// declaredFilesMax bounds the cache; a full one starts afresh.
const declaredFilesMax = 256

func cachedDeclares(key string, size int64, mod time.Time) (declaredFile, bool) {
	declaredFiles.Lock()
	defer declaredFiles.Unlock()
	f, ok := declaredFiles.m[key]
	return f, ok && f.size == size && f.mod.Equal(mod)
}

func cacheDeclares(key string, f declaredFile) {
	declaredFiles.Lock()
	defer declaredFiles.Unlock()
	if declaredFiles.m == nil || len(declaredFiles.m) >= declaredFilesMax {
		declaredFiles.m = map[string]declaredFile{}
	}
	declaredFiles.m[key] = f
}

// checkpointDeclares is the resources the checkpoint materialized at root
// declares: none when it has no scope.json; an error, and nothing, when its
// files can't be read or checked. A failed read isn't cached.
func checkpointDeclares(root string) (map[string]registry.Resource, error) {
	f, err := checkpointDeclared(root)
	return f.res, err
}

// checkpointDeclared is checkpointDeclares with what its xbin.json uses.
func checkpointDeclared(root string) (declaredFile, error) {
	key := "checkpoint\x00" + root
	if f, ok := cachedDeclares(key, 0, time.Time{}); ok {
		return f, nil
	}
	pc, err := registry.ReadCheckpoint(root)
	if err != nil {
		return declaredFile{}, err
	}
	f := declaredFile{uses: pc.Manifest.Uses}
	if pc.Scope != nil {
		f.res = pc.Scope.Resources
	}
	cacheDeclares(key, f)
	return f, nil
}

// workTreeDeclares is the resources the scope.json in the work tree of the
// tile at path tile declares, opened beneath it so a symlink never leads
// out of the tile,
// parsed as the registry parses it, each name outside the registry's rule
// dropped (D118) and named in the error. Nothing, with the reason, when it
// can't be read or doesn't parse.
func workTreeDeclares(root, tile string) (map[string]registry.Resource, error) {
	const cantRead = "the work tree's scope.json %s: nothing is provisioned from it"
	// the tile's directory reached from the workspace root without a link (a
	// nested tile's sits in its parent's writable tree: swapped for a link,
	// another tile's scope.json must not decide what is provisioned here)
	dir := filepath.Join(root, filepath.FromSlash(tile))
	f, err := fsutil.OpenIn(root, filepath.FromSlash(tile), "scope.json")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, fsutil.ErrEscapes):
		return nil, fmt.Errorf(cantRead, "leaves the tile through a symlink")
	case err != nil:
		return nil, fmt.Errorf(cantRead, "can't be read")
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return nil, nil
	}
	key := "worktree\x00" + dir
	if c, ok := cachedDeclares(key, fi.Size(), fi.ModTime()); ok {
		return c.res, c.err
	}
	data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf(cantRead, "can't be read")
	case len(data) > 1<<20:
		return nil, fmt.Errorf(cantRead, "is larger than 1 MiB")
	}
	var sm registry.ScopeManifest
	if err := jsonc.Unmarshal(data, &sm); err != nil {
		return nil, fmt.Errorf(cantRead, "does not parse")
	}
	var bad []string
	for n := range sm.Resources {
		if !registry.ValidResourceName(n) {
			bad = append(bad, strconv.Quote(n))
			delete(sm.Resources, n)
		}
	}
	c := declaredFile{size: fi.Size(), mod: fi.ModTime(), res: sm.Resources}
	if len(bad) > 0 {
		sort.Strings(bad)
		c.err = fmt.Errorf("resource names %s in the work tree's scope.json are not allowed (%s): not provisioned",
			strings.Join(bad, ", "), registry.ResourceNameRule)
	}
	cacheDeclares(key, c)
	return c.res, c.err
}

// kv values carry a 1-byte storage tag so the store is self-describing and can
// hold a mix of encrypted and (dev/insecure) plaintext values:
//
//	0x01 | nonce||ciphertext   — encrypted with DeriveKey(<label>): the
//	                             resource's resKeys.KVLabel, "kv:<bucket>" in
//	                             main, the namespace's own beyond it
//	0x00 | plaintext           — stored while no barrier was configured
//	(anything else)            — legacy untagged plaintext (returned as-is)
const (
	kvTagPlain = 0x00
	kvTagEnc   = 0x01
)

// encodeKV wraps a kv value for storage under label (resKeys.KVLabel),
// encrypting it whenever a barrier is configured. Returns vault.ErrSealed
// when the barrier is sealed.
func (b *Broker) encodeKV(label string, val []byte) ([]byte, error) {
	if b.barrier != nil && b.barrier.Initialized() {
		ct, err := b.barrier.EncryptFor(label, val)
		if err != nil {
			return nil, err
		}
		return append([]byte{kvTagEnc}, ct...), nil
	}
	return append([]byte{kvTagPlain}, val...), nil
}

// decodeKV unwraps a kv value stored under label, decrypting when tagged
// encrypted: a value moved to another resource or namespace fails closed.
func (b *Broker) decodeKV(label string, raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	switch raw[0] {
	case kvTagEnc:
		if b.barrier == nil {
			return nil, vault.ErrSealed
		}
		return b.barrier.DecryptFor(label, raw[1:])
	case kvTagPlain:
		return raw[1:], nil
	default:
		return raw, nil // legacy untagged
	}
}
