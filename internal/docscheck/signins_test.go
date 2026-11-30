package docscheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers D230 (review 3c, 5; the rule of 2026-11-17) — the sign-in docs
// say what masking and the rule are and are not: a reader must not take
// redaction for a boundary, nor a partition for one; and what the default
// and trusting a tile expose.
func TestSigninDocsSayTheLimits(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", "docs", name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(string(b)), " ")
	}
	guide, proto := read("agent-signins.md"), read(filepath.Join("protocol", "signins.md"))
	for what, want := range map[string]string{
		"the harness's model can read the credential": "it can run a command that prints the credential",
		"masking is not a guarantee":                  "**not guaranteed**",
		"…nor a boundary":                             "it is not a boundary",
		"the workspace agent can get it":              "**it can**",
		"the approval's line says why it is warned":   "what it tells the coding agent could expose your sign-in",
		"the harness's own transcripts are unmasked":  "~/.claude/projects/",
		"…and what a person does about it":            "revoke it at its vendor, and delete that transcript",
		"the rule is on the tile, not the directory":  "is judged on `apps/crm`",
		// the rule of 2026-11-17: used by default, trust asked where the source isn't only the person's
		"the default is on":                             "**The default is on.**",
		"what the default exposes":                      "**only code you put there**",
		"what trusting exposes":                         "**the people the card listed**",
		"condition 1, apart":                            "**it is owned by someone else**",
		"condition 2, apart; write level":               "**someone else who isn't a workspace admin can change its code**",
		"partitioned tiles are not exempt":              "on a partitioned tile too",
		"a changed basis voids the trust, for good":     "A void answer **stays void**",
		"…when it is seen, with no session running":     "with no session of yours running",
		"the answer is for what was shown":              "**You answer what you were shown.**",
		"people are shown by account id":                "by **account id**",
		"everyone is shown before it can be trusted":    "you see every one of them before the button can be used",
		"a workspace tile is an admin's own":            "**for a workspace admin**",
		"the agent never gets it by itself":             "**Your workspace agent never gets your sign-in by itself.**",
		"never under start without asking, on any tile": "**never has your sign-in**, on any tile",
		// D268: approving a start accepts the sign-in it names — said as a warning, opt-out the sheet's and a plan line's
		// (never a row's); trust stays apart. As amended: one acceptance for several — Allow selected with the warning on
		// the bar, a plan's Apply with it on each line and in the footer
		"approving the start is accepting it":          "**Approving the start is accepting that it uses your sign-in**",
		"…as a red warning, no tick":                   "as a red warning and no tick",
		"…the opt-out, the sheet's and a plan line's":  "**Start without my sign-in** — one quiet control under the warning, on the sheet (and on a plan's start line, below)",
		"…several at once: the bar carries it":         "The selection bar then carries the warning itself, before its Allow",
		"…and Allow selected accepts each":             "**Allow selected** is the acceptance for each of them",
		"…a plan's Apply accepts each warned line":     "**Apply** is the acceptance, for every such line you leave ticked",
		"…named as for the person's own session":       "**When it would go in** is decided as for your own session there",
		"approving never implies trust":                "Start alone never implies it",
		"an older client's approval keeps its meaning": "means what it meant: its sign-in went in only where its line was ticked",
		"what an approved start exposes":               "your agent can steer that session",
		"a file in the tile is not masked":             "a file written in the tile is not masked at all",
		// D255 (superseding D245's copy): a fresh home on a tile the person has not trusted — nothing of the real one
		"the home: closed on an untrusted tile":        "**closed** on a tile that isn't only yours and that you haven't trusted",
		"…nothing of it, said plainly":                 "**Nothing of your home is visible there**",
		"…what the fresh home is":                      "**What you set up there",
		"…asked first":                                 "**xbin asks first.**",
		"…a client that can't ask":                     "It is never refused for not asking",
		"what trusting means now: two things":          "means two things: your saved sign-in is used there, and",
		"trusting copies nothing either way":           "Nothing in the tile's fresh home is copied",
		"a fresh home that can't be had fails":         "session **fails** and says why",
		"the copies of before are kept, never used":    "**kept exactly as it was and never used**",
		"…and to rotate what they could read":          "rotate the keys and tokens you used in a session on a tile you did not trust",
		"no sandboxes, no protection":                  "nothing here protects it",
		"an admin can't type into a real-home session": "admin can't attach to, or drive, your session when it has your own home",
		"…with the exact attack":                       "`~/.claude/settings.json` hooks, `~/.gitconfig`",
		// the review of D245
		"an admin's copy session is a member's":      "**confined like a member's until you trust that tile**",
		"who could change a tile before":             "**someone else could change its code before, and can't now**",
		"…and what xbind can't know":                 "**What xbind can't know:**",
		"an old answer is void":                      "**what trusting meant when you gave it**",
		"a terminal's token: that terminal's home":   "**only when that terminal has it**",
		"xbind removes no fresh home on its own":     "**xbind never removes a fresh home on its own**",
		"a moved tile keeps its homes":               "a tile that is **moved or renamed** keeps its people's homes",
		"a deleted account's homes are kept":         "when an **account is deleted**, its homes are kept",
		"the root token is asked":                    "like a person it is **asked**",
		"what an admin's confined session still has": "**What the tile's code still has in an admin's confined session**",
		"a tile inside another":                      "**A tile inside another tile's directory**",
		"a former admin":                             "**A workspace admin who stops being one**",
		"a restore from a backup":                    "**restored from a backup**",
		"the trust button is a deliberate click":     "not Enter, not a script",
		"nothing but the person answers":             "nothing but you answers it",
		"the migration":                              "get the question instead",
		"the owner accepted the risk":                "accepted the risk",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("docs/agent-signins.md doesn't say %s (%q)", what, want)
		}
	}
	if !strings.Contains(proto, "This lowers accidental exposure and is not a guarantee") {
		t.Error("docs/protocol/signins.md doesn't say masking is not a guarantee")
	}
	for _, stale := range []string{"that tile's fresh home now", "whiteouts", "not closed in this version", "mounted read-write into every session of yours", "wherever it appears whole", "no other person has terminal access", "can also open terminals on", "never on a start your", "gets your default sign-in on a tile", "asks again** when someone new",
		"approving a start never implies using your sign-in" /* D268: it does now */} {
		if strings.Contains(guide, stale) || strings.Contains(proto, stale) {
			t.Errorf("a doc still says %q", stale)
		}
	}
}
