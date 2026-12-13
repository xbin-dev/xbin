//go:build linux && integration

package sandbox

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestTerminalGuardKeepsTheToolsWorking runs, under the terminal guard and on
// the real base rootfs (XBIN_TEST_ROOTFS), what a terminal and a coding agent
// run all day — and what the guard is meant to refuse. A tool the rootfs
// lacks is skipped by name; one that is there and fails is the test's
// failure: the guard is a filter in front of every program in the sandbox,
// and a runtime that cannot do without io_uring, or a libc that takes ENOSYS
// badly, would show here and nowhere in a unit test.
func TestTerminalGuardKeepsTheToolsWorking(t *testing.T) {
	rootfs := os.Getenv("XBIN_TEST_ROOTFS")
	if rootfs == "" {
		t.Skip("XBIN_TEST_ROOTFS is not set")
	}
	if _, err := os.Stat(rootfs + "/bin/bash"); err != nil {
		t.Skipf("no bash in %s", rootfs)
	}
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	const script = `
export HOME=/tmp/home PATH=/usr/local/bin:/usr/local/go/bin:/usr/bin:/bin XDG_CACHE_HOME=/tmp/cache GOCACHE=/tmp/gocache GOFLAGS=-mod=mod GOTOOLCHAIN=local GOPROXY=off
mkdir -p $HOME /tmp/w && cd /tmp/w
want() { # want ok|refused name command...
  exp=$1; name=$2; shift 2
  command -v "$1" >/dev/null 2>&1 || { echo "SKIP $name: no $1"; return; }
  out=$("$@" 2>&1); rc=$?
  if [ "$exp" = ok ] && [ $rc -ne 0 ]; then echo "FAIL $name: rc=$rc: $(echo "$out" | tail -3 | tr '\n' ' ')"
  elif [ "$exp" = refused ] && [ $rc -eq 0 ]; then echo "FAIL $name: it worked"
  else echo "PASS $name"; fi
}
# what must keep working
want ok "bash pipeline"      bash -c 'seq 1 1000 | sort -n | tail -1 | grep -q 1000'
want ok "bun runs a script"  bun -e 'const t = await Bun.file("/etc/os-release").text(); await Bun.write("/tmp/w/b.txt", t); const p = Bun.spawnSync(["/bin/true"]); if (p.exitCode !== 0 || !t.length) process.exit(1)'
want ok "bun serves and fetches on loopback" bun -e 'const s = Bun.serve({port: 0, fetch: () => new Response("ok")}); const r = await fetch("http://127.0.0.1:" + s.port); if ((await r.text()) !== "ok") process.exit(1); s.stop(true)'
want ok "opencode starts"    opencode --version
want ok "node runs a script" node -e 'require("fs").writeFileSync("/tmp/w/n.txt","x"); require("child_process").execSync("true")'
want ok "git commit"         bash -c 'git init -q r && cd r && git -c user.name=t -c user.email=t@t commit -q --allow-empty -m x && git log --oneline | grep -q x'
want ok "go build and run"   bash -c 'mkdir -p g && cd g && printf "module g\ngo 1.21\n" > go.mod && printf "package main\nimport (\"fmt\";\"net\")\nfunc main(){l,e:=net.Listen(\"tcp\",\"127.0.0.1:0\");if e!=nil{panic(e)};fmt.Println(l.Addr())}\n" > main.go && go run .'
want ok "python sockets"     python3 -c 'import socket,subprocess; a,b=socket.socketpair(); s=socket.socket(socket.AF_INET6 if socket.has_ipv6 else socket.AF_INET); subprocess.check_call(["true"])'
want ok "ip addr (netlink)"  ip addr show lo
want ok "ping loopback"      ping -c 1 -W 2 127.0.0.1
want ok "unshare -m"         unshare -m true
want ok "unshare -Urn"       unshare -Urn true
want ok "unshare -p -f"      unshare -p -f true
want ok "strace of a child"  strace -f -o /dev/null true
want ok "chroot"             chroot / /bin/true
want ok "dpkg runs"          dpkg --version
want ok "a rename across directories" bash -c 'mkdir -p a b && touch a/f && mv a/f b/f'
# what the guard refuses
want refused "mount tmpfs"       mount -t tmpfs none /mnt
want refused "mount --bind"      mount --bind /tmp /mnt
want refused "umount /proc"      umount -l /proc
want refused "unshare --mount-proc" unshare -m --mount-proc true
want refused "python AF_PACKET"  python3 -c 'import socket; socket.socket(socket.AF_PACKET, socket.SOCK_RAW)'
want refused "python AF_ALG"     python3 -c 'import socket; socket.socket(socket.AF_ALG, socket.SOCK_SEQPACKET)'
want refused "python netfilter netlink" python3 -c 'import socket; socket.socket(socket.AF_NETLINK, socket.SOCK_RAW, 12)'
want refused "mknod a block device" mknod /tmp/w/sda b 8 0
want refused "mknod a character device" mknod /tmp/w/mem c 1 1
[ -e /dev/fuse ] && echo "FAIL /dev/fuse is there" || echo "PASS no /dev/fuse"
for d in /dev/sda /dev/nvme0n1 /dev/mem /dev/kmsg /dev/loop0 /dev/loop-control /dev/mapper; do [ -e $d ] && echo "FAIL $d is in the terminal's /dev"; done; echo "PASS no host device nodes in /dev"
echo DONE
`
	spec := &Spec{
		Lower: []string{rootfs},
		Entry: "/bin/bash", Argv: []string{"bash", "-c", script},
		Env: []string{"PATH=/usr/local/bin:/usr/bin:/bin"}, Cwd: "/",
		HostUID: os.Getuid(), HostGID: os.Getgid(),
		MountGuard: true, NoFollow: true, FollowBase: true,
	}
	cmd, h, err := Launch(spec)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Cleanup()
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err = cmd.Start()
	if err == nil {
		if err = h.SetupUserns(); err != nil {
			_ = cmd.Process.Kill()
		}
		if werr := cmd.Wait(); err == nil {
			err = werr
		}
	}
	out := buf.String()
	if err != nil && strings.Contains(err.Error(), "operation not permitted") {
		t.Skipf("sandbox creation denied by environment: %v\n%s", err, out)
	}
	if !strings.Contains(out, "\nDONE") && !strings.HasPrefix(out, "DONE") {
		t.Fatalf("the script did not finish (%v):\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		switch {
		case strings.HasPrefix(line, "FAIL "):
			t.Error(line)
		case strings.HasPrefix(line, "PASS "), strings.HasPrefix(line, "SKIP "), line == "DONE":
			t.Log(line)
		default:
			t.Log("  " + line)
		}
	}
}
