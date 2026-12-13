package hostkernel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tree writes a fake host root: each key a path under it, "" content a
// directory, "->target" a symlink, anything else a file.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		var err error
		switch {
		case body == "":
			err = os.MkdirAll(p, 0o755)
		case strings.HasPrefix(body, "->"):
			err = os.Symlink(strings.TrimPrefix(body, "->"), p)
		default:
			err = os.WriteFile(p, []byte(body), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const (
	ubuntuOS = "PRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\nNAME=\"Ubuntu\"\nID=ubuntu\nID_LIKE=debian\n"
	debianOS = "PRETTY_NAME='Debian GNU/Linux 12 (bookworm)'\nID=debian\n"
	archOS   = "NAME=\"Arch Linux\"\nPRETTY_NAME=\"Arch Linux\"\nID=arch\n"
	dep      = "kernel/fs/overlayfs/overlay.ko:\n"
)

// covers the host kernel probe — what each distribution family's files say
// about the running kernel, over fake roots: Debian/Ubuntu's
// reboot-required (and the kernel packages it names), a newer kernel of the
// running one's kind installed (a different kind never counts), the
// running one's modules gone (Arch's in-place upgrade), NixOS's booted
// system, and unknown wherever nothing can be told (a bare container, a
// container whose image has kernels, no release).
func TestProbe(t *testing.T) {
	cases := []struct {
		name     string
		files    map[string]string
		release  string
		want     string // the reboot state
		reasons  string // the reasons' kinds and what they name, "kind:path:release" joined by " | "
		distro   string
		noteHas  string
		packages []string
		kernel   bool
	}{
		{
			name: "ubuntu: reboot-required naming a kernel, and the kernel installed",
			files: map[string]string{
				"etc/os-release":                           ubuntuOS,
				"run/reboot-required":                      "*** System restart required ***\n",
				"run/reboot-required.pkgs":                 "libc6\nlinux-image-6.8.0-90-generic\nlibc6\nlinux-base\n",
				"lib/modules/6.8.0-45-generic/modules.dep": dep,
				"lib/modules/6.8.0-90-generic/modules.dep": dep,
				"boot/vmlinuz-6.8.0-45-generic":            "k",
				"boot/vmlinuz-6.8.0-90-generic":            "k",
				"boot/vmlinuz":                             "->vmlinuz-6.8.0-90-generic",
			},
			release:  "6.8.0-45-generic",
			want:     RebootRequired,
			reasons:  "reboot-required:/run/reboot-required: | newer-kernel:/lib/modules/6.8.0-90-generic:6.8.0-90-generic",
			distro:   "ubuntu/Ubuntu 24.04.1 LTS",
			packages: []string{"linux-image-6.8.0-90-generic", "libc6", "linux-base"},
			kernel:   true,
		},
		{
			name: "ubuntu: reboot-required for a library only",
			files: map[string]string{
				"etc/os-release":                           ubuntuOS,
				"run/reboot-required":                      "*** System restart required ***\n",
				"run/reboot-required.pkgs":                 "libssl3t64\n",
				"lib/modules/6.8.0-45-generic/modules.dep": dep,
			},
			release:  "6.8.0-45-generic",
			want:     RebootRequired,
			reasons:  "reboot-required:/run/reboot-required:",
			distro:   "ubuntu/Ubuntu 24.04.1 LTS",
			packages: []string{"libssl3t64"},
		},
		{
			name: "ubuntu: a newer ABI of the same flavour (9 vs 45 compares as numbers)",
			files: map[string]string{
				"lib/modules/6.8.0-9-generic/modules.dep":  dep,
				"lib/modules/6.8.0-45-generic/modules.dep": dep,
			},
			release: "6.8.0-9-generic",
			want:    RebootRequired,
			reasons: "newer-kernel:/lib/modules/6.8.0-45-generic:6.8.0-45-generic",
		},
		{
			name: "ubuntu: running the newest; older ones kept installed",
			files: map[string]string{
				"etc/os-release": ubuntuOS,
				"lib/modules/6.8.0-9-generic/modules.dep":  dep,
				"lib/modules/6.8.0-45-generic/modules.dep": dep,
			},
			release: "6.8.0-45-generic",
			want:    RebootNo,
			distro:  "ubuntu/Ubuntu 24.04.1 LTS",
		},
		{
			name: "a newer kernel of a different flavour does not count",
			files: map[string]string{
				"lib/modules/6.8.0-45-generic/modules.dep":     dep,
				"lib/modules/6.8.0-1015-aws/modules.dep":       dep,
				"lib/modules/6.8.0-90-lowlatency/modules.dep":  dep,
				"lib/modules/6.11.0-9-generic-64k/modules.dep": dep,
				"boot/vmlinuz-6.8.0-1015-aws":                  "k",
			},
			release: "6.8.0-45-generic",
			want:    RebootNo,
		},
		{
			name: "debian: cloud-amd64 beside amd64 does not count, a newer amd64 does",
			files: map[string]string{
				"etc/os-release": debianOS,
				"usr/lib/modules/6.1.0-28-amd64/modules.dep":       dep,
				"usr/lib/modules/6.1.0-30-cloud-amd64/modules.dep": dep,
				"usr/lib/modules/6.1.0-29-amd64/modules.dep":       dep,
			},
			release: "6.1.0-28-amd64",
			want:    RebootRequired,
			reasons: "newer-kernel:/usr/lib/modules/6.1.0-29-amd64:6.1.0-29-amd64",
			distro:  "debian/Debian GNU/Linux 12 (bookworm)",
		},
		{
			name: "a newer kernel only in /boot counts",
			files: map[string]string{
				"lib/modules/6.11.4-301.fc41.x86_64/modules.dep": dep,
				"boot/vmlinuz-6.11.4-301.fc41.x86_64":            "k",
				"boot/vmlinuz-6.12.5-200.fc41.x86_64":            "k",
				"boot/vmlinuz-0-rescue-0123456789abcdef":         "k",
			},
			release: "6.11.4-301.fc41.x86_64",
			want:    RebootRequired,
			reasons: "newer-kernel:/boot/vmlinuz-6.12.5-200.fc41.x86_64:6.12.5-200.fc41.x86_64",
		},
		{
			name: "a modules directory without modules.dep is not an installed kernel",
			files: map[string]string{
				"lib/modules/6.8.0-45-generic/modules.dep":       dep,
				"lib/modules/6.8.0-90-generic/updates/dkms/x.ko": "leftover",
			},
			release: "6.8.0-45-generic",
			want:    RebootNo,
		},
		{
			name: "arch: upgraded in place: the running modules gone, a newer one there",
			files: map[string]string{
				"etc/os-release": archOS,
				"usr/lib/modules/6.12.10-arch1-1/modules.dep": dep,
				"usr/lib/modules/6.6.70-1-lts/modules.dep":    dep,
				"boot/vmlinuz-linux":                          "k",
				"boot/vmlinuz-linux-lts":                      "k",
			},
			release: "6.12.9-arch1-1",
			want:    RebootRequired,
			reasons: "newer-kernel:/usr/lib/modules/6.12.10-arch1-1:6.12.10-arch1-1 | modules-gone:/usr/lib/modules/6.12.9-arch1-1:",
			distro:  "arch/Arch Linux",
		},
		{
			name: "arch: lts removed while it runs: modules gone, nothing of its kind",
			files: map[string]string{
				"usr/lib/modules/6.12.10-arch1-1/modules.dep": dep,
			},
			release: "6.6.70-1-lts",
			want:    RebootRequired,
			reasons: "modules-gone:/usr/lib/modules/6.6.70-1-lts:",
		},
		{
			name: "arch: running the installed one, another kind beside it",
			files: map[string]string{
				"etc/os-release": archOS,
				"usr/lib/modules/7.2.15-arch1-1/modules.dep": dep,
				"usr/lib/modules/6.18.62-1-lts/modules.dep":  dep,
				"boot/vmlinuz-linux":                         "k",
			},
			release: "7.2.15-arch1-1",
			want:    RebootNo,
			distro:  "arch/Arch Linux",
		},
		{
			name: "nixos: the current system's kernel is not the booted one",
			files: map[string]string{
				"run/booted-system/kernel":  "->/nix/store/aaaa-linux-6.6.52/bzImage",
				"run/current-system/kernel": "->/nix/store/bbbb-linux-6.6.60/bzImage",
			},
			release: "6.6.52",
			want:    RebootRequired,
			reasons: "booted-system:/run/current-system/kernel:",
		},
		{
			name: "nixos: booted the current system's kernel",
			files: map[string]string{
				"run/booted-system/kernel":  "->/nix/store/aaaa-linux-6.6.52/bzImage",
				"run/current-system/kernel": "->/nix/store/aaaa-linux-6.6.52/bzImage",
			},
			release: "6.6.52",
			want:    RebootNo,
		},
		{
			name:    "a bare container: nothing to compare with",
			files:   map[string]string{"etc/os-release": debianOS},
			release: "6.8.0-45-generic",
			want:    RebootUnknown,
			distro:  "debian/Debian GNU/Linux 12 (bookworm)",
			noteHas: "no installed kernel to compare with",
		},
		{
			name: "a container whose image has kernels: never compared",
			files: map[string]string{
				"run/systemd/container":                    "lxc\n",
				"lib/modules/6.8.0-90-generic/modules.dep": dep,
			},
			release: "6.8.0-45-generic",
			want:    RebootUnknown,
			noteHas: "container (lxc)",
		},
		{
			name: "a docker container",
			files: map[string]string{
				".dockerenv":                             "x",
				"lib/modules/6.1.0-28-amd64/modules.dep": dep,
			},
			release: "6.8.0-45-generic",
			want:    RebootUnknown,
			noteHas: "container (docker)",
		},
		{
			name: "a container's own reboot-required still counts",
			files: map[string]string{
				"run/.containerenv":   "x",
				"run/reboot-required": "x",
			},
			release: "6.8.0-45-generic",
			want:    RebootRequired,
			reasons: "reboot-required:/run/reboot-required:",
		},
		{
			name:    "no release",
			files:   map[string]string{"lib/modules/6.8.0-45-generic/modules.dep": dep},
			release: "",
			want:    RebootUnknown,
			noteHas: "release can't be read",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := Probe(tree(t, c.files), c.release)
			if st.Release != c.release || st.Reboot != c.want {
				t.Errorf("release %q reboot %q, want %q %q (%+v)", st.Release, st.Reboot, c.release, c.want, st)
			}
			var got []string
			for _, r := range st.Reasons {
				got = append(got, r.Kind+":"+r.Path+":"+r.Release)
			}
			if g := strings.Join(got, " | "); g != c.reasons {
				t.Errorf("reasons\n %s\nwant\n %s", g, c.reasons)
			}
			if d := st.Distro + "/" + st.DistroName; c.distro != "" && d != c.distro || c.distro == "" && d != "/" {
				t.Errorf("distro %q, want %q", d, c.distro)
			}
			if c.noteHas == "" && st.Note != "" || !strings.Contains(st.Note, c.noteHas) {
				t.Errorf("note %q, want one holding %q", st.Note, c.noteHas)
			}
			if c.packages != nil {
				r := st.Reasons[0]
				if strings.Join(r.Packages, ",") != strings.Join(c.packages, ",") || r.Kernel != c.kernel {
					t.Errorf("packages %v kernel %v, want %v %v", r.Packages, r.Kernel, c.packages, c.kernel)
				}
			}
		})
	}
}

// covers the probe's version order — like with like only, numbers as
// numbers.
func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"6.8.0-45-generic", "6.8.0-9-generic", 1, true},
		{"6.8.0-9-generic", "6.8.0-45-generic", -1, true},
		{"6.8.0-45-generic", "6.8.0-45-generic", 0, true},
		{"6.11.0-9-generic", "6.8.0-45-generic", 1, true},
		{"6.12.10-arch1-1", "6.12.9-arch1-1", 1, true},
		{"6.12.9-arch2-1", "6.12.9-arch1-1", 1, true},
		{"6.12.9-arch1-2", "6.12.9-arch1-1", 1, true},
		{"6.13.1-arch1-1", "6.12.10-arch1-1", 1, true},
		{"6.12.10-zen1-1-zen", "6.12.9-zen1-1-zen", 1, true},
		{"5.14.0-503.11.1.el9_5.x86_64", "5.14.0-427.13.1.el9_4.x86_64", 1, true},
		{"6.1.0-30-amd64", "6.1.0-28-amd64", 1, true},
		{"6.8.0-0100-generic", "6.8.0-99-generic", 1, true},               // leading zeros
		{"18446744073709551616.0-1", "18446744073709551615.0-1", 1, true}, // past uint64
		// not of one kind
		{"6.8.0-1015-aws", "6.8.0-45-generic", 0, false},
		{"6.8.0-90-lowlatency", "6.8.0-45-generic", 0, false},
		{"6.1.0-30-cloud-amd64", "6.1.0-28-amd64", 0, false},
		{"6.1.0-30-arm64", "6.1.0-28-amd64", 0, false},
		{"6.6.70-1-lts", "6.12.10-arch1-1", 0, false},
		{"6.12.38+deb13-amd64", "6.1.0-28-amd64", 0, false},
		{"6.13.0-rc1", "6.12.0", 0, false},
		{"linux", "6.12.9-arch1-1", 0, false},
	}
	for _, c := range cases {
		got, ok := Compare(c.a, c.b)
		if got != c.want || ok != c.ok {
			t.Errorf("Compare(%q, %q) = %d, %v; want %d, %v", c.a, c.b, got, ok, c.want, c.ok)
		}
	}
}

