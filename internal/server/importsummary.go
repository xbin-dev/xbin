package server

// importsummary.go — what /components says of an imported tile (D288): a
// tile whose code is a git repository's. The server asks the broker's
// policy, as it does for the primary summary (deployserve.go).

// ImportInfo is the import object of a /components entry: the source's
// spec, the version main runs (its tag, or the commit's first seven
// digits), and — each only when true — that a newer version is known and
// that updates are held. The same for every caller who sees the row.
type ImportInfo struct {
	Spec    string `json:"spec"`
	Version string `json:"version"`
	Update  bool   `json:"update,omitempty"`
	Held    bool   `json:"held,omitempty"`
}

// ImportSummaryPolicy is a Policy that knows which tiles are imported; nil
// for every other tile.
type ImportSummaryPolicy interface {
	ImportSummary(tile string) *ImportInfo
}

// importSummary is tile's import entry, nil for a tile that isn't imported
// (and on an xbind whose policy knows of none).
func (s *Server) importSummary(tile string) *ImportInfo {
	if ip, ok := s.policy().(ImportSummaryPolicy); ok {
		return ip.ImportSummary(tile)
	}
	return nil
}
