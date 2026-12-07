package imports

// state.go — data/imports/<TileKey>.json: what the checker last observed of
// one import (spec §3). Rewritten freely, beside itself and renamed in;
// keys this xbind doesn't know are kept; a file that can't be read is an
// empty state whose check.error says so, and the next write replaces it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

// The bounds of a state file.
const (
	maxSeen      = 32        // versions remembered, the oldest dropped first
	maxStateFile = 256 << 10 // bytes read; a larger file is unreadable
	maxText      = 300       // bytes of an error or a reason kept
	maxSubject   = 200       // bytes of a commit's subject kept
	maxNewerTags = 10        // a pin's newer tags kept
)

// State is one import's state file.
type State struct {
	// For is the source these observations are of (sourceKey: url, folder,
	// what it follows): a state of another source is reset when read.
	For string `json:"for,omitempty"`
	// Seen is every version a check saw that is newer than the one the
	// tile runs, oldest first (by version for version tags, by first sight
	// for a branch), at most maxSeen.
	Seen   []Seen  `json:"seen"`
	Failed *Failed `json:"failed,omitempty"` // the last install that didn't go through
	Review *Review `json:"review,omitempty"` // a version only a person may install
	Check  Check   `json:"check"`
	Fetch  *Fetch  `json:"fetch,omitempty"` // fetching its versions fails: when it is tried again
	Told   *Told   `json:"told,omitempty"`  // the last thing the managers were pushed
	// Moved: the import's address redirects to another now, or did (the
	// review of 2026-12-07): nothing installs from it until a tile manager
	// follows it there — or, once the old address answers by itself again,
	// stays with it. Absent when it doesn't.
	Moved *Moved `json:"moved,omitempty"`

	extra map[string]json.RawMessage // keys this xbind doesn't know, kept
}

// Moved is an import whose address redirects (State.Moved). Checks go on
// and keep To current; they observe nothing as installable, and the
// first-seen clock never starts for what is behind the redirect.
type Moved struct {
	To    string    `json:"to"`    // where it answers now: the canonical spec (gitsrc.SpecAt), what Follow it there names
	URL   string    `json:"url"`   // that address
	Since time.Time `json:"since"` // when a check first found the move
	// From is the record's address the move was found for: a state of
	// another address (the record followed it, or changed) forgets it.
	From string `json:"from"`
	// Again: the old address answers by itself again, the move never
	// followed — someone else may hold that name now. Held until a tile
	// manager follows the new address or stays with the old one.
	Again bool `json:"again,omitempty"`
}

// Seen is one version a check saw.
type Seen struct {
	Commit  string    `json:"commit"`
	Tag     string    `json:"tag,omitempty"`
	Seen    time.Time `json:"seen"` // when this workspace first saw it: its wait counts from here
	Subject string    `json:"subject,omitempty"`
}

// Failed is an install that didn't go through: not retried for the same
// commit but by a person.
type Failed struct {
	Commit string    `json:"commit"`
	Tag    string    `json:"tag,omitempty"`
	Error  string    `json:"error"` // a sentence
	At     time.Time `json:"at,omitzero"`
	Deploy int64     `json:"deploy,omitempty"`
}

// Review is a version the plane wouldn't install without a person.
type Review struct {
	Commit string    `json:"commit"`
	Tag    string    `json:"tag,omitempty"`
	Why    string    `json:"why"` // completes "<version> …": "asks for another partition mode"
	At     time.Time `json:"at,omitzero"`
}

// Check is when the source was asked and what it answered.
type Check struct {
	Last  time.Time `json:"last,omitzero"`
	Next  time.Time `json:"next,omitzero"`
	Error string    `json:"error,omitempty"` // a sentence: why the last check failed
	// Marker and Host: the last check was refused for its host (D295) —
	// the refusal's word (gitsrc.MarkerPrivateHost, MarkerInsecure) and the
	// host an admin allows; set and cleared with Error. A client reads the
	// host here, never out of the sentence (the review of 2026-12-07).
	Marker   string `json:"marker,omitempty"`
	Host     string `json:"host,omitempty"`
	Failures int    `json:"failures"` // checks failed in a row
	// NewerTags: for an import pinned to a version tag, the version tags
	// above it, newest first, as a person's check last saw them.
	NewerTags []string `json:"newerTags,omitempty"`
	// SignIn is what the last failed check says of sign-ins (D296), so the
	// tile's Source section and the workspace agent offer the act that
	// mends it without reading Error: nil when it says nothing of them.
	SignIn *SignInSaid `json:"signin,omitempty"`
}

