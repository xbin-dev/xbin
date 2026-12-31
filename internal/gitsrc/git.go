package gitsrc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// Remote runs the network side of imports: what a source publishes, and a
// version of it fetched into a stage. Every git run is confined (D78) as
// POST /git/import's clone is: on the host's network, in a sandbox that
// sees the stage it works in and, read-only, the daemon's ~/.ssh — nothing
// else of the host. The remote is hostile: it chooses every byte git reads
// from it, so git is given nothing that would make it act on them beyond
// storing objects (hardening.go).
type Remote struct {
	// Root is the workspace root: stages live in Root/.xbin/imports.
	Root string
	// SSHDir is bound read-only at /root/.ssh for ssh addresses (its keys
	// and known_hosts); "" is the daemon's own ~/.ssh, when there is one.
	SSHDir string

	// MaxBytes is how much one operation may add to a stage (budget.go);
	// 0 is DefaultMaxBytes. Whoever makes the Remote sets it from the
	// checkpoint store's caps, which this package doesn't know.
	MaxBytes int64
	// PrivateHosts reports whether imports may be fetched from hosts that
	// aren't public (the workspace setting imports.privateHosts), asked at
	// every run; nil is no (net.go).
	PrivateHosts func() bool
	// AllowHosts is the hosts imports may be fetched from whatever their
	// addresses, and over http or git:// (the workspace setting
	// imports.allowHosts, its entries as wssettings.ParseAllowHost writes
	// them), asked at every run; nil is none (net.go).
	AllowHosts func() []string
	// Cgroup, when set and enabled, gives every run that talks to a remote
	// a cgroup leaf of its own, started straight into it, with a memory
	// ceiling and a process cap (netMemMax, netPidsMax): what the remote
	// sends is unpacked and checked by git, and how much memory that takes
	// is the remote's to drive. nil, a manager that isn't enabled, or no
	// isolation (a direct run is xbind's own child): no limit.
	Cgroup Leaves
	// SignIns is the workspace's store of sign-ins (D296, signin.go): asked
	// at every run that talks to a remote, for the address it dials. nil:
	// no run has one (https anonymous; ssh with SSHDir, as before).
	SignIns SignIns
	// KeyDir is where a run keeps an ssh sign-in's key while it runs
	// (keydir.go, SetKeyDir); "" refuses runs that need one.
	KeyDir string

	opMu sync.Mutex
	ops  map[string]*meter // the budget of the operation that holds each stage

	// test seams
	lookup       func(ctx context.Context, host string) ([]netip.Addr, error) // a host's addresses; nil = the resolver
	isolated     func() bool                                                  // tools run sandboxed; nil = confine.Isolated
	run          func(context.Context, confine.Cmd) (confine.Result, error)   // every tool run; nil = confine.Run
	env          []string                                                     // more environment for every run (GIT_SSL_NO_VERIFY for a TLS test server)
	lsRemoteMax  int                                                          // ls-remote's output bound; 0 = lsRemoteMax
	publishDepth int                                                          // how far back Publishes looks; 0 = publishDepth
	watchEvery   time.Duration                                                // how often a running fetch's stage is measured; 0 = watchEvery
}

// Leaves is the cgroup manager as a network run uses it (*cgroup.Manager,
// as the preview's renders use it).
type Leaves interface {
	Enabled() bool
	Prepare(name string, l cgroup.Limits) (*os.File, string, error)
	OOMKills(name string) int64
	Kill(name string) error
	Remove(name string)
}

// What a run that talks to a remote may use (Remote.Cgroup). Memory: git
// holds a pack's index and the objects it is resolving, which for a tile's
// worth of files (the budget, budget.go) stays well under this; a remote
// that drives it past is ended there. Processes and threads: git, its
// remote helper or ssh, and index-pack's threads.
const (
	netMemMax  = 2 << 30
	netPidsMax = 256
)

// New is a Remote for the workspace at root.
func New(root string) *Remote { return &Remote{Root: root} }

// run is one git run's shape.
type run struct {
	stage    string        // the stage it works in (GIT_DIR, bound read-write); "" for none
	readOnly bool          // the stage bound read-only
	net      string        // the address it talks to ("" none): its network is reach's to choose (net.go)
	timeout  time.Duration // 0: what ctx has left
	max      int           // stdout bound; 0 = listMax
	truncate bool          // keep the first max bytes, no error
	stdin    []byte
	env      []string
	sshOrder bool // the host's keys asked for in ssh's own order, not xbind's (hostKeyOrder)
}

// git runs git confined and answers its stdout; a failure's error is
// confine's (*confine.ExitError carrying git's stderr).
//
// A host may change one of the keys it is known by and keep another: github
// did in March 2023, its RSA key. ssh alone doesn't notice, as it asks for
// Ed25519 first, and xbind did not before it had an order of its own. So a
// run refused for the key asked for first is run once more in ssh's order,
// and the log says what was found.
func (r *Remote) git(ctx context.Context, o run, args ...string) ([]byte, error) {
	out, err := r.gitOnce(ctx, o, args...)
	var s *signInRun
	if errors.As(err, &s) && s.keyOrder != "" && hostKeyRefused(err) {
		o.sshOrder = true
		if out, err = r.gitOnce(ctx, o, args...); err == nil {
			log.Printf("imports: %s has changed one of the ssh host keys %s knows and was taken by another: compare them (bx import hostkey %s)", s.ref.Host, s.ref.words(), s.ref.ID)
		}
	}
	return out, err
}

// hostKeyRefused: ssh doesn't trust the key the host presented.
func hostKeyRefused(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "host key verification failed")
}

