package main

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zakijss/minideck/qr"
	"github.com/zakijss/minideck/ui"
)

// TestScreens draws the app's screens to DIR/miniscale-*.png for review.
// It runs only with MINIDECK_GALLERY=DIR set.
func TestScreens(t *testing.T) {
	dir := os.Getenv("MINIDECK_GALLERY")
	if dir == "" {
		t.Skip("set MINIDECK_GALLERY=DIR to draw the screens")
	}
	os.MkdirAll(dir, 0o755)
	f := startFake(t)
	api := newLocalAPI(f.sock)
	appDirTmp := t.TempDir()
	os.WriteFile(filepath.Join(appDirTmp, "autostart"), nil, 0o644)
	newApp := func(name string) *app {
		t.Setenv("MINIDECK_UI_PNG", filepath.Join(dir, "miniscale-"+name+".png"))
		scr, err := ui.Open()
		if err != nil {
			t.Fatal(err)
		}
		a := &app{scr: scr, api: api, dir: appDirTmp, sock: f.sock}
		a.snap = a.fetch()
		return a
	}
	for i, n := range []string{"devices", "exit", "settings", "account"} {
		a := newApp("" + n)
		a.tab = i
		a.draw()
	}
	a := newApp("off")
	a.snap = snapshot{}
	a.draw()
	a = newApp("off-died")
	a.snap = snapshot{why: "It stopped by itself. Its last log lines: 2026/12/20 11:00:00 wgengine: Reconfig: configuring userspace WireGuard config fatal error: runtime: out of memory\n\nNot started again: a game is running."}
	a.draw()
	a = newApp("notanswering")
	a.snap = snapshot{err: errors.New("Get \"http://local-tailscaled.sock/localapi/v0/status\": context deadline exceeded")}
	a.draw()
	a = newApp("taildrop-note")
	a.note = "2 files waiting: Settings › Taildrop"
	a.draw()
	a = newApp("loggedout")
	a.snap.st.BackendState = "NeedsLogin"
	a.draw()
	a = newApp("relogin-notice")
	done := make(chan ui.Event)
	close(done)
	a.scr.Notice(done, "Log in again", noStateNotice)
	a = newApp("login")
	a.loginHost = "Tailscale"
	code, _ := qr.Encode("https://login.tailscale.com/a/1a2b3c4d5e6f7a")
	a.drawLogin("https://login.tailscale.com/a/1a2b3c4d5e6f7a", code, true)
	a = newApp("login-headscale")
	a.loginHost = "hs.example.com"
	hs := "https://hs.example.com/register/mkey:1a2b3c4d5e6f7a8b9c0d"
	code, _ = qr.Encode(hs)
	a.drawLogin(hs, code, false)
	now := time.Now()
	wgst := &wgStatus{Up: true, Addresses: []string{"10.8.0.2/32"}, Peers: []wgPeer{{Endpoint: "203.0.113.7:51820",
		LastHandshake: now.Add(-40 * time.Second).Unix(), Rx: 48 << 20, Tx: 3 << 20}}}
	for name, c := range map[string]struct {
		st       *wgStatus
		imported bool
	}{"wireguard": {wgst, true}, "wireguard-off": {nil, true}, "wireguard-empty": {nil, false},
		"wireguard-waiting": {&wgStatus{Up: true, Peers: []wgPeer{{Endpoint: "203.0.113.7:51820", LastHandshake: now.Add(-2 * time.Hour).Unix()}}}, true}} {
		a = newApp(name)
		var wl ui.List
		wl.Items = wgItems(c.st, "", c.imported, true, now)
		a.drawWG(&wl, c.st, c.imported)
	}
	a = newApp("peer")
	st, _ := api.Status(context.Background())
	var l ui.List
	l.Items = peerItems(st.Peer["k1"], "23 ms, direct")
	top := a.scr.StaticFrame("nas", "100.101.1.2 · online", ui.Hint{Button: "X", Label: "Ping"}, ui.Hint{Button: "B", Label: "Back"})
	l.Draw(a.scr, imageRect(top))
	a.scr.Present()

	// screens with their own loop draw once, then leave on the closed input
	closed := make(chan ui.Event)
	close(closed)
	shots := t.TempDir()
	t.Setenv("MINIDECK_SCREENSHOTS", shots)
	os.WriteFile(filepath.Join(shots, "Super Mario World_000.png"), make([]byte, 120<<10), 0o644)
	os.WriteFile(filepath.Join(shots, "MainUI_001.png"), make([]byte, 90<<10), 0o644)
	for name, f := range map[string]func(a *app){
		"peer-send": func(a *app) { a.peerDetails("n1") },
		"self":      func(a *app) { a.peerDetails("nSelf") },
		"send":      func(a *app) { a.sendScreenshot(a.peer("n1")) },
		"taildrop":  func(a *app) { a.taildrop() },
	} {
		a = newApp(name)
		a.input = closed
		f(a)
	}
	nbst := &nbStatus{Status: "Connected"}
	nbst.FullStatus.ManagementState.URL = nbCloud
	nbst.FullStatus.LocalPeerState.IP, nbst.FullStatus.LocalPeerState.FQDN = "100.90.1.2/16", "miyoo.netbird.cloud"
	nbst.FullStatus.Peers = []nbPeer{{IP: "100.90.1.5", FQDN: "nas.netbird.cloud", ConnStatus: "Connected", Relayed: true},
		{IP: "100.90.1.9", FQDN: "laptop.netbird.cloud", ConnStatus: "Idle"}}
	for name, st := range map[string]*nbStatus{"netbird": nbst, "netbird-login": {Status: "NeedsLogin"}, "netbird-off": nil, "netbird-died": nil} {
		a = newApp(name)
		var nl ui.List
		why := ""
		if name == "netbird-died" {
			why = "It stopped by itself. Its last log lines: fatal error: runtime: out of memory"
		}
		nl.Items = nbItems(st, why, true)
		a.drawNB(&nl, st)
	}
}

func imageRect(top int) image.Rectangle { return image.Rect(20, top, ui.W-26, ui.H-58) }
