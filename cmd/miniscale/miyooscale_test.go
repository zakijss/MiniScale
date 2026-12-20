package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zakijss/minideck/ui"
)

// fakeTailscaled serves a few LocalAPI calls on a Unix socket.
type fakeTailscaled struct {
	sock     string
	backend  string // BackendState; Running if empty
	patches  []map[string]any
	logins   int
	deleted  []string
	switched []string
	files    map[string]string
	sent     map[string]string // Taildrop files sent: "node/name" -> contents
	newEmpty bool              // NewProfile was called: list an empty profile p3
}

func startFake(t *testing.T) *fakeTailscaled {
	t.Helper()
	dir, err := os.MkdirTemp("", "ts") // short: Unix socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fakeTailscaled{sock: filepath.Join(dir, "s"), files: map[string]string{"song.mp3": "abc"}, sent: map[string]string{}}
	ln, err := net.Listen("unix", f.sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/localapi/v0/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "local-tailscaled.sock" {
			http.Error(w, "bad host", http.StatusForbidden)
			return
		}
		backend := f.backend
		if backend == "" {
			backend = "Running"
		}
		w.Write([]byte(`{"Version":"1.104.4-t","BackendState":"` + backend + `","Self":{"ID":"nSelf","HostName":"miyoo","Online":true,"DNSName":"miyoo.tail-x.ts.net.","TailscaleIPs":["100.101.1.1","fd7a::1"]},
			"CurrentTailnet":{"Name":"alex@example.com","MagicDNSSuffix":"tail-x.ts.net"},
			"Peer":{"k1":{"ID":"n1","HostName":"nas","DNSName":"nas.tail-x.ts.net.","OS":"linux","TailscaleIPs":["100.101.1.2"],"Online":true,"ExitNodeOption":true},
			        "k2":{"ID":"n2","HostName":"Laptop","DNSName":"laptop.tail-x.ts.net.","OS":"macOS","TailscaleIPs":["100.101.1.3"],"Online":false,"LastSeen":"2026-10-30T10:00:00Z"}}}`))
	})
	mux.HandleFunc("/localapi/v0/prefs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PATCH" {
			var m map[string]any
			json.NewDecoder(r.Body).Decode(&m)
			f.patches = append(f.patches, m)
		}
		w.Write([]byte(`{"WantRunning":true,"CorpDNS":true,"RunSSH":true,"Hostname":"miyoo"}`))
	})
	mux.HandleFunc("/localapi/v0/login-interactive", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "want POST", http.StatusBadRequest)
			return
		}
		f.logins++
		w.WriteHeader(204)
	})
	mux.HandleFunc("/localapi/v0/profiles/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/localapi/v0/profiles/current":
			w.Write([]byte(`{"ID":"p1","Name":"alex@example.com","NodeID":"nSelf","UserProfile":{"LoginName":"alex@example.com"},"NetworkProfile":{"DomainName":"example.com"}}`))
		case r.URL.Path == "/localapi/v0/profiles/" && r.Method == "PUT":
			f.newEmpty = true
			w.WriteHeader(204)
		case r.URL.Path == "/localapi/v0/profiles/":
			empty := ""
			if f.newEmpty {
				empty = `,{"ID":"p3","Name":""}`
			}
			w.Write([]byte(`[{"ID":"p1","Name":"alex@example.com","NodeID":"nSelf","UserProfile":{"LoginName":"alex@example.com"},"NetworkProfile":{"DomainName":"example.com"}},
				{"ID":"p2","Name":"alex@work.example","NodeID":"nW","UserProfile":{"LoginName":"alex@work.example"},"NetworkProfile":{"MagicDNSName":"tail-w.ts.net"}}` + empty + `]`))
		case r.Method == "DELETE":
			f.deleted = append(f.deleted, strings.TrimPrefix(r.URL.Path, "/localapi/v0/profiles/"))
			w.WriteHeader(204)
		case r.Method == "POST":
			f.switched = append(f.switched, strings.TrimPrefix(r.URL.Path, "/localapi/v0/profiles/"))
			w.WriteHeader(204)
		default:
			w.WriteHeader(204)
		}
	})
	mux.HandleFunc("/localapi/v0/files/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/localapi/v0/files/")
		switch {
		case name == "":
			var out []WaitingFile
			for n, c := range f.files {
				out = append(out, WaitingFile{n, int64(len(c))})
			}
			json.NewEncoder(w).Encode(out)
		case r.Method == "DELETE":
			delete(f.files, name)
			w.WriteHeader(204)
		default:
			c, ok := f.files[name]
			if !ok {
				http.Error(w, "no such file", http.StatusNotFound)
				return
			}
			io.WriteString(w, c)
		}
	})
	mux.HandleFunc("PUT /localapi/v0/file-put/{node}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("node") != "n1" {
			http.Error(w, "not a valid target", http.StatusNotFound)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.sent[r.PathValue("node")+"/"+r.PathValue("name")] = string(b)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return f
}

