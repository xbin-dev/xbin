package acp_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
	"github.com/xbin-dev/xbin/sdk/acp/acptest"
)

// deviceProv is codex's catalog entry pointed at the fake's device method.
func deviceProv(t *testing.T) acp.Provider {
	p, ok := acp.Lookup("codex")
	if !ok {
		t.Fatal("no codex")
	}
	d := *p.Device
	d.Method, d.Page = "fake-device", "https://example.invalid/device"
	p.Device = &d
	return p
}

// startDevice starts a Client with xbind's device options on the fake as
// codex-acp 2.15.0 behaves (--require-login --codex-auth: session/new
// refused signed out, a device code's ChatGPT login in auth.json).
func startDevice(t *testing.T, o acptest.Options, opts acp.ClientOptions) (*acp.Client, string, error) {
	t.Helper()
	home := t.TempDir()
	o.RequireLogin, o.CodexAuth = true, true
	o.Getenv = func(k string) string {
		if k == "HOME" {
			return home
		}
		return ""
	}
	caps := acp.DefaultCaps()
	caps.Elicitation.URL = &struct{}{}
	opts.Caps = &caps
	c := acp.NewWith(opts)
	// the scripted agent writes under home (its sign-in state): it is gone before the directory is removed
	var served sync.WaitGroup
	t.Cleanup(func() { _ = c.Close(); served.Wait() })
	spawn := func(ctx context.Context, cfg acp.Config) (*acp.Process, error) {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		served.Add(1)
		go func() { defer served.Done(); _ = acptest.Serve(inR, outW, o); _ = outW.Close() }()
		return &acp.Process{Stdin: inW, Stdout: outR, Kill: func() { _ = inW.Close(); _ = outR.Close() }}, nil
	}
	go func() {
		for range c.Events() { // drained; the events a device code must never reach are checked by onEvent below
		}
	}()
	err := c.Start(context.Background(), acp.Config{Provider: deviceProv(t), Perms: acp.NewPermissions(), Spawn: spawn, Cwd: home})
	return c, home, err
}

// A device code under PrivateURL: the start refused signed out keeps the
// agent (AwaitDevice); the status's login offers the device sign-in; the page
// and code reach show alone — never an event, State or the pending
// questions; the sign-in completes into auth.json and opens the session.
func TestAuthenticateDevicePrivate(t *testing.T) {
	var seen []acp.Event
	evs := make(chan acp.Event, 256)
	c, home, err := startDeviceWatched(t, acptest.Options{DeviceDelay: 30 * time.Millisecond}, evs)
	if err == nil || !strings.Contains(err.Error(), "Authentication required") {
		t.Fatalf("the signed-out start: %v", err)
	}
	if c.Status() != acp.StatusError {
		t.Fatalf("status %s", c.Status())
	}
	got := make(chan acp.DeviceCode, 1)
	if err := c.AuthenticateDevice(context.Background(), "fake-device", func(d acp.DeviceCode) { got <- d }); err != nil {
		t.Fatal(err)
	}
	d := <-got
	if d.URL != "https://example.invalid/device" || !d.Link || d.Code != "FAKE-12345" || !strings.Contains(d.Message, "FAKE-12345") {
		t.Fatalf("the device code: %+v", d)
	}
	if sid, _ := c.Session(); sid == "" {
		t.Fatal("the session didn't open once signed in")
	}
	b, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil || !strings.Contains(string(b), `"auth_mode": "chatgpt"`) {
		t.Fatalf("auth.json %q (%v)", b, err)
	}
	if len(c.PendingElicitations()) != 0 || len(c.State().Elicitations) != 0 {
		t.Fatal("a device code is a pending question")
	}
	_ = c.Close()
	for e := range evs {
		seen = append(seen, e)
	}
	offered := false
	for _, e := range seen {
		// (the provider's page rides the status's login.device: public, the catalog's)
		if strings.Contains(string(e.Data), "FAKE-12345") || (e.Type != acp.EvStatus && strings.Contains(string(e.Data), "example.invalid")) {
			t.Fatalf("an event carries the device code: %s %s", e.Type, e.Data)
		}
		if e.Type == acp.EvElicitRequest || e.Type == acp.EvElicitResolved {
			t.Fatalf("a device code became a question: %s", e.Data)
		}
		if e.Type == acp.EvStatus && strings.Contains(string(e.Data), `"device":{"method":"fake-device"`) {
			offered = true
		}
	}
	if !offered {
		t.Fatal("no status offered the device sign-in")
	}
}

// startDeviceWatched is startDevice with the events copied to evs (closed
// with the stream).
func startDeviceWatched(t *testing.T, o acptest.Options, evs chan acp.Event) (*acp.Client, string, error) {
	t.Helper()
	home := t.TempDir()
	o.RequireLogin, o.CodexAuth = true, true
	o.Getenv = func(k string) string {
		if k == "HOME" {
			return home
		}
		return ""
	}
	caps := acp.DefaultCaps()
	caps.Elicitation.URL = &struct{}{}
	c := acp.NewWith(acp.ClientOptions{Caps: &caps, PrivateURL: true, AwaitDevice: true})
	var served sync.WaitGroup // (as startDevice)
	t.Cleanup(func() { _ = c.Close(); served.Wait() })
	spawn := func(ctx context.Context, cfg acp.Config) (*acp.Process, error) {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		served.Add(1)
		go func() { defer served.Done(); _ = acptest.Serve(inR, outW, o); _ = outW.Close() }()
		return &acp.Process{Stdin: inW, Stdout: outR, Kill: func() { _ = inW.Close(); _ = outR.Close() }}, nil
	}
	go func() {
		for e := range c.Events() {
			evs <- e
		}
		close(evs)
	}()
	err := c.Start(context.Background(), acp.Config{Provider: deviceProv(t), Perms: acp.NewPermissions(), Spawn: spawn, Cwd: home})
	return c, home, err
}

