package users

// keptagents.go — two facts of the agents policy that live in a file of
// their own, data/agents-policy.json, beside users.json:
//
//   - subagents: the workspace's "coding agents may start sub-agents"
//     (D345, PUT /agents/policy {subagents}): "off", or absent for on;
//   - agentCatalog: the coding agents of xbind's catalog when the stored
//     harness lists — the workspace's bounds, every org's own rules and
//     pin — were last written (D342, withNewHarnesses); absent while no
//     list is stored.
//
// Not in users.json: an xbind of v0.3.98 or before rewrites users.json
// whole from what it knows whenever it changes anything in it, dropping
// every key it doesn't know, and both facts were lost that way in the
// permissive direction (an admin's "off" read as on after the upgrade; a
// list that had left xbin Agent out read as one written before xbin Agent
// existed, and so allowing it, as the default). An older xbind never
// opens this file.
//
// Read order and precedence (Open, loadKeptAgents): users.json first, then
// this file; neither can widen what the other narrows.
//   - Sub-agents are off when this file says off, or users.json still holds
//     "subagents": "off" in its agents key (written by an xbind of this
//     batch before the file existed); on otherwise.
//   - The catalog the stored lists know is the union of this file's
//     agentCatalog, users.json's (the same earlier shape) and
//     LegacyHarnesses (every xbind that wrote one had those four): a larger
//     catalog adds fewer coding agents to the lists. Neither holds one (a
//     workspace straight from v0.3.98 or older): the lists predate the
//     record, and each coding agent they lack beyond LegacyHarnesses is
//     allowed by every list that allows anything — D342's rule.
//   - This file unreadable — any error but its absence, over 64 KiB, not a
//     JSON object, a value of another shape: sub-agents are off for the
//     workspace and no coding agent is added to any stored list; one log
//     line says so. The file is then left alone, so one that couldn't be
//     read for a moment is read again at the next start — except by an
//     admin's own change of agent rules (persistAgentsLocked), which writes
//     both facts as they now are in memory.
//
// After an older xbind's rewrite users.json simply lacks both facts, and
// this file still holds them. users.json no longer carries them: an earlier
// shape's are carried over into this file at load, in one write, and
// dropped from users.json at its next write.
//
// Writes (keepAgentsLocked, under the store's lock) come before users.json's,
// and only when what the file should hold differs from what it holds:
// atomic, 0600, every key a newer xbind wrote kept. A failure leaves
// users.json unwritten; a crash between the two leaves this file ahead of
// users.json, which only narrows (a catalog recorded adds nothing to lists
// that weren't stored). The catalog recorded is the union of the one read
// and xbind's own, so an xbind older than the one that recorded it never
// forgets a coding agent the newer one knew.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/xbin-dev/xbin/internal/agentpolicy"
	"github.com/xbin-dev/xbin/internal/fsutil"
)

// KeptAgentsFile is the file's name in the workspace's data/.
const KeptAgentsFile = "agents-policy.json"

const (
	keptAgentsMax  = 64 << 10 // bytes
	keptCatalogMax = 64       // ids
	keptIDMax      = 64       // bytes an id
)

// keptAgents is what data/agents-policy.json holds.
type keptAgents struct {
	Subagents    agentpolicy.Switch // "" (on) or Off
	AgentCatalog []string           // sorted; nil: absent
	other        map[string]json.RawMessage
}

func (k keptAgents) same(o keptAgents) bool {
	return k.Subagents == o.Subagents && slices.Equal(k.AgentCatalog, o.AgentCatalog) && (k.AgentCatalog == nil) == (o.AgentCatalog == nil)
}

// readKeptAgents reads path: the zero keptAgents when it is absent, or why
// it can't be read.
func readKeptAgents(path string) (keptAgents, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return keptAgents{}, nil
	}
	if err != nil {
		return keptAgents{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, keptAgentsMax+1))
	if err != nil {
		return keptAgents{}, err
	}
	if len(b) > keptAgentsMax {
		return keptAgents{}, fmt.Errorf("larger than %d KiB", keptAgentsMax>>10)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return keptAgents{}, errors.New("not a JSON object")
	}
	var k keptAgents
	if v, ok := raw["subagents"]; ok {
		var s string
		if json.Unmarshal(v, &s) != nil || s != "on" && s != string(agentpolicy.Off) {
			return keptAgents{}, fmt.Errorf(`subagents is %.40s, not "on" or "off"`, v)
		}
		if s == string(agentpolicy.Off) {
			k.Subagents = agentpolicy.Off
		}
	}
	if v, ok := raw["agentCatalog"]; ok {
		var ids []string
		if json.Unmarshal(v, &ids) != nil || ids == nil || len(ids) > keptCatalogMax {
			return keptAgents{}, fmt.Errorf("agentCatalog isn't a list of at most %d coding agent ids", keptCatalogMax)
		}
		for _, id := range ids {
			if id == "" || len(id) > keptIDMax {
				return keptAgents{}, fmt.Errorf("agentCatalog holds %q, not a coding agent id", id)
			}
		}
		k.AgentCatalog = unionIDs(ids)
	}
	delete(raw, "subagents")
	delete(raw, "agentCatalog")
	if len(raw) > 0 {
		k.other = raw
	}
	return k, nil
}

