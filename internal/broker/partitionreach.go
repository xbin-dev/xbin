package broker

// partitionreach.go — which data namespace a request or a user partition's
// instance reaches in a partitioned scope (plans/partitions/03 §B.2, §B.4,
// §B.6; 04 §1-§2; 05 §2): the one decision, in reachRes and PartitionEnv.
// A resource of a scope no tile partitions is reached exactly as before;
// in a partitioned scope a shared resource ("shared": true | "read") is at
// today's keys, read-only for people's partitions when "read", and any
// other is per partition: a person's own, the global instance's at today's
// keys (PD-04, PD-05). Which partition a caller acts in is the identity
// plane's one answer (addressedPartitionSeam, F2's addressedPartition):
// another partitioned tile's person's partition reaches the same person's
// namespace only if they can read this tile and, with the workspace's
// partitionConsent policy on, consented (PD-13) — decided there, once, for
// calls and data alike.

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// partGlobalKey is the global partition's wire key (02 §1).
const partGlobalKey = "global"

// partReach is what the partition decision adds to a reach: the user
// partition whose namespace holds the resource (pkey, "" for today's keys),
// the partition the caller acts in on the scope ("" when it isn't
// partitioned), whether a user partition reaches a "read" resource, and the
// identity a partition namespace's ns.json records at its first write.
type partReach struct {
	pkey     string
	part     string
	readOnly bool
	who      *nsPartition
}

// ---- seams other packs fill ----

// partitionEdgeSeam counts one allowed cross-tile edge by tile from, acting
// in person userID's partition, to tile (or scope) to, in that partition's
// egress ledger (06 §6.1): Route's cross-tile partition calls
// (routePartition) and the data plane's authorized cross-scope reaches into
// the same person's namespace (countPartitionReach) — the one ledger seam,
// which the ledger plane fills (partitionledger.go). A no-op without it.
var partitionEdgeSeam = func(b *Broker, userID, from, to string) {}

// partitionIfaceEnvSeam adds a user partition's personal binds to its env
// (XBIN_IFACE_<SLOT> rows with personal: true, 05 §3). The bind-types
// plane (F15) fills it; until then a partition's env is EnvFor's alone.
var partitionIfaceEnvSeam = func(b *Broker, c *registry.Component, dep, part string, env []string) []string { return env }

// ---- the decision ----

// partReachRefusal is a request the partition decision refuses, with its
// status (403 unless said otherwise).
type partReachRefusal struct {
	status int
	msg    string
}

func (e *partReachRefusal) Error() string { return e.msg }

func refusePartition(status int, format string, a ...any) error {
	return &partReachRefusal{status: status, msg: fmt.Sprintf(format, a...)}
}

// partitionReach settles, in place, which namespace ra — found by reachRes
// for p — is in when its scope is partitioned (03 §B.2). Nothing changes
// for a scope whose root's recorded mode has no user partitions, nor for a
// cron resource (its jobs belong to their registrant). A root whose mode
// record can't be read refuses (F1: never fall back to today's keys), and
// so does one paused (pending or invalid): nothing of it runs.
func (b *Broker) partitionReach(p auth.Principal, ra *reach) error {
	scope := ra.rt.Scope
	root, isTile := b.Reg.Component(scope)
	if scope == "" || !isTile {
		return nil
	}
	if root.PartitionRecordUnknown() {
		return refusePartition(http.StatusConflict, "%s's partition mode can't be read: its data isn't reachable until an admin repairs it", scope)
	}
	if _, ok := b.Reg.PartitionedScope(scope); !ok || ra.res.Type == "cron" {
		return nil
	}
	if st, _, _ := root.PartitionState(); st.Held() {
		return refusePartition(http.StatusConflict, "%s is paused (its partition mode is %s): its data isn't reachable until a manager decides", scope, st)
	}
	part, err := b.reachPartition(p, scope, ra.own, sharedRes(ra.res))
	if err != nil {
		return err
	}
	ra.part = part
	user, isUser := strings.CutPrefix(part, "user:")
	switch {
	case part == partGlobalKey:
		return nil // today's keys: global's own data and every shared resource
	case !isUser || user == "":
		return refusePartition(http.StatusForbidden, "%s keeps each person's data apart: this credential reaches no partition of it", scope)
	case ra.res.Shared == registry.SharedAll:
		return nil
	case ra.res.Shared == registry.SharedRead:
		ra.readOnly = true
		return nil
	case ra.dep != b.scopePrimary(scope):
		return refusePartition(http.StatusForbidden, "%s's people's partitions run on its primary deployment only", scope)
	}
	pkey, uid, err := b.partitionKeyOf(user)
	if err != nil {
		return refusePartition(http.StatusForbidden, "%s: %s's partition: %v", scope, user, err)
	}
	ra.pkey = pkey
	ra.who = &nsPartition{User: user, UID: uid}
	return nil
}

