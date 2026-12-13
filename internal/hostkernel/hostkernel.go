// Package hostkernel tells whether the host runs the kernel its packages
// installed: a reboot the distribution asked for, a newer kernel of the
// running one's kind installed beside it, the running one's modules removed
// by an in-place upgrade. xbin's sandboxes rest on kernel interfaces (user
// namespaces, FUSE, OverlayFS, io_uring) where kernel CVEs cluster, so a
// host that installed a fix but never booted into it is worth saying
// (docs/isolation.md, "Host kernel").
//
// It reads files only: no package manager, no other program, nothing walked
// beyond listing /lib/modules, /usr/lib/modules and /boot. So it knows what
// is installed, never what updates a repository has. Where nothing can be
// told (in a container, whose kernel files are its image's; with no kernel
// tree; an unfamiliar layout) it says unknown; it never guesses.
package hostkernel

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// The reboot states.
const (
	RebootRequired = "required" // something installed says the running kernel is not the one to run (Reasons)
	RebootNo       = "no"       // the running kernel is installed, and nothing newer of its kind is
	RebootUnknown  = "unknown"  // nothing here can tell (Note)
)

// The reasons a reboot is required.
const (
	// KindRebootFile: Debian/Ubuntu's /run/reboot-required exists (an
	// upgrade's post-install script left it).
	KindRebootFile = "reboot-required"
	// KindNewerKernel: a newer release of the running one's kind is
	// installed (a modules directory with a modules.dep, or /boot/vmlinuz-*).
	KindNewerKernel = "newer-kernel"
	// KindModulesGone: the running release has no modules directory (with a
	// modules.dep) any more while others do: what an in-place upgrade leaves
	// (Arch). Loading a module fails until a reboot.
	KindModulesGone = "modules-gone"
	// KindBootedSystem: NixOS's current system has another kernel than the
	// one it booted.
	KindBootedSystem = "booted-system"
)

// State is what the host's files say about its running kernel.
type State struct {
	Release    string   `json:"release"`              // the running kernel (uname -r)
	Distro     string   `json:"distro,omitempty"`     // os-release ID
	DistroName string   `json:"distroName,omitempty"` // os-release PRETTY_NAME
	Reboot     string   `json:"reboot"`               // required | no | unknown
	Reasons    []Reason `json:"reasons,omitempty"`    // why a reboot is required
	Note       string   `json:"note,omitempty"`       // why it is unknown
}

// Reason is one thing that says a reboot is required.
type Reason struct {
	Kind     string   `json:"kind"`
	Path     string   `json:"path"`               // the file or directory that says so, as on the host
	Release  string   `json:"release,omitempty"`  // newer-kernel: the release installed
	Packages []string `json:"packages,omitempty"` // reboot-required: what /run/reboot-required.pkgs names, kernel packages first
	Kernel   bool     `json:"kernel,omitempty"`   // reboot-required: a kernel package is among them
}

// moduleTrees are where kernels install their modules; on a merged /usr
// both are one directory.
var moduleTrees = []string{"/lib/modules", "/usr/lib/modules"}

const (
	maxEntries  = 512     // a directory listed reads at most this many names
	maxFile     = 1 << 16 // a file read reads at most this much
	maxPackages = 16      // a reason lists at most this many packages
)

