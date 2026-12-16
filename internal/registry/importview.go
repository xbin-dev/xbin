package registry

// importview.go — an imported tile in the registry (D288). Its code is a git
// repository's: the primary runs a checkpoint made from one commit of it,
// and the tile's directory starts empty. So the split of deployview.go
// changes in one place: the tile-level fields — the authority a tile asks
// for (uses, interfaces, deps, limits) — come from the import, the code its
// primary runs, where every other tile's come from its work tree.
//
// While the work tree was never filled it is read as nothing at all: no
// manifest, no error (an empty directory is how such a tile stands, not a
// fault), nothing the directory may hold meanwhile. Once it is filled — the
// editable deployment's files — its own asks are added to the import's and
// never replace one: a uses entry the import has stays as it is, an
// interface slot the import declares keeps the import's declaration, and
// limits, one ask of the tile's, stay the import's. What the work tree adds
// is filed as a pending grant like any tile's new ask.

// importMerge says how each tile-level Manifest field of an imported tile
// whose work tree is filled is made from the import's and the work tree's:
// "add" (the import's entries, then the work tree's own) or "import" (the
// import's alone). TestImportFieldSplit holds every tile-level field of
// composeManifest to one of them.
var importMerge = map[string]string{"Uses": "add", "Interfaces": "add", "Deps": "add", "Limits": "import"}

// importTile is the tile-level fields of an imported tile: the import's,
// with the filled work tree's additional entries.
func importTile(imp, wt Manifest) Manifest {
	t := Manifest{Uses: unionUses(imp.Uses, wt.Uses), Interfaces: imp.Interfaces, Deps: imp.Deps, Limits: imp.Limits}
	for name, decl := range wt.Interfaces {
		if _, has := imp.Interfaces[name]; has {
			continue
		}
		if len(t.Interfaces) == len(imp.Interfaces) { // the first addition: never the import's own map
			t.Interfaces = copyMap(imp.Interfaces)
			if t.Interfaces == nil {
				t.Interfaces = map[string]Iface{}
			}
		}
		t.Interfaces[name] = decl
	}
	for _, d := range wt.Deps {
		dup := false
		for _, have := range t.Deps {
			if have == d {
				dup = true
				break
			}
		}
		if !dup {
			if len(t.Deps) == len(imp.Deps) {
				t.Deps = append([]string(nil), imp.Deps...)
			}
			t.Deps = append(t.Deps, d)
		}
	}
	return t
}

// composeImported is composePinned for an imported tile: wt is the work
// tree's scan of its directory, pc the version its primary runs, valid
// whether the work tree holds a manifest that parses (or a page alone).
func composeImported(wt *Component, pc *PinnedCode, valid bool) *Component {
	c := &Component{Path: wt.Path, Dir: wt.Dir, HasIndex: pc.HasIndex, Native: pc.Native, NativeErr: pc.NativeErr, Mobile: pc.Mobile,
		Imported: true, Unfilled: !pc.Seeded, WorkTree: &WorkTreeScan{}}
	tile := pc.Manifest
	switch {
	case !pc.Seeded:
		// Never filled: the directory is not the tile's code, whatever lies
		// in it. Registered for its primary alone, with nothing to report.
		c.Kept = true
	case !valid:
		// Filled, and its manifest is gone or broken: as any pinned tile's.
		c.Kept, c.ManifestErr = true, wt.ManifestErr
		c.addErr(keptNotice)
	default:
		c.ManifestErr = wt.ManifestErr
		c.WorkTree = &WorkTreeScan{Manifest: wt.Manifest, HasIndex: wt.HasIndex, Native: wt.Native, NativeErr: wt.NativeErr, Mobile: wt.Mobile}
		tile = importTile(pc.Manifest, wt.Manifest)
	}
	c.Manifest = composeManifest(tile, pc.Manifest, pc.Manifest)
	c.partition.unread = pc.ManifestErr
	return c
}

// OfferedRoles are the roles the grants UI offers for the tile: those its
// authors are writing — the work tree's — and for an imported tile the
// import's, whose authors write in its repository. declared is false when
// that manifest has no "expose" at all.
func (c *Component) OfferedRoles() (roles map[string]string, declared bool) {
	m := c.WorkTreeManifest()
	if c.Imported {
		m = c.Manifest // the inbound surface is the primary's code: the import
	}
	if m.Expose == nil {
		return nil, false
	}
	return m.Expose.Roles, true
}