// covers the probe's JSON — the shape GET /runtime's host.hostKernel and
// GET /sandboxes' health.isolation.hostKernel carry (docs/protocol/runtime.md).
func TestStateJSON(t *testing.T) {
	b, _ := json.Marshal(State{Release: "6.8.0-45-generic", Distro: "ubuntu", DistroName: "Ubuntu 24.04.1 LTS", Reboot: RebootRequired,
		Reasons: []Reason{{Kind: KindRebootFile, Path: "/run/reboot-required", Packages: []string{"linux-image-6.8.0-90-generic"}, Kernel: true},
			{Kind: KindNewerKernel, Path: "/lib/modules/6.8.0-90-generic", Release: "6.8.0-90-generic"}}})
	want := `{"release":"6.8.0-45-generic","distro":"ubuntu","distroName":"Ubuntu 24.04.1 LTS","reboot":"required","reasons":[` +
		`{"kind":"reboot-required","path":"/run/reboot-required","packages":["linux-image-6.8.0-90-generic"],"kernel":true},` +
		`{"kind":"newer-kernel","path":"/lib/modules/6.8.0-90-generic","release":"6.8.0-90-generic"}]}`
	if string(b) != want {
		t.Errorf("JSON\n %s\nwant\n %s", b, want)
	}
	b, _ = json.Marshal(State{Release: "6.8.0-45-generic", Reboot: RebootUnknown, Note: "why"})
	if string(b) != `{"release":"6.8.0-45-generic","reboot":"unknown","note":"why"}` {
		t.Errorf("unknown's JSON: %s", b)
	}
}