// SignInSaid is a failed check's word on sign-ins: a sign-in could open
// the repository (Needs), the host refused the one sent (Refused, named by
// its metadata, never its secret), the ssh host's key isn't one it trusts
// (HostKey), or the one it has can't be used now — the vault is sealed
// (Unavailable).
type SignInSaid struct {
	Needs       *gitsrc.NeedsSignIn `json:"needs,omitempty"`
	Refused     *gitsrc.Ref         `json:"refused,omitempty"`
	HostKey     bool                `json:"hostKey,omitempty"`
	Unavailable bool                `json:"unavailable,omitempty"`
}

// signInSaid is err's word on sign-ins; nil when it says nothing of them.
func signInSaid(err error) *SignInSaid {
	if err == nil {
		return nil
	}
	out := &SignInSaid{Unavailable: errors.Is(err, gitsrc.ErrSignInUnavailable)}
	var ge *gitsrc.Error
	if errors.As(err, &ge) {
		out.Needs, out.Refused, out.HostKey = ge.NeedsSignIn, ge.SignIn, ge.HostKey
	}
	if out.Needs == nil && out.Refused == nil && !out.HostKey && !out.Unavailable {
		return nil
	}
	return out
}

// Fetch is fetching the import's versions gone wrong (D293): a version
// couldn't be fetched, couldn't be confirmed as still published, or was
// fetched and refused by the checkpoint store. Until Next xbind fetches
// nothing for this tile by itself — whatever the repository publishes
// meanwhile — and each failure in a row moves Next further: an hour, four
// more, then the tile's regular instant, as after a failed check (RetryAt).
// A check is one ls-remote and goes on; a fetch is a download the remote
// sizes. A fetch that goes through ends it.
type Fetch struct {
	Failures int       `json:"failures"`
	Next     time.Time `json:"next,omitzero"`
	Error    string    `json:"error,omitempty"`  // a sentence: why the last one failed
	Marker   string    `json:"marker,omitempty"` // as Check's: the last one was refused for its host
	Host     string    `json:"host,omitempty"`
}

// Told is the last thing the managers were pushed: once per state and
// version. Absent when nothing waits for them.
type Told struct {
	Commit string `json:"commit,omitempty"`
	What   string `json:"what"` // TellUpdate, TellReview, TellFailed, TellUnreachable, TellMoved, TellMovedBack
}

// What managers are told of.
const (
	TellUpdate      = "update"
	TellReview      = "review"
	TellFailed      = "failed"
	TellUnreachable = "unreachable"
	TellMoved       = "moved"      // the import's address redirects: updates wait for a manager to follow it there
	TellMovedBack   = "moved-back" // …and the old address answers by itself again
)

// stateFields is State without its methods (the codec's).
type stateFields State

// stateKeys are the keys State knows.
var stateKeys = func() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeFor[stateFields]()
	for i := range t.NumField() {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" {
			out[name] = true
		}
	}
	return out
}()

// UnmarshalJSON decodes the known keys and keeps the rest.
func (s *State) UnmarshalJSON(b []byte) error {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	if all == nil {
		return errors.New("not a JSON object")
	}
	var f stateFields
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	for k := range all {
		if stateKeys[k] {
			delete(all, k)
		}
	}
	*s = State(f)
	s.extra = nil
	if len(all) > 0 {
		s.extra = all
	}
	return nil
}

