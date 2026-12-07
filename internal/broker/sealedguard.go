package broker

// sealedguard.go — where a sealed component is kept sealed (D227).
//
// The route gate (server/sealedclass.go) is the early, friendly answer; it
// reads a request beside its handler and is not what the rule rests on.
// The rule is refused where the work is done, on the value the code acts
// on. Two rules, each with one helper:
//
//   - What is a sealed component's own — its resources, its secrets, its
//     registrations, its status — is used by its backend alone: the
//     instance credential xbind gave that backend (sealedActor). Not an
//     admin, not the root token, not another tile, and not its own page:
//     a frame token of a sealed component is a viewer's (server/sealed.go).
//     Checked in allowRes and allowAt (every kv, blob and bus use, the
//     events socket's bus filter included), vaultAccess, and the cron and
//     bus registration handlers and their restore path.
//
//   - What does not exist for a sealed component is refused for everyone
//     (sealedNone): a grant from, on or into one (grantMutation, and the
//     workspace file's writer, registry.MutateWorkspace, which takes no
//     such row); a binding to one, or of one beyond what its table entry
//     allows (validateBinding); an owner (users.Store.SetOwner); a
//     deployment, a checkpoint or a record (deployments.Plane.judge and
//     its record writer); its source (component, prTarget,
//     requireCodeRead, codeGrantAllows, and the editor's write:
//     apiCodeFileWrite, codeWriteRefusal); a partition switch, review or
//     consent; a clone, a template instance, an import; an interface
//     instance, an ingress host, a chrome flag; a single file out of its
//     backup; a restore from an archive xbind can't authenticate.
//
// internal/boot's TestSealedBoundaryWithoutTheGate drives every Refused
// and Self row of the route table with the gate off and expects each of
// these to answer.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// sealedActor reports whether p acts as the sealed component comp: its
// backend's instance credential, or xbind acting for it (the principal
// xbind itself builds for a delivery's checks carries no Via; no credential
// authenticates to one).
func sealedActor(p auth.Principal, comp string) bool {
	return comp != "" && p.Component == comp && (p.Via == "instance" || p.Via == "")
}

// sealedViewer reports the principal of a sealed component's frame token
// (or of its origin's cookie): a viewer of its page. The server turns such
// a credential away from everything but the component's own backend
// (server.sealedViewerAllowed); here, where a principal's component
// becomes authority — a grant's role, a call's role — it has none, so the
// release's grants to a sealed component are its backend's alone to use
// whatever entry a request came through (the events socket's bus filter
// passes that entry check by design).
func sealedViewer(p auth.Principal) bool {
	return p.Via == "frame" && util.SealedPath(p.Component)
}

// componentNamed reports whether name is a component's path as xbind
// stores one: written canonically (util.CanonPath), and either a workspace
// component path by shape or a registered sealed component. What takes a
// component's name to keep — a registration, a restore — asks this first:
// "/xbin/x" would otherwise be stored as a component of its own and
// resolved, calls later, into the sealed one (a cron row's delivery goes
// to /api/<component>/…).
func (b *Broker) componentNamed(name string) bool {
	if name == "" || util.CanonPath(name) != name {
		return false
	}
	if util.SealedPath(name) {
		c, ok := b.Reg.Component(name)
		return ok && c.Sealed
	}
	return util.ComponentPathOK(name)
}

// sealedError is a refusal about a sealed component; Status is what a
// handler answers.
type sealedError struct {
	Status int
	Msg    string
}

func (e *sealedError) Error() string { return e.Msg }

// sealedOwn refuses p on what is the sealed component's own when name — a
// component path, a path below one, or a res:/code: target — lies in the
// sealed namespace and p is not that component's backend. nil for
// everything outside the namespace.
func sealedOwn(p auth.Principal, name, what string) error {
	if !util.SealedTarget(name) {
		return nil
	}
	if comp := sealedComponentOf(name); sealedActor(p, comp) {
		return nil
	}
	return &sealedError{Status: http.StatusForbidden, Msg: util.SealedRefusal(sealedShown(name), what)}
}