// reachPartition is the partition p acts in on scope's root tile
// (partitionOf). A cross-scope reach by another tile's user partition is
// counted in its egress ledger once it is authorized (countPartitionReach,
// from allowAt), never here: the grant isn't checked yet.
//
// A shared resource ("shared": true | "read") is one copy for everyone, at
// today's keys: no person's data. Another tile's user partition reaches it
// on the grant and the person's read access on the scope, never their
// consent — which is about a person's own data (05 §2) — so the policy
// partitionConsent never changes a shared reach, and the prompts, the
// approval warning, the edges and the ledger leave shared resources out
// alike (partitionconsent.go, partitionledger.go).
func (b *Broker) reachPartition(p auth.Principal, scope string, own, shared bool) (string, error) {
	if shared && !own && p.Component != "" && p.Component != scope && !isDelivery(p) {
		cp, err := b.callerPartition(p)
		if err != nil {
			return "", err
		}
		if id, ok := cp.User(); ok {
			if err := b.personLive(id, scope); err != nil {
				return "", err
			}
			return string(cp), nil
		}
	}
	return b.partitionOf(p, scope, own)
}

// countPartitionReach counts, in the caller partition's egress ledger
// (06 §6.1), an authorized reach by another tile's user partition into
// the same person's namespace of a partitioned scope (03 §B.2) — through
// the one ledger seam, as Route counts calls.
func (b *Broker) countPartitionReach(p auth.Principal, ra reach) {
	user, isUser := strings.CutPrefix(ra.part, "user:")
	if ra.own || p.Component == "" || !isUser || user == "" || ra.pkey == "" {
		return
	}
	if _, isTile := b.Reg.Component(p.Component); isTile {
		partitionEdgeSeam(b, user, p.Component, ra.rt.Scope)
	}
}

// partitionOf is the partition p acts in on scope's root tile, counting
// nothing: on its own scope, the one its credential acts in on its own
// tile; anyone else's is the identity plane's answer for the root
// (addressedPartition, 02 §3): a person's own, the root token's global, a
// delivery's registration's, and another tile's own partition mapped onto
// this one (05 §1) — the same person's, when they can read it and, with
// partitionConsent on, consented; an unpartitioned caller's global, or a
// refusal without a global instance. One place settles each case.
func (b *Broker) partitionOf(p auth.Principal, scope string, own bool) (string, error) {
	if own {
		return addressedPartitionSeam(b, p, p.Component)
	}
	return addressedPartitionSeam(b, p, scope)
}

// errReadOnly is the refusal of a write by a user partition to a "read"
// resource (04 §1, S8).
func errReadOnly(rt resTarget) error {
	return refusePartition(http.StatusForbidden, "%s is read-only for people's partitions", rt)
}

// nsID is the data namespace ra reaches.
func (ra reach) nsID() nsID { return partNS(ra.rt.Scope, ra.dep, ra.pkey) }

// keys are ra's physical keys in the namespace it reaches.
func (b *Broker) reachKeys(ra reach) (resKeys, error) { return b.resKeysIn(ra.rt, ra.dep, ra.pkey) }