func TestLocalAPI(t *testing.T) {
	f := startFake(t)
	c := newLocalAPI(f.sock)
	ctx := context.Background()
	st, err := c.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.BackendState != "Running" || st.Self.Name() != "miyoo" || len(st.Peer) != 2 || st.Self.IPv4() != "100.101.1.1" {
		t.Errorf("status %+v", st)
	}
	if _, err := c.EditPrefs(ctx, map[string]any{"RouteAll": true}); err != nil {
		t.Fatal(err)
	}
	if p := f.patches[0]; p["RouteAll"] != true || p["RouteAllSet"] != true || len(p) != 2 {
		t.Errorf("patch %v, want RouteAll and RouteAllSet only", p)
	}
	if err := c.LoginInteractive(ctx); err != nil || f.logins != 1 {
		t.Errorf("login: %v %d", err, f.logins)
	}
	ps, err := c.Profiles(ctx)
	if err != nil || len(ps) != 2 || ps[1].Tailnet() != "tail-w.ts.net" || ps[0].Tailnet() != "example.com" {
		t.Errorf("profiles %+v %v", ps, err)
	}
	if err := c.DeleteProfile(ctx, "p2"); err != nil || len(f.deleted) != 1 || f.deleted[0] != "p2" {
		t.Errorf("delete: %v %v", err, f.deleted)
	}
}

func TestSaveTaildropFiles(t *testing.T) {
	f := startFake(t)
	dir := t.TempDir()
	t.Setenv("MINIDECK_TAILDROP", dir)
	os.WriteFile(filepath.Join(dir, "song.mp3"), []byte("old"), 0o644)
	a := &app{api: newLocalAPI(f.sock)}
	n, err := a.saveFiles([]WaitingFile{{"song.mp3", 3}})
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "song (2).mp3"))
	if err != nil || string(b) != "abc" {
		t.Errorf("saved %q %v; the old song.mp3 must stay and the new one get (2)", b, err)
	}
	if len(f.files) != 0 {
		t.Error("not removed from the inbox")
	}
	// a saved file that looks like a temporary one is left alone
	os.WriteFile(filepath.Join(dir, "a.txt.part"), []byte("mine"), 0o644)
	f.files = map[string]string{"a.txt": "new"}
	if _, err := a.saveFiles([]WaitingFile{{"a.txt", 3}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt.part")); string(b) != "mine" {
		t.Errorf("a.txt.part overwritten: %q", b)
	}
	for _, name := range []string{"..", ".", "/"} {
		if _, err := a.saveFiles([]WaitingFile{{name, 1}}); err == nil {
			t.Errorf("saved a file called %q", name)
		}
	}
}