// MarshalJSON encodes the known fields, then the kept ones.
func (s State) MarshalJSON() ([]byte, error) {
	if s.Seen == nil {
		s.Seen = []Seen{}
	}
	b, err := json.Marshal(stateFields(s))
	if err != nil || len(s.extra) == 0 {
		return b, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	for k, v := range s.extra {
		if _, known := m[k]; !known {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

// clone is a copy that shares nothing with s.
func (s State) clone() State {
	c := s
	c.Seen = append([]Seen(nil), s.Seen...)
	c.Check.NewerTags = append([]string(nil), s.Check.NewerTags...)
	if s.Failed != nil {
		f := *s.Failed
		c.Failed = &f
	}
	if s.Review != nil {
		r := *s.Review
		c.Review = &r
	}
	if s.Told != nil {
		t := *s.Told
		c.Told = &t
	}
	if s.Fetch != nil {
		f := *s.Fetch
		c.Fetch = &f
	}
	if s.Moved != nil {
		m := *s.Moved
		c.Moved = &m
	}
	if s.extra != nil {
		c.extra = make(map[string]json.RawMessage, len(s.extra))
		for k, v := range s.extra {
			c.extra[k] = v
		}
	}
	return c
}

// utc puts every time of s in UTC, whole seconds: the file's form.
func (s *State) utc() {
	for i := range s.Seen {
		s.Seen[i].Seen = stamp(s.Seen[i].Seen)
	}
	if s.Failed != nil {
		s.Failed.At = stamp(s.Failed.At)
	}
	if s.Review != nil {
		s.Review.At = stamp(s.Review.At)
	}
	s.Check.Last, s.Check.Next = stamp(s.Check.Last), stamp(s.Check.Next)
	if s.Fetch != nil {
		s.Fetch.Next = stamp(s.Fetch.Next)
	}
	if s.Moved != nil {
		s.Moved.Since = stamp(s.Moved.Since)
	}
}

// bound cuts what s holds to the file's bounds.
func (s *State) bound() {
	if n := len(s.Seen); n > maxSeen {
		s.Seen = append([]Seen(nil), s.Seen[n-maxSeen:]...)
	}
	for i := range s.Seen {
		s.Seen[i].Subject = cut(s.Seen[i].Subject, maxSubject)
	}
	if s.Failed != nil {
		s.Failed.Error = cut(s.Failed.Error, maxText)
	}
	if s.Review != nil {
		s.Review.Why = cut(s.Review.Why, maxText)
	}
	s.Check.Error = cut(s.Check.Error, maxText)
	s.Check.Marker, s.Check.Host = boundRefusal(s.Check.Error, s.Check.Marker, s.Check.Host)
	if s.Fetch != nil {
		s.Fetch.Error = cut(s.Fetch.Error, maxText)
		s.Fetch.Marker, s.Fetch.Host = boundRefusal(s.Fetch.Error, s.Fetch.Marker, s.Fetch.Host)
	}
	if len(s.Check.NewerTags) > maxNewerTags {
		s.Check.NewerTags = s.Check.NewerTags[:maxNewerTags]
	}
}

// stamp is t as the file keeps it: UTC, whole seconds (the zero time stays).
func stamp(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC().Truncate(time.Second)
}

// Store keeps the state files of one workspace.
type Store struct {
	root string
}

// NewStore is the store of the workspace at root.
func NewStore(root string) *Store { return &Store{root: root} }

// Dir is where the state files are.
func (s *Store) Dir() string { return filepath.Join(s.root, "data", "imports") }

// Path is tile's state file.
func (s *Store) Path(tile string) string {
	return filepath.Join(s.Dir(), util.TileKey(tile)+".json")
}

// Load reads tile's state. No file is the empty state. A file that can't be
// read is the empty state too, with check.error saying so, and the error.
func (s *Store) Load(tile string) (State, error) {
	f, err := os.Open(s.Path(tile))
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	var b []byte
	if err == nil {
		b, err = io.ReadAll(io.LimitReader(f, maxStateFile+1))
		_ = f.Close()
	}
	if err == nil && len(b) > maxStateFile {
		err = fmt.Errorf("it is larger than %d KiB", maxStateFile>>10)
	}
	var st State
	if err == nil {
		err = json.Unmarshal(b, &st)
	}
	if err != nil {
		why := fmt.Sprintf("The update checker's record of %s couldn't be read (data/imports/%s.json: %s); it starts again at the next check.",
			tile, util.TileKey(tile), firstLine(hostless(err).Error()))
		return State{Check: Check{Error: cut(why, maxText)}}, errors.New(why)
	}
	st.utc()
	st.bound()
	return st, nil
}

// Save writes tile's state: beside the file, then renamed over it.
func (s *Store) Save(tile string, st State) error {
	st.utc()
	st.bound()
	b, err := json.MarshalIndent(st, "", "  ")
	if err == nil && len(b) > maxStateFile {
		st.extra = nil // what this xbind doesn't know goes before what it does
		b, err = json.MarshalIndent(st, "", "  ")
	}
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomicIn(s.Path(tile), append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("can't save data/imports/%s.json: %w", util.TileKey(tile), hostless(err))
	}
	return nil
}

// Remove deletes tile's state; none is no error.
func (s *Store) Remove(tile string) error {
	err := os.Remove(s.Path(tile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("can't remove data/imports/%s.json: %w", util.TileKey(tile), hostless(err))
	}
	return nil
}

// Exists reports whether tile has a state file (a leftover at its path).
func (s *Store) Exists(tile string) bool {
	_, err := os.Lstat(s.Path(tile))
	return err == nil
}