// nsEnterReach is nsEnter for the namespace ra reaches, for p: a writer's first
// write into a user partition's namespace records whose it is first, and
// its kv file is marked in use until release (the idle close skips it).
//
// A tile that was offloaded doesn't write its own data: what the archive has
// comes back over it when the tile is enabled. A page that is still open tries
// to, and so does a write that waited while the tile went.
func (b *Broker) nsEnterReach(w http.ResponseWriter, p auth.Principal, ra reach, want string) (release func(), ok bool) {
	release, ok = b.nsEnterOwn(w, ra, want)
	if st := b.Reg.LifecycleState(p.Component); ok && want == "writer" && ra.own && p.Component != "" && registry.IsOffloaded(st) {
		release()
		server.WriteError(w, http.StatusConflict, p.Component+" is "+st+": what it writes now would be lost when it is enabled. Enable it first", "/docs/protocol/tiles.md")
		return nil, false
	}
	return release, ok
}

func (b *Broker) nsEnterOwn(w http.ResponseWriter, ra reach, want string) (release func(), ok bool) {
	id := ra.nsID()
	if ra.pkey != "" && ra.who != nil && want == "writer" {
		if err := b.notePartitionNS(id, *ra.who); err != nil {
			server.WriteError(w, http.StatusInternalServerError, "the partition's data namespace: "+err.Error())
			return nil, false
		}
	}
	gate, ok := b.nsEnterID(w, id, want)
	if !ok || ra.pkey == "" {
		return gate, ok
	}
	k, err := id.keys()
	if err != nil {
		return gate, ok
	}
	done := b.usePartitionKV(k.NS)
	return func() { gate(); done() }, true
}

// writeNamespaceRefusal answers a request whose credential's deployment
// can't be reached (404 when it is gone), or which the partition decision
// refuses (its status); 403 otherwise.
func writeNamespaceRefusal(w http.ResponseWriter, err error) {
	var pr *partReachRefusal
	switch {
	case errors.Is(err, util.ErrNoDeployment):
		server.WriteError(w, http.StatusNotFound, err.Error(), "/docs/protocol.md")
	case errors.As(err, &pr):
		server.WriteError(w, pr.status, pr.msg, "/docs/partitions.md")
	default:
		server.WriteError(w, http.StatusForbidden, err.Error(), "/docs/auth.md")
	}
}

// ---- a user partition's instance ----

// PartitionEnv is the runner's env hook for an instance of partition part
// ("user:<id>" or "global"; "" is today's) of deployment dep of c
// (03 §B.4). The global instance's is DeploymentEnv's exactly. A user
// partition's is EnvFor's, the same canonical paths and ids in every
// partition (so its code is identical), plus its personal binds
// (partitionIfaceEnvSeam). What is behind the paths is HoldVolumes' to say.
func (b *Broker) PartitionEnv(c *registry.Component, dep, part string) []string {
	if part == "" || part == partGlobalKey {
		return b.DeploymentEnv(c, dep)
	}
	dep = cmp.Or(dep, util.MainDeployment)
	if user, ok := strings.CutPrefix(part, "user:"); ok && user != "" {
		if pkey, uid, err := b.partitionKeyOf(user); err != nil {
			slog.Warn("partitions: no data namespace for the partition", "tile", c.Path, "partition", part, "err", err)
		} else {
			b.notePartitionStart(c.Path, dep, part, pkey, uid) // the partition's record (partitionrecords.go)
		}
	}
	c = b.viewIn(c, dep)
	return partitionIfaceEnvSeam(b, c, dep, part, b.EnvFor(c))
}

// PartitionEncryptionHoldReason is DeploymentHoldReason for
// user partition part of deployment dep of tile (03 §B.6): its own
// namespace held or left partial, or a resource it reaches that can't be
// served while the vault is as it is. "" when it may start. For "" and
// "global" it is the deployment's.
func (b *Broker) PartitionEncryptionHoldReason(tile, dep, part string) string {
	pkey, _, err := b.startPartition(part)
	if err != nil {
		return "is held: " + err.Error()
	}
	return b.holdReasonIn(tile, cmp.Or(dep, util.MainDeployment), pkey)
}