// Cancelling the context withdraws the sign-in: the adapter hears
// $/cancel_request and cancels its login (codex-acp's account/login/cancel —
// the fake leaves login-cancelled); no login is written; a second sign-in
// may start after. A refusal comes back in the adapter's words. And a url
// question outside a device sign-in is declined, never an event.
func TestAuthenticateDeviceCancelRefuse(t *testing.T) {
	c, home, _ := startDevice(t, acptest.Options{DeviceDelay: time.Hour}, acp.ClientOptions{PrivateURL: true, AwaitDevice: true})
	ctx, cancel := context.WithCancel(context.Background())
	shown := make(chan acp.DeviceCode, 1)
	done := make(chan error, 1)
	go func() { done <- c.AuthenticateDevice(ctx, "fake-device", func(d acp.DeviceCode) { shown <- d }) }()
	<-shown
	if err := c.AuthenticateDevice(context.Background(), "fake-device", func(acp.DeviceCode) {}); !errors.Is(err, acp.ErrDeviceBusy) {
		t.Fatalf("a second sign-in at once: %v", err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled sign-in: %v", err)
	}
	until(t, "the adapter cancels its login", func() bool {
		_, err := os.Stat(filepath.Join(home, ".fakeacp", "login-cancelled"))
		return err == nil
	})
	if _, err := os.Stat(filepath.Join(home, ".codex", "auth.json")); err == nil {
		t.Fatal("a cancelled sign-in wrote a login")
	}

	r, _, _ := startDevice(t, acptest.Options{DeviceRefuse: true}, acp.ClientOptions{PrivateURL: true, AwaitDevice: true})
	err := r.AuthenticateDevice(context.Background(), "fake-device", func(acp.DeviceCode) { t.Error("a refused sign-in showed a code") })
	var re *acp.Error
	if !errors.As(err, &re) || !strings.Contains(strings.ToLower(re.Message), deviceProv(t).Device.Refused) {
		t.Fatalf("the refusal: %v", err)
	}

	// without AwaitDevice a signed-out start closes the agent: nothing to offer
	n, _, _ := startDevice(t, acptest.Options{}, acp.ClientOptions{PrivateURL: true})
	until(t, "the agent closes", func() bool { return n.Status() == acp.StatusExited || n.Status() == acp.StatusError })
	if err := n.AuthenticateDevice(context.Background(), "fake-device", func(acp.DeviceCode) {}); err == nil {
		t.Fatal("a device sign-in on a closed agent")
	}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting: %s", what)
}

// The device page is a link only when it is exactly the provider's page;
// the code is read from the adapter's words only when it is a code.
func TestDevicePageAndCode(t *testing.T) {
	p, _ := acp.Lookup("codex")
	d := p.Device
	for raw, want := range map[string]bool{
		"https://auth.openai.com/codex/device":                      true,
		"http://auth.openai.com/codex/device":                       false,
		"https://auth.openai.com/codex/device?x=1":                  false,
		"https://auth.openai.com/codex/device#x":                    false,
		"https://auth.openai.com/codex/device/":                     false,
		"https://auth.openai.com:443/codex/device":                  false,
		"https://user@auth.openai.com/codex/device":                 false,
		"https://auth.openai.com.evil.example/codex/device":         false,
		"https://evil.example/https://auth.openai.com/codex/device": false,
		"https://AUTH.openai.com/codex/device":                      false,
		"https://auth.openai.com/codex/%64evice":                    false,
		" https://auth.openai.com/codex/device":                     false,
		"https://auth.openai.com/codex/../codex/device":             false,
		"": false,
	} {
		if got := d.DevicePage(raw); got != want {
			t.Errorf("DevicePage(%q) = %v", raw, got)
		}
	}
	for msg, want := range map[string]string{
		"Sign in to ChatGPT and enter this code: ABCD-12345": "ABCD-12345",
		"Sign in to ChatGPT and enter this code: ":           "",
		"Open https://x and enter it":                        "",
		"code: <a href=x>":                                   "",
		"code: ABC":                                          "",
	} {
		if got := acp.DeviceCodeOf(msg); got != want {
			t.Errorf("DeviceCodeOf(%q) = %q", msg, got)
		}
	}
}

// $HOME/.fakeacp/device.json sets a sign-in's page and refusal per home, read
// at each sign-in: one xbind serves several cases (the app's UI tests).
func TestDeviceHomeOverrides(t *testing.T) {
	r, home, _ := startDevice(t, acptest.Options{DeviceDelay: time.Hour}, acp.ClientOptions{PrivateURL: true, AwaitDevice: true})
	dir := filepath.Join(home, ".fakeacp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "device.json"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"refuse": true}`)
	err := r.AuthenticateDevice(context.Background(), "fake-device", func(acp.DeviceCode) { t.Error("a refused sign-in showed a code") })
	var re *acp.Error
	if !errors.As(err, &re) || !strings.Contains(strings.ToLower(re.Message), deviceProv(t).Device.Refused) {
		t.Fatalf("the home's refusal: %v", err)
	}
	write(`{"url": "https://evil.example/device"}`)
	got := make(chan acp.DeviceCode, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = r.AuthenticateDevice(ctx, "fake-device", func(d acp.DeviceCode) { got <- d }) }()
	select {
	case d := <-got:
		if d.URL != "https://evil.example/device" || d.Link {
			t.Fatalf("the home's page: %+v", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no code shown")
	}
}