// Probe reads what the files under root (the host's "/", or a test's fake
// tree) say about the running kernel release ("" when it can't be read).
func Probe(root, release string) State {
	st := State{Release: release, Reboot: RebootUnknown}
	st.Distro, st.DistroName = osRelease(root)
	if r, ok := rebootFile(root); ok {
		st.Reasons = append(st.Reasons, r)
	}
	if c := container(root); c != "" {
		// the kernel files here are the image's: comparing them with the
		// host's kernel would be a guess
		if len(st.Reasons) == 0 {
			st.Note = "xbind runs in a container (" + c + "): the kernel files here are its image's, not the host's"
		} else {
			st.Reboot = RebootRequired
		}
		return st
	}
	known := false // the running kernel was found among the installed ones
	if booted, current, ok := nixKernels(root); ok {
		if booted != current {
			st.Reasons = append(st.Reasons, Reason{Kind: KindBootedSystem, Path: "/run/current-system/kernel"})
		} else {
			known = true
		}
	}
	if release != "" {
		mods, tree := installedModules(root)
		boot := bootKernels(root)
		_, inMods := mods[release]
		_, inBoot := boot[release]
		known = known || inMods || inBoot
		newest, at := "", ""
		for _, set := range []map[string]string{mods, boot} {
			for rel, p := range set {
				if c, ok := Compare(rel, release); ok && c > 0 {
					if newest == "" {
						newest, at = rel, p
					} else if c, _ := Compare(rel, newest); c > 0 {
						newest, at = rel, p
					}
				}
			}
		}
		if newest != "" {
			st.Reasons = append(st.Reasons, Reason{Kind: KindNewerKernel, Path: at, Release: newest})
		}
		if len(mods) > 0 && !inMods {
			st.Reasons = append(st.Reasons, Reason{Kind: KindModulesGone, Path: path.Join(tree, release)})
		}
	}
	switch {
	case len(st.Reasons) > 0:
		st.Reboot = RebootRequired
	case release == "":
		st.Note = "the running kernel's release can't be read"
	case known:
		st.Reboot = RebootNo
	default:
		st.Note = "no installed kernel to compare with: no release with a modules.dep under /lib/modules or /usr/lib/modules, no /boot/vmlinuz-* (a container, or an unfamiliar layout)"
	}
	return st
}

// Says is the reason in words, for a CLI line or a log.
func (r Reason) Says() string {
	switch r.Kind {
	case KindRebootFile:
		s := r.Path + " exists"
		if len(r.Packages) > 0 {
			s += " (" + strings.Join(r.Packages, ", ") + ")"
		}
		return s
	case KindNewerKernel:
		return "kernel " + r.Release + " is installed (" + r.Path + ")"
	case KindModulesGone:
		return "the running kernel's modules directory " + r.Path + " is gone (upgraded in place)"
	case KindBootedSystem:
		return r.Path + " is not the kernel the host booted"
	}
	return r.Kind + " (" + r.Path + ")"
}

// Compare orders two kernel releases of one kind: -1, 0 or 1 as a is older
// than, the same as or newer than b. ok is false when they are not of one
// kind: the same text with only their numbers differing (6.8.0-45-generic
// and 6.8.0-90-generic are; 6.8.0-1015-aws, 6.8.0-45-lowlatency and
// 6.1.0-28-cloud-amd64 against 6.1.0-28-amd64 are not). Numbers compare as
// numbers, in order: 6.12.10-arch1-1 is newer than 6.12.9-arch1-1.
func Compare(a, b string) (int, bool) {
	sa, na := split(a)
	sb, nb := split(b)
	if sa != sb {
		return 0, false
	}
	for i := range na {
		x, y := strings.TrimLeft(na[i], "0"), strings.TrimLeft(nb[i], "0")
		switch {
		case len(x) != len(y):
			return sign(len(x) - len(y)), true
		case x != y:
			return strings.Compare(x, y), true
		}
	}
	return 0, true
}