// gitOnce is one run of git's.
func (r *Remote) gitOnce(ctx context.Context, o run, args ...string) ([]byte, error) {
	argv := make([]string, 0, 1+2*len(gitConfig)+len(args))
	argv = append(argv, "git")
	for _, kv := range gitConfig {
		argv = append(argv, "-c", kv)
	}
	argv = append(argv, args...)
	c := confine.Cmd{
		Argv:      argv,
		Env:       append(append(append([]string(nil), gitEnv...), r.env...), o.env...),
		MaxOutput: o.max,
		Truncate:  o.truncate,
		Timeout:   o.timeout,
	}
	if c.MaxOutput == 0 {
		c.MaxOutput = listMax
	}
	if dl, ok := ctx.Deadline(); ok && (c.Timeout == 0 || time.Until(dl) < c.Timeout) {
		c.Timeout = time.Until(dl)
		if c.Timeout <= 0 {
			return nil, context.DeadlineExceeded
		}
	}
	if o.stdin != nil {
		c.Stdin = bytes.NewReader(o.stdin)
	}
	imports := r.importsDir()
	if o.stage != "" {
		// the stage is xbind's own, named from .xbin/imports (Cmd.Root): a
		// link in its place is never followed
		c.Root, c.Dir, c.ReadOnlyDir = imports, o.stage, o.readOnly // bind-ok: Root is .xbin/imports, xbind's own; the stage in it is walked from there, never through a link
		c.Env = append(c.Env, "GIT_DIR="+o.stage)
	} else {
		// no repository: an empty directory of xbind's, and git looks no
		// further up for one (a workspace root that is a repository would
		// lend its config to the run)
		empty, err := r.emptyDir()
		if err != nil {
			return nil, err
		}
		c.Root, c.Dir, c.ReadOnlyDir = imports, empty, true // bind-ok: Root is .xbin/imports, xbind's own, and .none an empty directory xbind made in it
		c.Env = append(c.Env, "GIT_CEILING_DIRECTORIES="+imports)
	}
	leaf := ""
	var auth *Auth // the workspace's sign-in this run has (signin.go), nil for none
	if o.net != "" {
		plan, err := r.place(ctx, o.net, true)
		if err != nil {
			return nil, err
		}
		network := plan.net
		c.Net = network
		if pins := plan.httpPins(); pins != nil { // the addresses judged, and no others (pins.go)
			at := 1 + 2*len(gitConfig)
			c.Argv = append(append(append([]string(nil), c.Argv[:at]...), pins...), c.Argv[at:]...)
		}
		if auth, err = r.signIn(ctx, o.net); err != nil {
			return nil, err
		}
		if auth != nil {
			if auth.Kind == KindSSH && !o.sshOrder {
				auth.keyOrder = r.hostKeyOrder(ctx, auth.knownHosts)
			}
			done, err := r.attach(&c, 1+2*len(gitConfig), auth, plan, o.net)
			if err != nil {
				return nil, err
			}
			defer done()
		} else if dir := r.sshDir(); dir != "" && network == confine.NetHost {
			// the daemon's ssh key and known_hosts are for the host's network:
			// a run through the relay talks https or git, and sees none of
			// them; nor does a run with a key of the workspace's
			c.Binds = append(c.Binds, sandbox.Bind{Src: dir, Dst: "/root/.ssh", RO: true}) // bind-ok: the daemon's own ~/.ssh (or the one its caller named), as /git/import binds it
		}
		if r.Cgroup != nil && r.Cgroup.Enabled() {
			dir, name, err := r.Cgroup.Prepare("import-git-"+util.RandomToken(6), cgroup.Limits{MemMax: netMemMax, MemHigh: -1, PidsMax: netPidsMax, NoSwap: true})
			if err != nil {
				return nil, fmt.Errorf("%w: the memory cap of a run that talks to a repository: %v", confine.ErrUnavailable, err)
			}
			c.Cgroup, leaf = dir, name
			defer func() {
				_ = dir.Close()
				_ = r.Cgroup.Kill(name)
				r.Cgroup.Remove(name)
			}()
		}
	}
	runCmd := r.run
	if runCmd == nil {
		runCmd = confine.Run
	}
	res, err := runCmd(ctx, c)
	if auth != nil {
		// nothing git printed reaches a reader with the secret in it
		res.Stdout, res.Stderr = auth.scrub(res.Stdout), auth.scrub(res.Stderr)
		auth.scrubErr(err)
		if err != nil {
			err = &signInRun{err: err, ref: auth.Ref, keyOrder: auth.keyOrder}
		}
	}
	if err != nil {
		if leaf != "" && r.Cgroup.OOMKills(leaf) > 0 {
			return res.Stdout, &Error{Kind: ErrUnreachable, err: ErrTooLarge,
				Msg: "git needed more memory than a fetch gets (" + confine.SizeWords(netMemMax) + ") for what the repository sent: it can't be imported."}
		}
		if ee := (*confine.ExitError)(nil); errors.As(err, &ee) && ee.Stderr == "" {
			ee.Stderr = strings.TrimSpace(string(res.Stdout))
		}
		return res.Stdout, err
	}
	return res.Stdout, nil
}

// importsDir holds every stage: Root/.xbin/imports.
func (r *Remote) importsDir() string { return filepath.Join(r.Root, ".xbin", "imports") }

// emptyDir is an empty directory of xbind's for runs that need no
// repository (ls-remote).
func (r *Remote) emptyDir() (string, error) {
	d := filepath.Join(r.importsDir(), ".none")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	return d, nil
}

func (r *Remote) sshDir() string {
	d := r.SSHDir
	if d == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		d = filepath.Join(home, ".ssh")
	}
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
		return ""
	}
	return d
}
