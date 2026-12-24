package boot

// sealedopen.go — the sealed components of this xbind and the release's
// prebuilt backends, as the registry step opens them (D227).

import (
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sealed"
)

// sealedDev reports a development xbind for sealed components (--dev or
// --no-auth): it compiles a backend the install has no build of. (One
// shared instance of a partitioned component, without sandboxes, is
// --no-auth's alone: sealed.Options.NoAuth.)
func (st *State) sealedDev() bool { return st.Cfg.Dev || st.Cfg.NoAuth }

// openSealed opens the sealed components of this xbind on the workspace:
// the compiled-in table (a test's, with Config.Sealed), the release's
// prebuilt backends from bin/sealed beside xbind (Config.SealedBin).
func (st *State) openSealed() (*sealed.Set, error) {
	specs := st.Cfg.Sealed
	if specs == nil {
		specs = sealed.Table()
	}
	return sealed.Open(specs, sealed.Options{
		Workspace: st.WS, Isolate: st.Cfg.Isolate, Dev: st.sealedDev(), NoAuth: st.Cfg.NoAuth,
		BinDir: st.sealedBin(), Release: st.Cfg.Version,
	})
}

// sealedBin is the directory of the release's prebuilt backends.
func (st *State) sealedBin() string {
	if bin := st.Cfg.SealedBin; bin != "" {
		return bin
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "sealed")
}

// sealedPrebuilt answers a sealed component's prebuilt backend: the
// release's bin/sealed/<name>-<digest>, the digest being that of the source
// this binary embeds — a file built from any other source has another name
// and is never run.
func sealedPrebuilt(set *sealed.Set) func(*registry.Component) (string, bool) {
	return func(c *registry.Component) (string, bool) {
		if sc, ok := set.Component(c.Path); ok && sc.Prebuilt != "" {
			return sc.Prebuilt, true
		}
		return "", false
	}
}