// split is a release's kind (its text with every run of digits replaced by
// a NUL) and its numbers, in order.
func split(s string) (string, []string) {
	var kind strings.Builder
	var nums []string
	for i := 0; i < len(s); {
		if s[i] < '0' || s[i] > '9' {
			kind.WriteByte(s[i])
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		kind.WriteByte(0)
		nums = append(nums, s[i:j])
		i = j
	}
	return kind.String(), nums
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// osRelease is os-release's ID and PRETTY_NAME ("" for what it lacks).
func osRelease(root string) (id, name string) {
	b, err := readSmall(filepath.Join(root, "etc/os-release"))
	if err != nil {
		if b, err = readSmall(filepath.Join(root, "usr/lib/os-release")); err != nil {
			return "", ""
		}
	}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		switch k {
		case "ID":
			id = v
		case "PRETTY_NAME":
			name = v
		}
	}
	return id, name
}

// rebootFile is the reboot-required reason when /run/reboot-required exists.
func rebootFile(root string) (Reason, bool) {
	if _, err := os.Stat(filepath.Join(root, "run/reboot-required")); err != nil {
		return Reason{}, false
	}
	r := Reason{Kind: KindRebootFile, Path: "/run/reboot-required"}
	b, err := readSmall(filepath.Join(root, "run/reboot-required.pkgs"))
	if err != nil {
		return r, true
	}
	var kernel, other []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		p := strings.TrimSpace(line)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if kernelPackage(p) {
			kernel = append(kernel, p)
		} else {
			other = append(other, p)
		}
	}
	r.Kernel = len(kernel) > 0
	r.Packages = append(kernel, other...)
	if len(r.Packages) > maxPackages {
		r.Packages = r.Packages[:maxPackages]
	}
	return r, true
}

// kernelPackage reports whether a Debian/Ubuntu package name is a kernel's.
func kernelPackage(p string) bool {
	for _, pre := range []string{"linux-image-", "linux-modules-", "linux-signed-"} {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

// installedModules is every release with a modules.dep under the module
// trees (release → its directory, as on the host), and the first tree that
// holds one.
func installedModules(root string) (map[string]string, string) {
	out, first := map[string]string{}, moduleTrees[0]
	for _, tree := range moduleTrees {
		for _, rel := range listDir(filepath.Join(root, tree)) {
			if _, seen := out[rel]; seen {
				continue
			}
			if fi, err := os.Stat(filepath.Join(root, tree, rel, "modules.dep")); err == nil && fi.Mode().IsRegular() {
				if len(out) == 0 {
					first = tree
				}
				out[rel] = path.Join(tree, rel)
			}
		}
	}
	return out, first
}

// bootKernels is every release with a /boot/vmlinuz-<release> (release → the
// file, as on the host).
func bootKernels(root string) map[string]string {
	out := map[string]string{}
	for _, name := range listDir(filepath.Join(root, "boot")) {
		rel, ok := strings.CutPrefix(name, "vmlinuz-")
		if !ok || rel == "" {
			continue
		}
		if fi, err := os.Stat(filepath.Join(root, "boot", name)); err == nil && fi.Mode().IsRegular() {
			out[rel] = "/boot/" + name
		}
	}
	return out
}

// container names the container xbind runs in, from what container
// managers leave for that ("" on a host): systemd's /run/systemd/container
// (lxc, docker, systemd-nspawn, …), Docker's /.dockerenv, Podman's
// /run/.containerenv.
func container(root string) string {
	if b, err := readSmall(filepath.Join(root, "run/systemd/container")); err == nil {
		if c := strings.TrimSpace(string(b)); c != "" {
			return c
		}
		return "container"
	}
	for _, f := range []struct{ path, name string }{{".dockerenv", "docker"}, {"run/.containerenv", "podman"}} {
		if _, err := os.Stat(filepath.Join(root, f.path)); err == nil {
			return f.name
		}
	}
	return ""
}

// nixKernels is NixOS's booted and current system's kernel (their kernel
// links' targets); ok is false off NixOS.
func nixKernels(root string) (booted, current string, ok bool) {
	booted, err := os.Readlink(filepath.Join(root, "run/booted-system/kernel"))
	if err != nil {
		return "", "", false
	}
	current, err = os.Readlink(filepath.Join(root, "run/current-system/kernel"))
	if err != nil {
		return "", "", false
	}
	return booted, current, true
}

// listDir is at most maxEntries names in dir (none when it can't be read).
func listDir(dir string) []string {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	names, _ := f.Readdirnames(maxEntries)
	return names
}

func readSmall(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxFile))
}
