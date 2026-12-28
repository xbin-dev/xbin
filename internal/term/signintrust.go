package term

// signintrust.go — the question "do you trust this tile's source?" as
// xbind words it (THE RULE's condition 4, signin.go): what a card asks,
// and why a tile isn't only the person's own. Split from signin.go (its
// size budget).

import (
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/signins"
)

// SigninTrust is the question "do you trust this tile's source?", in
// xbind's words: whose tile it is and who else can change it. Only xbin's
// own chrome asks it, and only the person answers.
type SigninTrust struct {
	Tile string `json:"tile"`
	Name string `json:"name,omitempty"`
	// Tiles: the start of a session on several tiles (several.go) — the
	// question for each of them that needs an answer, this one's first. "My
	// home" is one act of the person's: a client gives the answer for each.
	Tiles []*SigninTrust `json:"tiles,omitempty"`
	// Basis is the token of what is asked about — the tile itself, its
	// owner and everyone who can change it (signins.Source.Basis). The
	// answer carries it back, and one for another basis is refused (409):
	// the person trusts what they were shown.
	Basis string `json:"basis"`
	// OwnerKind: you | person | org | workspace. Owner is the owner's
	// account or org id — what xbind enforces — and OwnerName its display
	// name where it has another (shown beside the id, never instead).
	// Admin: a workspace-owned tile, and the person administers the
	// workspace.
	OwnerKind string `json:"ownerKind"`
	Owner     string `json:"owner,omitempty"`
	OwnerName string `json:"ownerName,omitempty"`
	Admin     bool   `json:"admin,omitempty"`
	// Editors: the account ids of ALL the other people who can change the
	// tile's code (the person must be able to see everyone they trust);
	// Names their display names by id, where they have another.
	Editors []string          `json:"editors,omitempty"`
	Names   map[string]string `json:"names,omitempty"`
	// Past: the others who could change the tile's code BEFORE and can't
	// now — account ids and "org:<id>" (signins/past.go, D245) — and
	// PastUntil when the last of them was last seen able to (Unix ms). A
	// file they left would run in the person's sessions, so the tile asks
	// for trust though it is only theirs now.
	Past      []string `json:"past,omitempty"`
	PastUntil int64    `json:"pastUntil,omitempty"`
	// PastAdmins: the ones among Past who were workspace admins (they could
	// change every tile). PastMore: and others the record had no room for.
	// Through: an editor who can change the tile through a tile it lies in
	// → that tile.
	PastAdmins []string          `json:"pastAdmins,omitempty"`
	PastMore   bool              `json:"pastMore,omitempty"`
	Through    map[string]string `json:"through,omitempty"`
	// Means: what the answer grants (signins.TrustMeans) — 2: the sign-in
	// is used here, and this tile's code can change the person's home.
	Means int `json:"means"`
	// Allowed false: the workspace doesn't let people trust a tile's
	// source — Forbidden says who can change that.
	Allowed   bool   `json:"allowed"`
	Forbidden string `json:"forbidden,omitempty"`
}

// trustNeed is src as a card asks about it.
func trustNeed(src signins.Source, pol signins.TrustPolicy) *SigninTrust {
	t := &SigninTrust{Tile: src.Tile, Name: src.Name, Basis: src.Basis(), OwnerKind: src.OwnerKind, Owner: src.OwnerID, OwnerName: src.OwnerName,
		Admin: src.OwnerKind == "workspace" && src.Admin, Allowed: pol.Allowed,
		Past: src.Past, PastUntil: src.PastUntil, PastAdmins: src.PastAdmins, PastMore: src.PastMore, Means: signins.TrustMeans}
	if signins.CoEditorsNeedTrust {
		t.Editors = src.Editors
		if len(src.Through) > 0 {
			t.Through = src.Through
		}
		if len(src.Names) > 0 {
			t.Names = src.Names
		}
	}
	switch {
	case pol.Allowed:
	case pol.Locked:
		t.Forbidden = "Trusting a tile's source is switched off for this workspace — " + pol.Reason
	default:
		t.Forbidden = "Trusting a tile's source is switched off for this workspace — a workspace admin can change it"
	}
	return t
}

// SigninQuestion is the trust question for src as it stands (a card's
// redraw after "this changed").
func (m *Manager) SigninQuestion(src signins.Source, pol signins.TrustPolicy) *SigninTrust {
	return trustNeed(src, pol)
}

// sourceWords says why src isn't only the person's own.
func sourceWords(src signins.Source) string {
	var parts []string
	switch src.OwnerKind {
	case "person": // account and org ids: what xbind enforces
		parts = append(parts, "it belongs to "+src.OwnerID)
	case "org":
		parts = append(parts, "it belongs to the org "+src.OwnerID)
	case "workspace":
		if src.NotOwn {
			parts = append(parts, "it belongs to the workspace")
		}
	}
	if signins.CoEditorsNeedTrust && len(src.Editors) > 0 {
		parts = append(parts, othersWords(src.Editors)+" can change it")
	}
	if len(src.Past) > 0 || src.PastMore { // before, if not now (signins/past.go)
		who := othersWords(src.Past)
		switch {
		case len(src.Past) == 0:
			who = "others"
		case src.PastMore:
			who += " and others"
		}
		parts = append(parts, who+" could change it until "+time.UnixMilli(src.PastUntil).UTC().Format("2006-01-02"))
	}
	return strings.Join(parts, ", and ")
}
