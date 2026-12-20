package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zakijss/minideck/ui"
)

func TestNetworkOf(t *testing.T) {
	d := t.TempDir()
	if networkOf(d) != netTailscale {
		t.Fatal("default isn't Tailscale")
	}
	os.WriteFile(filepath.Join(d, "network"), []byte("wireguard\n"), 0o644)
	if networkOf(d) != netWireGuard {
		t.Fatal("network file not read")
	}
}

func TestWGConfigs(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "home.conf"), []byte("# mine\n[Interface]\nPrivateKey = x\n"), 0o600)
	os.WriteFile(filepath.Join(d, "miniscale.conf"), []byte("[Interface]\n"), 0o644) // ours, never offered
	os.WriteFile(filepath.Join(d, "other.conf"), []byte("SOCKS_PORT=1055\n"), 0o644)
	os.WriteFile(filepath.Join(d, "._home.conf"), []byte("[Interface]\n"), 0o644) // macOS litter
	got := wgConfigs(d, filepath.Join(d, "missing"))
	if len(got) != 1 || filepath.Base(got[0]) != "home.conf" {
		t.Fatalf("configs: %v", got)
	}
}

// The status comes over miniscale-wg's unix socket, and a peer counts as
// connected while its handshake is recent.
func TestWGState(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "wg.sock")
	if wgState(sock) != nil {
		t.Fatal("status without miniscale-wg")
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(wgStatus{Up: true, Addresses: []string{"10.0.0.2/32"},
			Peers: []wgPeer{{Endpoint: "vpn.example.com:51820", LastHandshake: now.Add(-30 * time.Second).Unix(), Rx: 3 << 20, Tx: 512}}})
	}))
	defer ln.Close()
	st := wgState(sock)
	if st == nil || len(st.Peers) != 1 || !st.Peers[0].connected(now) {
		t.Fatalf("status: %+v", st)
	}
	items := wgItems(st, "", true, false, now)
	if items[0].Label != "Connected" || items[0].Detail != "↓ 3.0 MB  ↑ 512 B" {
		t.Errorf("first row: %q %q", items[0].Label, items[0].Detail)
	}
	if (wgPeer{LastHandshake: now.Add(-5 * time.Minute).Unix()}).connected(now) || (wgPeer{}).connected(now) {
		t.Error("an old or missing handshake counts as connected")
	}
	if got := wgItems(nil, "", false, false, now)[0].Label; got != "No config yet" {
		t.Errorf("without a config: %q", got)
	}
}

// Reading the status every two seconds must not leave a connection open
// each time: they piled up in the app and in miniscale-wg.
func TestWGStateClosesConnections(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "wg.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var open atomic.Int32
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"up":true}`)) }),
		ConnState: func(_ net.Conn, s http.ConnState) {
			switch s {
			case http.StateNew:
				open.Add(1)
			case http.StateClosed, http.StateHijacked:
				open.Add(-1)
			}
		},
	}
	go srv.Serve(ln)
	defer srv.Close()
	for range 5 {
		if wgState(sock) == nil {
			t.Fatal("no status")
		}
	}
	for i := 0; open.Load() != 0; i++ {
		if i == 100 {
			t.Fatalf("%d connections still open", open.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A status socket that never answers doesn't hold up the keys: the screen
// reads it in the background, so moving and leaving take no reads.
func TestWGScreenDoesntWaitForStatus(t *testing.T) {
	run, err := os.MkdirTemp("", "ms")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(run)
	t.Setenv("MINIDECK_RUN", run)
	ln, err := net.Listen("unix", filepath.Join(run, "wg.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { // accepts, then says nothing
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	scr, _ := lookScreen(t)
	a := &app{scr: scr, dir: t.TempDir(), input: presses(ui.Down, ui.Down, ui.Down, ui.Up, ui.B)}
	start := time.Now()
	if a.runWireGuard() {
		t.Fatal("B switched the network")
	}
	// the first read waits its 2 s timeout; each key used to wait another
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestWatch(t *testing.T) {
	var n atomic.Int32
	kick, done := make(chan struct{}, 1), make(chan struct{})
	defer close(done)
	ch := watch(time.Hour, func() int32 { return n.Add(1) }, kick, done)
	if v := <-ch; v != 1 {
		t.Fatalf("first read %d", v)
	}
	kick <- struct{}{}
	select {
	case v := <-ch:
		if v != 2 {
			t.Errorf("kicked read %d", v)
		}
	case <-time.After(time.Second):
		t.Error("a kick didn't read again")
	}
}