// covers Reason.Says — the words bx doctor prints for each reason.
func TestSays(t *testing.T) {
	for _, c := range []struct {
		r    Reason
		want string
	}{
		{Reason{Kind: KindRebootFile, Path: "/run/reboot-required"}, "/run/reboot-required exists"},
		{Reason{Kind: KindRebootFile, Path: "/run/reboot-required", Packages: []string{"linux-image-6.8.0-90-generic", "libc6"}},
			"/run/reboot-required exists (linux-image-6.8.0-90-generic, libc6)"},
		{Reason{Kind: KindNewerKernel, Path: "/lib/modules/6.8.0-90-generic", Release: "6.8.0-90-generic"},
			"kernel 6.8.0-90-generic is installed (/lib/modules/6.8.0-90-generic)"},
		{Reason{Kind: KindModulesGone, Path: "/usr/lib/modules/6.12.9-arch1-1"},
			"the running kernel's modules directory /usr/lib/modules/6.12.9-arch1-1 is gone (upgraded in place)"},
		{Reason{Kind: KindBootedSystem, Path: "/run/current-system/kernel"}, "/run/current-system/kernel is not the kernel the host booted"},
	} {
		if got := c.r.Says(); got != c.want {
			t.Errorf("%s: %q, want %q", c.r.Kind, got, c.want)
		}
	}
}