// sealedNone refuses name for an operation that doesn't exist for a sealed
// component, whoever asks. nil outside the sealed namespace.
func sealedNone(name, what string) error {
	if !util.SealedTarget(name) {
		return nil
	}
	return &sealedError{Status: http.StatusBadRequest, Msg: util.SealedRefusal(sealedShown(name), what)}
}

// sealedComponentOf is the sealed component a name in the namespace
// belongs to: "xbin/<name>", from a path, a path below it, or a target.
func sealedComponentOf(name string) string {
	name = util.CanonPath(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(name), "res:"), "code:"))
	rest, ok := strings.CutPrefix(name, util.SealedPrefix)
	if !ok {
		return ""
	}
	first, _, _ := strings.Cut(rest, "/")
	first, _, _ = strings.Cut(first, "#")
	return util.SealedPrefix + first
}

func sealedShown(name string) string { return strings.Trim(strings.TrimSpace(name), "/") }

// sealedRefused writes err when it is a sealed refusal (or a workspace
// file's refusal of a sealed row) and reports whether it did.
func sealedRefused(w http.ResponseWriter, err error) bool {
	var se *sealedError
	var row *registry.SealedRowError
	switch {
	case errors.As(err, &se):
		server.WriteError(w, se.Status, se.Msg, server.SealedDocs)
	case errors.As(err, &row):
		server.WriteError(w, http.StatusBadRequest, row.Error(), server.SealedDocs)
	default:
		return false
	}
	return true
}

// sealedBinding is validateBinding's rule for sealed components: one is
// never the provider of a binding; and its own slots are the ones its
// release declares, bound to the slot's default provider or one the table
// names — who a sealed component talks to is the release's decision, a
// model provider reads what people say to it
// (registry.SealedCode.BindingAllowed; the workspace file's writer refuses
// such a row again).
func (b *Broker) sealedBinding(comp, slot string, refs []string) error {
	for _, ref := range refs {
		if util.SealedPath(ref) {
			return errors.New(util.SealedRefusal(ref, "it is never the provider of a binding"))
		}
	}
	if !util.SealedPath(comp) {
		return nil
	}
	if strings.HasPrefix(slot, "@") {
		return errors.New(util.SealedRefusal(comp, "only the interface slots its release declares are bound (its backups go to the workspace's archiver)"))
	}
	for _, ref := range refs {
		if !b.Reg.SealedBindingAllowed(comp, slot, ref) {
			return errors.New(util.SealedRefusal(comp, fmt.Sprintf("its release names the providers its %s slot may be bound to, and %s is not one", slot, ref)))
		}
	}
	return nil
}

// sealedRefusal is err as a check's *refused when it is a sealed refusal
// (grantCheck, bindingCheck: what a handler and a change set's preview
// share); nil otherwise.
func sealedRefusal(err error) *refused {
	var se *sealedError
	if errors.As(err, &se) {
		return &refused{se.Status, se.Msg, server.SealedDocs}
	}
	return nil
}

// Texts of the refusals (the route gate's rows say the same).
const (
	sealedOwnRes   = "only it reads and writes its own resources"
	sealedOwnVault = "only it reads and writes its own secrets"
	sealedOwnRegs  = "only it registers its own deliveries"
	sealedOwnBus   = "only it publishes on its own bus"
	sealedNoGrant  = "its grants are fixed by the xbin release, and nothing is granted a call into it or its resources"
	sealedNoOwner  = "it has no owner: workspace admins manage it"
	sealedNoSource = "it has no source to read: its code is the xbin release's"
	sealedNoEdit   = "it has no source to edit: its code is the xbin release's"
	sealedNoPRs    = "it takes no change proposals: its code is the xbin release's"
	sealedNoMode   = "its partition mode and its code are the xbin release's"
	sealedNoReach  = "no tile reaches people's partitions of it"
	sealedNoCreate = "nothing is created under xbin/"
	sealedNoImport = "it isn't imported: its code is the xbin release's"
	sealedNoClone  = "it can't be cloned, and nothing is created under xbin/"
	sealedNoIface  = "it provides no interface and publishes no endpoint"
	sealedNoAgent  = "a person's agent does nothing in it: nothing calls it but its own page"
)