// unionIDs is the sorted union of lists, nil when every list is nil.
func unionIDs(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		if l != nil && out == nil {
			out = []string{}
		}
		for _, id := range l {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (s *Store) keptPath() string { return filepath.Join(filepath.Dir(s.path), KeptAgentsFile) }

// loadKeptAgents reads data/agents-policy.json at Open and applies both
// facts with what users.json still holds of them (legacyOff, legacyCatalog:
// an earlier shape's), by the precedence in the file comment.
func (s *Store) loadKeptAgents(legacyOff bool, legacyCatalog []string) {
	s.legacyAgents = legacyOff || legacyCatalog != nil
	k, err := readKeptAgents(s.keptPath())
	if err != nil {
		slog.Warn("users: data/"+KeptAgentsFile+" can't be read: sub-agents are off for the workspace and no coding agent is added to a stored harness list until it can (an admin's change of the agents policy writes it anew)",
			"file", s.keptPath(), "err", err)
		s.agents.Subagents = agentpolicy.Off
		s.catalog = legacyCatalog
		return
	}
	s.kept, s.keptOK = k, true
	s.agents.Subagents = ""
	if k.Subagents.IsOff() || legacyOff {
		s.agents.Subagents = agentpolicy.Off
	}
	kSeen := k.AgentCatalog
	if kSeen != nil {
		kSeen = unionIDs(kSeen, agentpolicy.LegacyHarnesses)
	}
	seen := kSeen
	if legacyCatalog != nil {
		seen = unionIDs(kSeen, legacyCatalog, agentpolicy.LegacyHarnesses)
	}
	s.withNewHarnesses(seen) // a coding agent the stored lists predate is allowed by them (D342)
	s.catalog = seen
	if legacyOff && !k.Subagents.IsOff() || !slices.Equal(seen, kSeen) {
		// carried over from users.json, now: an older xbind's rewrite of it can't lose them
		c := keptAgents{Subagents: s.agents.Subagents, AgentCatalog: seen, other: k.other}
		if err := s.writeKept(c); err != nil {
			slog.Warn("users: can't carry the agents policy users.json holds over into data/"+KeptAgentsFile+" (tried again at the next write)", "err", err)
		}
	}
}

// keepAgentsLocked writes data/agents-policy.json when what it should hold
// — the sub-agents switch, and while a harness list is stored the catalog
// the lists know — differs from what it holds. While it couldn't be read it
// is left alone unless agents (an admin's own change of agent rules).
func (s *Store) keepAgentsLocked(agents bool) error {
	if !s.keptOK && !agents {
		return nil
	}
	want := keptAgents{other: s.kept.other}
	if s.agents.Subagents.IsOff() {
		want.Subagents = agentpolicy.Off
	}
	if s.harnessListed() {
		want.AgentCatalog = unionIDs(s.catalog, agentpolicy.CatalogHarnesses())
	}
	if s.keptOK && want.same(s.kept) {
		return nil
	}
	if err := s.writeKept(want); err != nil {
		return err
	}
	s.catalog = want.AgentCatalog
	return nil
}

// writeKept writes k as data/agents-policy.json and records it as what the
// file holds.
func (s *Store) writeKept(k keptAgents) error {
	doc := make(map[string]any, len(k.other)+2)
	for key, v := range k.other {
		doc[key] = v
	}
	if k.Subagents.IsOff() {
		doc["subagents"] = agentpolicy.Off
	}
	if k.AgentCatalog != nil {
		doc["agentCatalog"] = k.AgentCatalog
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(s.keptPath(), append(b, '\n'), 0o600); err != nil {
		return err
	}
	s.kept, s.keptOK = k, true
	return nil
}