// A bad name doesn't stop the files after it, and names FAT refuses are
// changed into ones it takes.
func TestSaveTaildropKeepsGoing(t *testing.T) {
	f := startFake(t)
	f.files = map[string]string{"Notes: 1?.txt": "n", "song.mp3": "abc"}
	dir := t.TempDir()
	t.Setenv("MINIDECK_TAILDROP", dir)
	a := &app{api: newLocalAPI(f.sock)}
	n, err := a.saveFiles([]WaitingFile{{"gone.txt", 1}, {"Notes: 1?.txt", 1}, {"song.mp3", 3}})
	if n != 2 || err == nil || !strings.Contains(err.Error(), "gone.txt") || strings.Contains(err.Error(), "song") {
		t.Fatalf("%d %v; want 2 saved and only gone.txt reported", n, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "Notes_ 1_.txt")); err != nil || string(b) != "n" {
		t.Errorf("Notes: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "song.mp3")); err != nil || string(b) != "abc" {
		t.Errorf("song: %q %v", b, err)
	}
}

func TestFATName(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg":         "photo.jpg",
		`a\b:c*d?e"f<g>h|i`: "a_b_c_d_e_f_g_h_i",
		"tab\there\x7f":     "tab_here_",
		"trailing. . ":      "trailing",
		"...":               "file",
		"bad\xffutf8":       "bad_utf8",
		"café ☕.txt":        "café ☕.txt",
	} {
		if got := fatName(in); got != want {
			t.Errorf("fatName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A snapshot the poller began reading before an action doesn't replace the
// one read after it.
func TestStaleSnapshotDropped(t *testing.T) {
	a := &app{dir: t.TempDir(), sock: filepath.Join(t.TempDir(), "none")}
	old := a.fetchGen()
	old.boot = true // as things were before the action
	a.refresh()
	a.take(old)
	if a.snap.boot {
		t.Error("a snapshot from before the action was shown")
	}
	cur := a.fetchGen()
	cur.boot = true
	a.take(cur)
	if !a.snap.boot {
		t.Error("a current snapshot was dropped")
	}
}

// Cancelling the login to a new account goes back to the old one and
// removes the empty profile.
func TestAddAccountCancelled(t *testing.T) {
	f := startFake(t)
	f.backend = "NeedsLogin"
	t.Setenv("MINIDECK_UI_PNG", filepath.Join(t.TempDir(), "f.png"))
	scr, err := ui.Open()
	if err != nil {
		t.Fatal(err)
	}
	// Cancelling the choice of server changes nothing.
	in := make(chan ui.Event)
	close(in)
	a := &app{scr: scr, input: in, api: newLocalAPI(f.sock), dir: t.TempDir(), sock: f.sock}
	a.snap = a.fetchGen()
	a.addAccount()
	if len(f.switched) != 0 || len(f.deleted) != 0 {
		t.Fatalf("cancelled server choice: switched to %v, deleted %v", f.switched, f.deleted)
	}

	in = make(chan ui.Event, 1)
	in <- ui.Event{Button: ui.A, Pressed: true} // Tailscale
	close(in)                                   // then leaving the login screen at once, as B does
	a.input = in
	a.addAccount()
	if !slices.Equal(f.switched, []string{"p1"}) || !slices.Equal(f.deleted, []string{"p3"}) {
		t.Errorf("switched to %v, deleted %v; want back to p1 and p3 deleted", f.switched, f.deleted)
	}
}

// Turning on with a saved state this device can't open starts afresh for a
// new login instead of failing the same way every time.
func TestTurnOnUnreadableState(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := `echo "$1" >> "` + calls + `"
case "$1" in
start) echo "could not decrypt state (different device or flash wiped): log in again"; exit 3 ;;
esac
`
	os.WriteFile(filepath.Join(dir, "miniscale.sh"), []byte(script), 0o644)
	os.WriteFile(filepath.Join(dir, "state.enc"), []byte("sealed elsewhere"), 0o644)
	t.Setenv("MINIDECK_UI_PNG", filepath.Join(t.TempDir(), "f.png"))
	scr, err := ui.Open()
	if err != nil {
		t.Fatal(err)
	}
	in := make(chan ui.Event)
	close(in)
	a := &app{scr: scr, input: in, dir: dir, sock: filepath.Join(dir, "none")}
	a.turnOn()
	b, _ := os.ReadFile(calls)
	if got := strings.Fields(string(b)); !slices.Equal(got, []string{"start", "fresh"}) {
		t.Errorf("miniscale.sh ran with %q, want start then fresh", got)
	}
	if err := a.script("start"); !isNoState(err) || err.Error() != "could not decrypt state (different device or flash wiped): log in again" {
		t.Errorf("script error %#v", err)
	}
}

func TestStates(t *testing.T) {
	for want, s := range map[state]snapshot{
		stOff:        {},
		stRunning:    {on: true, st: &Status{BackendState: "Running"}},
		stStopped:    {on: true, st: &Status{BackendState: "Stopped"}},
		stNeedsLogin: {on: true, st: &Status{BackendState: "NeedsLogin"}},
		stNeedsAuth:  {on: true, st: &Status{BackendState: "NeedsMachineAuth"}},
		stStarting:   {on: true, st: &Status{BackendState: "Starting"}},
	} {
		if got := s.state(); got != want {
			t.Errorf("%+v: %v, want %v", s.st, got, want)
		}
	}
}

func TestHostnames(t *testing.T) {
	for _, ok := range []string{"miyoo", "miyoo-plus-2", "A1"} {
		if checkHostname(ok) != nil {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "-miyoo", "miyoo-", "my miyoo", "miyoo.local", strings.Repeat("a", 64)} {
		if checkHostname(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestConfDefaults(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "miniscale.conf"), []byte("# settings\nTS_HOSTNAME=\"handheld\"\nTS_SSH=false\n"), 0o644)
	if n, ssh := confDefaults(dir); n != "handheld" || ssh {
		t.Errorf("%q %v", n, ssh)
	}
	if n, ssh := confDefaults(t.TempDir()); n != "miyoo" || !ssh {
		t.Errorf("defaults %q %v", n, ssh)
	}
}

func TestSplitLink(t *testing.T) {
	lines := splitLink("https://login.tailscale.com/a/1a2b3c4d5e6f7a", 160)
	if strings.Join(lines, "") != "login.tailscale.com/a/1a2b3c4d5e6f7a" || len(lines) < 2 {
		t.Errorf("%q", lines)
	}
}

func TestAgo(t *testing.T) {
	if ago(time.Time{}) != "never" || ago(time.Now().Add(-3*time.Hour)) != "3 hours ago" {
		t.Error(ago(time.Now().Add(-3 * time.Hour)))
	}
}

func TestTaggedProfile(t *testing.T) {
	var p Profile
	p.Name = "miyoo.tail-x.ts.net"
	p.UserProfile.LoginName = "miyoo.tail-x.ts.net"
	p.NetworkProfile.MagicDNSName = "tail-x.ts.net"
	p.NetworkProfile.DomainName = "alex@example.com"
	if !p.Tagged() || p.Login() != "alex@example.com" || p.About() != "tagged device · tail-x.ts.net" {
		t.Errorf("tagged: %v %q %q", p.Tagged(), p.Login(), p.About())
	}
	p.UserProfile.LoginName = "alex@example.com"
	if p.Tagged() || p.Login() != "alex@example.com" || p.About() != "alex@example.com" {
		t.Errorf("person: %v %q %q", p.Tagged(), p.Login(), p.About())
	}
}

// tailscaled running but not answering is restarted: start alone would
// find it already running and do nothing.
func TestTurnOnRestartsWhenNotAnswering(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	os.WriteFile(filepath.Join(dir, "miniscale.sh"), []byte(`echo "$1" >> "`+calls+`"`+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "state.enc"), []byte("sealed"), 0o644)
	t.Setenv("MINIDECK_UI_PNG", filepath.Join(t.TempDir(), "f.png"))
	scr, err := ui.Open()
	if err != nil {
		t.Fatal(err)
	}
	in := make(chan ui.Event)
	close(in)
	a := &app{scr: scr, input: in, dir: dir, sock: filepath.Join(dir, "none")}
	a.snap.err = errors.New("connection refused")
	a.turnOn()
	b, _ := os.ReadFile(calls)
	if got := strings.Fields(string(b)); !slices.Equal(got, []string{"stop", "start"}) {
		t.Errorf("miniscale.sh ran with %q, want stop then start", got)
	}
}

func TestTaildropNote(t *testing.T) {
	a := &app{}
	a.take(snapshot{files: []WaitingFile{{Name: "a.txt"}}})
	if a.note != "1 file waiting: Settings › Taildrop" {
		t.Errorf("new file: note %q", a.note)
	}
	a.note = ""
	a.take(snapshot{files: []WaitingFile{{Name: "a.txt"}}})
	a.take(snapshot{})
	if a.note != "" {
		t.Errorf("no new file: note %q", a.note)
	}
}

func TestOnlineCount(t *testing.T) {
	f := startFake(t)
	a := &app{api: newLocalAPI(f.sock), dir: t.TempDir(), sock: f.sock}
	a.snap = a.fetch()
	if it := a.deviceItems()[0]; it.Detail != "1 of 2 online" {
		t.Errorf("this Miyoo's row: %q", it.Detail)
	}
}

// This Miyoo's row opens its own details: the full name others reach it by.
func TestSelfDetails(t *testing.T) {
	f := startFake(t)
	a := &app{api: newLocalAPI(f.sock), dir: t.TempDir(), sock: f.sock}
	a.snap = a.fetch()
	r, _ := a.deviceItems()[0].Value.(row)
	p := a.peer(r.id)
	if r.kind != "peer" || p == nil || p != a.snap.st.Self {
		t.Fatalf("this Miyoo's row %+v opens %v", r, p)
	}
	if it := peerItems(p, "")[1]; it.Sub != "miyoo.tail-x.ts.net" {
		t.Errorf("name row: %+v", it)
	}
}

func TestControlAddress(t *testing.T) {
	for in, want := range map[string]string{
		"hs.example.com":              "https://hs.example.com",
		" https://hs.example.com/ ":   "https://hs.example.com",
		"http://10.0.0.5:8080":        "http://10.0.0.5:8080",
		"https://example.com/hs/":     "https://example.com/hs",
		"ftp://hs.example.com":        "",
		"https://":                    "",
		"https://hs.example.com/?x=1": "",
	} {
		got, err := controlAddress(in)
		if (err != nil) != (want == "") || got != want {
			t.Errorf("controlAddress(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if !isTailscale("") || !isTailscale(tailscaleControl) || isTailscale("https://hs.example.com") {
		t.Error("isTailscale")
	}
	p := Profile{ControlURL: "https://hs.example.com"}
	p.NetworkProfile.DomainName = "hs.net"
	if got := p.About(); got != "hs.net · hs.example.com" {
		t.Errorf("About = %q", got)
	}
	p.ControlURL = tailscaleControl
	if got := p.About(); got != "hs.net" {
		t.Errorf("About on Tailscale = %q", got)
	}
}

// A screenshot is sent to a device of the same user with Taildrop; the
// newest is offered first.
func TestSendScreenshot(t *testing.T) {
	f := startFake(t)
	shots := t.TempDir()
	t.Setenv("MINIDECK_SCREENSHOTS", shots)
	old := time.Now().Add(-time.Hour)
	os.WriteFile(filepath.Join(shots, "old.png"), []byte("old"), 0o644)
	os.Chtimes(filepath.Join(shots, "old.png"), old, old)
	os.WriteFile(filepath.Join(shots, "new game.png"), []byte("png"), 0o644)
	os.WriteFile(filepath.Join(shots, ".hidden"), nil, 0o644)
	if got := screenshots(shots); len(got) != 2 || got[0].info.Name() != "new game.png" {
		t.Fatalf("screenshots: %v", got)
	}
	t.Setenv("MINIDECK_UI_PNG", filepath.Join(t.TempDir(), "f.png"))
	scr, err := ui.Open()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{scr: scr, api: newLocalAPI(f.sock), dir: t.TempDir(), sock: f.sock}
	a.snap = a.fetch()
	nas, laptop := a.peer("n1"), a.peer("n2")
	if !a.canSend(nas) || a.canSend(laptop) || a.canSend(a.snap.st.Self) {
		t.Fatal("canSend: want the online peer only")
	}
	a.input = presses(ui.A) // the first: the newest
	if note := a.sendScreenshot(nas); note != "Sent new game.png" {
		t.Errorf("note %q", note)
	}
	if f.sent["n1/new game.png"] != "png" || len(f.sent) != 1 {
		t.Errorf("sent %v", f.sent)
	}
	tagged := *nas
	tagged.Tags = []string{"tag:server"}
	if a.canSend(&tagged) {
		t.Error("a tagged device takes files")
	}
	if err := a.sendFile("n2", filepath.Join(shots, "old.png")); err == nil || err.Error() != "not a valid target" {
		t.Errorf("send to another target: %v", err)
	}
}

// While off, the screens say why the network stopped by itself, as the
// saver wrote it in miniscale.log, until it is started or stopped again.
func TestOffReason(t *testing.T) {
	d := t.TempDir()
	logf := filepath.Join(d, "miniscale.log")
	write := func(lines ...string) {
		os.WriteFile(logf, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
	if offReason(d) != "" {
		t.Error("a reason without a log")
	}
	write("2026-12-20 10:00:00 started: backend=Running ip=100.64.0.2",
		"2026-12-20 11:00:00 tailscale stopped by itself: fatal error: runtime: out of memory ",
		"2026-12-20 11:00:00 not started again: a game is running")
	got := offReason(d)
	if !strings.Contains(got, "out of memory") || !strings.Contains(got, "Not started again: a game is running.") {
		t.Errorf("reason %q", got)
	}
	a := &app{dir: d, sock: filepath.Join(d, "none")}
	a.snap = a.fetch()
	if a.snap.why != got || a.subtitle() != "Stopped by itself" {
		t.Errorf("snapshot %q, subtitle %q", a.snap.why, a.subtitle())
	}
	write("2026-12-20 11:00:00 netbird stopped by itself: ", "2026-12-20 11:01:00 started: NetBird")
	if got := offReason(d); got != "" {
		t.Errorf("reason after a start: %q", got)
	}
	write("2026-12-20 11:00:00 wireguard stopped by itself: ")
	if got := offReason(d); got != "It stopped by itself" {
		t.Errorf("reason without log lines: %q", got)
	}
	if it := wgItems(nil, got, true, false, time.Now()); it[1].Label != "Stopped by itself" {
		t.Errorf("WireGuard rows: %q", it[1].Label)
	}
	if it := nbItems(nil, got, false); it[1].Label != "Stopped by itself" {
		t.Errorf("NetBird rows: %q", it[1].Label)
	}
}
