package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const acf = `"AppState"
{
	"appid"		"4711"
	"universe"		"1"
	"LauncherPath"		"C:\\Program Files (x86)\\Steam\\steam.exe"
	"name"		"Test \"Game\""
	"StateFlags"		"4"
	"installdir"		"Test Game"
	"LastOwner"		"76561190000000001"
	"SizeOnDisk"		"1234"
	"buildid"		"99"
	"InstalledDepots"
	{
		"4712"
		{
			"manifest"		"1234567890123456789"
			"size"		"1234"
		}
	}
	"UserConfig"
	{
		"language"		"german"
	}
}
`

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, p string, b []byte) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, b, 0o644))
}

func steamDir(t *testing.T) string {
	d := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(d, "steamapps", "common"), 0o755))
	return d
}

type pair struct {
	src, dst *App
	game     string // Spielordner beim Absender
	lib      string // Bibliothek beim Empfänger
	big      []byte
	srv      *httptest.Server
}

func setup(t *testing.T, wrap func(http.Handler) http.Handler) *pair {
	s, d := steamDir(t), steamDir(t)
	p := &pair{game: filepath.Join(s, "steamapps", "common", "Test Game"), lib: d}
	p.big = make([]byte, blockSize*2+12345)
	rand.Read(p.big)
	write(t, filepath.Join(s, "steamapps", "appmanifest_4711.acf"), []byte(acf))
	write(t, filepath.Join(p.game, "data", "big.pak"), p.big)
	write(t, filepath.Join(p.game, "Spiel ä.exe"), []byte("exe"))
	write(t, filepath.Join(p.game, "leer.txt"), nil)
	must(t, os.MkdirAll(filepath.Join(p.game, "saves"), 0o755))
	secret := filepath.Join(t.TempDir(), "geheim.txt")
	write(t, secret, []byte("geheim"))
	must(t, os.Symlink(secret, filepath.Join(p.game, "link.txt")))

	var err error
	p.src, err = newApp(Env{SteamDir: s}, t.TempDir(), 1)
	must(t, err)
	p.dst, err = newApp(Env{SteamDir: d}, t.TempDir(), 2)
	must(t, err)
	p.src.scan()
	if len(p.src.games) != 1 {
		t.Fatalf("Spiele: %+v", p.src.games)
	}
	h := p.src.peerHandler()
	if wrap != nil {
		h = wrap(h)
	}
	p.srv = httptest.NewServer(h)
	t.Cleanup(p.srv.Close)
	must(t, p.dst.connectManual(context.Background(), strings.TrimPrefix(p.srv.URL, "http://")))
	go p.dst.jobLoop()
	return p
}

func (p *pair) share() { p.src.cfg.Shared[p.src.games[0].ID] = true }
func (p *pair) start(t *testing.T) *Job {
	must(t, p.dst.enqueue(p.src.cfg.ID, remote(p.src.games[0]), filepath.Join(p.lib, "steamapps", "common")))
	return p.dst.jobs[len(p.dst.jobs)-1]
}
func (p *pair) scanned(t *testing.T) {
	t.Helper()
	for range 500 {
		p.dst.mu.Lock()
		busy := p.dst.scanning
		p.dst.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("Suche endet nicht")
}
func (p *pair) wait(t *testing.T, j *Job) string {
	t.Helper()
	for range 600 {
		p.dst.mu.Lock()
		s := j.State
		p.dst.mu.Unlock()
		if s != stQueued && s != stRunning {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("Zeitüberschreitung")
	return ""
}
func (p *pair) check(t *testing.T) {
	t.Helper()
	dir := filepath.Join(p.lib, "steamapps", "common", "Test Game")
	b, err := os.ReadFile(filepath.Join(dir, "data", "big.pak"))
	must(t, err)
	if !bytes.Equal(b, p.big) {
		t.Fatal("Inhalt weicht ab")
	}
	for _, f := range []string{"Spiel ä.exe", "leer.txt", "saves"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{markerName, "link.txt"} {
		if _, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			t.Fatal(f + " sollte fehlen")
		}
	}
}

func TestTransferSteam(t *testing.T) {
	p := setup(t, nil)
	p.share()
	j := p.start(t)
	if s := p.wait(t, j); s != stDone {
		t.Fatal(s, j.Error)
	}
	p.check(t)
	if j.Done != j.Total {
		t.Fatalf("Zähler %d von %d", j.Done, j.Total)
	}
	b, err := os.ReadFile(filepath.Join(p.lib, "steamapps", "appmanifest_4711.acf"))
	must(t, err)
	if s := string(b); strings.Contains(s, "76561190000000001") || strings.Contains(s, "Program Files") || !strings.Contains(s, "1234567890123456789") {
		t.Fatal(s)
	}
	gs := p.dst.env.scanGames(nil)
	if len(gs) != 1 || gs[0].Name != `Test "Game"` || gs[0].Partial {
		t.Fatalf("nicht als installiert erkannt: %+v", gs)
	}
	// Ein zweiter Versuch darf nichts überschreiben.
	if s := p.wait(t, p.start(t)); s != stError {
		t.Fatal(s)
	}
}

func TestResumeAndCorruption(t *testing.T) {
	var blocks, corrupt atomic.Int32
	var broken atomic.Bool
	broken.Store(true)
	p := setup(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/block" {
				blocks.Add(1)
				if broken.Load() && r.URL.Query().Get("o") == "33554432" {
					httpErr(w, 404, "weg")
					return
				}
				if !broken.Load() && corrupt.Add(1) == 1 {
					w.Header().Set("Trailer", "X-Sha256")
					w.Write(make([]byte, blockSize))
					w.Header().Set("X-Sha256", "falsch")
					return
				}
			}
			h.ServeHTTP(w, r)
		})
	})
	p.share()
	j := p.start(t)
	if s := p.wait(t, j); s != stError {
		t.Fatal(s)
	}
	parts, _ := filepath.Glob(filepath.Join(j.Dest, "data", "big.pak.*"+partSuffix))
	if len(parts) != 1 {
		t.Fatal("Teildatei fehlt", parts)
	}
	if fi, err := os.Stat(parts[0]); err != nil || fi.Size() < blockSize {
		t.Fatal("erster Block sollte erhalten sein", err)
	}
	broken.Store(false)
	blocks.Store(0)
	p.src.srv.mu.Lock()
	p.src.srv.listings = map[string]*listing{} // Absender wurde neu gestartet
	p.src.srv.mu.Unlock()
	must(t, p.dst.jobAction(j.ID, "resume"))
	if s := p.wait(t, j); s != stDone {
		t.Fatal(s, j.Error)
	}
	p.check(t)
	if n := blocks.Load(); n > 4 { // 2 fehlende Blöcke, 1 beschädigter, höchstens 1 kleine Datei
		t.Fatalf("zu viele Blöcke geladen: %d", n)
	}
	if j.Done != j.Total {
		t.Fatalf("Zähler %d von %d", j.Done, j.Total)
	}
}

func TestExistingFolderUntouched(t *testing.T) {
	p := setup(t, nil)
	p.share()
	f := filepath.Join(p.lib, "steamapps", "common", "Test Game", "mod.txt")
	write(t, f, []byte("meins"))
	j := p.start(t)
	if s := p.wait(t, j); s != stError {
		t.Fatal(s)
	}
	must(t, p.dst.jobAction(j.ID, "discard"))
	if b, _ := os.ReadFile(f); string(b) != "meins" {
		t.Fatal("vorhandene Datei verändert")
	}
}

func TestPinAndSharing(t *testing.T) {
	p := setup(t, nil)
	ctx := context.Background()
	list := func() ([]RemoteGame, error) {
		var gs []RemoteGame
		return gs, p.dst.peerJSON(ctx, p.src.cfg.ID, "GET", "/v1/games", nil, 1<<20, &gs)
	}
	id := p.src.games[0].ID
	files := func() error {
		var fr FilesResp
		return p.dst.peerJSON(ctx, p.src.cfg.ID, "GET", "/v1/games/"+id+"/files", nil, 1<<20, &fr)
	}
	if files() == nil {
		t.Fatal("nicht geteiltes Spiel abrufbar")
	}
	p.share()
	must(t, files())
	p.src.mu.Lock()
	p.src.cfg.PIN = "1234"
	p.src.mu.Unlock()
	if _, err := list(); err == nil || files() == nil {
		t.Fatal("ohne PIN abrufbar")
	}
	if p.dst.peerAuth(ctx, p.src.cfg.ID, "0000") == nil {
		t.Fatal("falsche PIN angenommen")
	}
	must(t, p.dst.peerAuth(ctx, p.src.cfg.ID, "1234"))
	must(t, files())
	res, err := p.dst.peerReq(ctx, p.src.cfg.ID, "GET", "/v1/games/"+id+"/files", nil)
	must(t, err)
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); bytes.Contains(b, []byte("76561190000000001")) || bytes.Contains(b, []byte("LauncherPath")) {
		t.Fatal("Konto-ID oder lokaler Pfad wird verschickt")
	}
	for range 5 {
		p.dst.peerAuth(ctx, p.src.cfg.ID, "0000")
	}
	if err := p.dst.peerAuth(ctx, p.src.cfg.ID, "1234"); err == nil {
		t.Fatal("keine Sperre nach fünf Fehlversuchen")
	}
}

func TestBadPaths(t *testing.T) {
	for _, s := range []string{"", "..", "../x", "a/../b", "/etc/passwd", `a\b`, "C:/x", "a:b", "con", "a/NUL.txt", "x.", "x ", "a//b", markerName, "a" + partSuffix} {
		if checkRel(s) == nil {
			t.Errorf("%q sollte abgelehnt werden", s)
		}
	}
	for _, s := range []string{"a", "a/b.txt", ".egstore/x", "Ünï/ö", "console.txt"} {
		if err := checkRel(s); err != nil {
			t.Error(err)
		}
	}
}

func TestEvilPeer(t *testing.T) {
	p := setup(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/files") {
				id := strings.Split(r.URL.Path, "/")[3]
				writeJSON(w, 200, FilesResp{Game: RemoteGame{ID: id, Launcher: LSteam, Key: "4711"}, DirName: "Test Game",
					Files: []FileEntry{{P: "../../../boese.exe", S: 3}}})
				return
			}
			h.ServeHTTP(w, r)
		})
	})
	p.share()
	if s := p.wait(t, p.start(t)); s != stError {
		t.Fatal(s)
	}
	if _, err := os.Stat(filepath.Join(p.lib, "steamapps", "common", "Test Game")); err == nil {
		t.Fatal("Ordner wurde angelegt")
	}
}

func TestEpic(t *testing.T) {
	man, dst := t.TempDir(), t.TempDir()
	game := filepath.Join(t.TempDir(), "Fort")
	write(t, filepath.Join(game, "a.exe"), []byte("x"))
	guid := strings.Repeat("AB", 16)
	raw, _ := json.Marshal(map[string]any{"DisplayName": "Fort", "AppName": "Fort1", "InstallLocation": game, "InstallationGuid": guid, "InstallSize": 9007199254740993, "FormatVersion": 0})
	write(t, filepath.Join(man, guid+".item"), raw)
	e := Env{EpicManifests: man}
	gs := e.scanGames(nil)
	if len(gs) != 1 || gs[0].Launcher != LEpic {
		t.Fatalf("%+v", gs)
	}
	e2 := Env{EpicManifests: dst}
	must(t, e2.registerEpic(gs[0].Epic, "Fort1", game))
	b, _ := os.ReadFile(filepath.Join(dst, guid+".item"))
	if !strings.Contains(string(b), "9007199254740993") || !strings.Contains(string(b), `"bNeedsValidation": true`) {
		t.Fatal(string(b))
	}
	bad := json.RawMessage(`{"InstallationGuid":"../../x","AppName":"Fort1"}`)
	if e2.registerEpic(bad, "Fort1", game) == nil {
		t.Fatal("böse GUID angenommen")
	}
}

func TestUIProtected(t *testing.T) {
	a, err := newApp(Env{}, t.TempDir(), 1)
	must(t, err)
	u := &uiServer{a: a, token: "geheim", host: "127.0.0.1:5"}
	try := func(host, cookie, hdr string) int {
		r := httptest.NewRequest("POST", "/api/state", strings.NewReader("{}"))
		r.Host = host
		r.Header.Set("Cookie", "lgs="+cookie)
		r.Header.Set("X-LGS", hdr)
		w := httptest.NewRecorder()
		u.handler().ServeHTTP(w, r)
		return w.Code
	}
	if try("127.0.0.1:5", "geheim", "1") != 200 {
		t.Fatal("sollte gehen")
	}
	if try("evil.com", "geheim", "1") != 403 || try("127.0.0.1:5", "x", "1") != 403 || try("127.0.0.1:5", "geheim", "") != 403 {
		t.Fatal("Schutz fehlt")
	}
}

func TestAmazonAndItch(t *testing.T) {
	base := t.TempDir()
	ama, itch, extra := filepath.Join(base, "Ama Spiel"), filepath.Join(base, "itch"), filepath.Join(base, "extra")
	write(t, filepath.Join(ama, "a.exe"), []byte("x"))
	receipt := func(dir, body string) {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write([]byte(body))
		z.Close()
		write(t, filepath.Join(dir, ".itch", "receipt.json.gz"), b.Bytes())
	}
	receipt(filepath.Join(itch, "apps", "eins"), `{"game":{"id":1,"title":"Eins"}}`)
	receipt(filepath.Join(extra, "zwei"), `{"game":{"id":2,"title":"Zwei"}}`)
	mk := func(p string, stmts ...string) {
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		db, err := sql.Open("sqlite", p)
		must(t, err)
		t.Cleanup(func() { db.Close() }) // bleibt offen wie bei einem laufenden Launcher
		for _, s := range append([]string{"PRAGMA journal_mode=WAL"}, stmts...) {
			_, err := db.Exec(s)
			must(t, err)
		}
	}
	adb := filepath.Join(base, "ama db", "GameInstallInfo.sqlite")
	mk(adb, `CREATE TABLE DbSet (Id TEXT, ProductTitle TEXT, InstallDirectory TEXT, Installed INTEGER)`,
		`INSERT INTO DbSet VALUES ('a1','Ama Spiel','`+ama+`',1), ('a2','Weg','/gibtsnicht',0)`)
	mk(filepath.Join(itch, "db", "butler.db"), `CREATE TABLE install_locations (id TEXT, path TEXT)`, `INSERT INTO install_locations VALUES ('x','`+extra+`')`)
	e := Env{AmazonDB: adb, ItchDir: itch}
	var got []string
	for _, g := range e.scanGames(nil) {
		got = append(got, g.Launcher+":"+g.Name)
	}
	if s := strings.Join(got, ","); s != "amazon:Ama Spiel,itch:Eins,itch:Zwei" {
		t.Fatal(s)
	}
}

// Der Absender spielt gerade: Ein Protokoll ändert sich ständig, eine Datei ist gesperrt.
func TestSenderIsPlaying(t *testing.T) {
	retryPause = 10 * time.Millisecond
	var p *pair
	var n atomic.Int32
	p = setup(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/block" {
				os.WriteFile(filepath.Join(p.game, "spiel.log"), bytes.Repeat([]byte("x"), 10+int(n.Add(1))), 0o644)
				p.src.srv.mu.Lock()
				f := p.src.srv.listings[r.URL.Query().Get("l")].files
				p.src.srv.mu.Unlock()
				if i, _ := strconv.Atoi(r.URL.Query().Get("i")); f[i].P == "sperre.db" {
					httpErr(w, 423, "gesperrt")
					return
				}
			}
			h.ServeHTTP(w, r)
		})
	})
	write(t, filepath.Join(p.game, "spiel.log"), []byte("start"))
	write(t, filepath.Join(p.game, "sperre.db"), []byte("db"))
	p.share()
	j := p.start(t)
	if s := p.wait(t, j); s != stDone {
		t.Fatal(s, j.Error)
	}
	p.check(t)
	if !strings.Contains(j.Hints[0], "sperre.db") {
		t.Fatal(j.Hints)
	}
	filepath.WalkDir(j.Dest, func(f string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(f, partSuffix) {
			t.Error("Teildatei übrig: " + f)
		}
		return nil
	})
}

// Startet der Absender neu, meldet sich der Empfänger mit der bekannten PIN selbst wieder an.
func TestPinSurvivesRestart(t *testing.T) {
	p := setup(t, nil)
	p.share()
	p.src.cfg.PIN = "1234"
	must(t, p.dst.peerAuth(context.Background(), p.src.cfg.ID, "1234"))
	p.src.srv.resetTokens()
	j := p.start(t)
	if s := p.wait(t, j); s != stDone {
		t.Fatal(s, j.Error)
	}
	p.check(t)
}

func TestSteamState(t *testing.T) {
	for in, want := range map[string]string{"4": "4", "68": "4", "6": "6", "1026": "2", "": "2"} {
		src := &VDF{IsMap: true}
		src.add("StateFlags", in)
		s, err := steamManifest(src, "1", "x")
		must(t, err)
		v, _ := parseVDF(s)
		if got := v.Get("AppState").Str("StateFlags"); got != want {
			t.Errorf("%q wird %q statt %q", in, got, want)
		}
	}
}

// Suche per UDP: Eine fremde Meldung muss ankommen und beantwortet werden.
func TestDiscover(t *testing.T) {
	a, err := newApp(Env{}, t.TempDir(), 1234)
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fail := make(chan error, 1)
	go func() { fail <- a.discover(ctx) }()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, err)
	defer c.Close()
	msg, _ := json.Marshal(InfoResp{App: appTag, ID: "x", Name: "Anna", Port: 5555})
	buf := make([]byte, 2048)
	for range 20 {
		select {
		case err := <-fail:
			t.Fatal("Suche startet nicht: ", err)
		default:
		}
		c.WriteToUDP(msg, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: peerPort})
		c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		if n, _, err := c.ReadFromUDP(buf); err == nil {
			var in InfoResp
			must(t, json.Unmarshal(buf[:n], &in))
			a.mu.Lock()
			defer a.mu.Unlock()
			if in.ID != a.cfg.ID || a.peers["x"] == nil || a.peers["x"].Addr != "127.0.0.1:5555" {
				t.Fatalf("%+v %+v", in, a.peers)
			}
			return
		}
	}
	t.Fatal("keine Antwort")
}

func TestPresent(t *testing.T) {
	p := setup(t, nil)
	p.share()
	have := func() PeerGame {
		var gs []RemoteGame
		must(t, p.dst.peerJSON(context.Background(), p.src.cfg.ID, "GET", "/v1/games", nil, 1<<20, &gs))
		return p.dst.present(gs)[0]
	}
	if g := have(); g.Have != "" {
		t.Fatalf("%+v", g)
	}
	// anderer Ordner als die Steam-Bibliothek: nur kopiert, nicht installiert
	other := t.TempDir()
	must(t, p.dst.enqueue(p.src.cfg.ID, remote(p.src.games[0]), other))
	if j := p.dst.jobs[0]; p.wait(t, j) != stDone {
		t.Fatal(j.Error)
	}
	dir := filepath.Join(other, "Test Game")
	if g := have(); g.Have != "copied" || g.Where != dir {
		t.Fatalf("%+v", g)
	}
	id := p.src.games[0].ID
	write(t, filepath.Join(dir, markerName), []byte(`{"game":"`+id+`"}`))
	if g := have(); g.Have != "partial" || g.Where != dir {
		t.Fatalf("%+v", g)
	}
	must(t, os.RemoveAll(dir))
	if g := have(); g.Have != "" {
		t.Fatalf("gelöschter Ordner: %+v", g)
	}
	if s := p.wait(t, p.start(t)); s != stDone {
		t.Fatal(s)
	}
	p.dst.scan()
	p.scanned(t)
	if g := have(); g.Have != "installed" {
		t.Fatalf("%+v", g)
	}
	// gleicher Name bei einem anderen Launcher
	p.dst.mu.Lock()
	p.dst.games = []*Game{newGame(LEpic, "x", "TEST game™", other)}
	p.dst.mu.Unlock()
	if g := have(); g.Other != LEpic {
		t.Fatalf("%+v", g)
	}
	// ein böser Ordnername darf nicht aus dem Ziel herausführen
	if g := p.dst.present([]RemoteGame{{ID: "y", Launcher: LSteam, Name: "y", Dir: "../.."}})[0]; g.Have != "" {
		t.Fatalf("%+v", g)
	}
}

// Der Absender sieht Fortschritt und Ende und wird je einmal benachrichtigt.
func TestSenderView(t *testing.T) {
	p := setup(t, nil)
	p.share()
	msgs := make(chan string, 10)
	p.src.notify = func(a, b string) { msgs <- a + ": " + b }
	p.dst.cfg.Name = "Lukas\x07"
	j := p.start(t)
	if s := p.wait(t, j); s != stDone {
		t.Fatal(s, j.Error)
	}
	ups := p.src.srv.uploads()
	for i := 0; i < 50 && (len(ups) == 0 || ups[0].State != upDone); i++ {
		time.Sleep(20 * time.Millisecond)
		ups = p.src.srv.uploads()
	}
	if len(ups) != 1 || ups[0].State != upDone || ups[0].Who != "Lukas" || ups[0].Done != j.Total || ups[0].Total != j.Total {
		t.Fatalf("%+v, erwartet %d", ups, j.Total)
	}
	got := map[string]bool{<-msgs: true, <-msgs: true}
	if !got[`Upload gestartet: Test "Game" an Lukas`] || !got[`Upload abgeschlossen: Test "Game" an Lukas`] {
		t.Fatal(got)
	}
	time.Sleep(50 * time.Millisecond)
	if len(msgs) != 0 {
		t.Fatal("doppelte Benachrichtigung: " + <-msgs)
	}
	if p.src.busy() {
		t.Fatal("fertige Übertragung gilt noch als aktiv")
	}
}

func TestClosedNotice(t *testing.T) {
	a, err := newApp(Env{}, t.TempDir(), 1)
	must(t, err)
	n := 0
	a.notify = func(string, string) { n++ }
	closeDelay = 300 * time.Millisecond
	go func() { time.Sleep(100 * time.Millisecond); a.mu.Lock(); a.lastPoll = time.Now(); a.mu.Unlock() }()
	if a.uiClosed(); n != 0 {
		t.Fatal("Hinweis trotz neu geladener Seite")
	}
	a.uiClosed()
	if a.uiClosed(); n != 1 {
		t.Fatal(n)
	}
}

// Ein Spiel, das während einer laufenden Suche dazukommt, darf nicht fehlen.
func TestScanWhileScanning(t *testing.T) {
	d := steamDir(t)
	for i := range 400 { // viele Einträge, damit die erste Suche lange genug dauert
		write(t, filepath.Join(d, "steamapps", fmt.Sprintf("appmanifest_%d.acf", 10000+i)), []byte(acf))
	}
	a, err := newApp(Env{SteamDir: d}, t.TempDir(), 1)
	must(t, err)
	scanning := func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.scanning }
	id := gameID(LSteam, "4712")
	for i := range 10 {
		dir := filepath.Join(d, "steamapps", "common", "Neu")
		write(t, filepath.Join(dir, "a.exe"), []byte("x"))
		f := filepath.Join(d, "steamapps", "appmanifest_4712.acf")
		go a.scan()
		for !scanning() {
			runtime.Gosched()
		}
		time.Sleep(time.Millisecond)
		write(t, f, []byte(strings.NewReplacer("4711", "4712", "Test Game", "Neu").Replace(acf)))
		a.scan()
		for scanning() {
			time.Sleep(time.Millisecond)
		}
		a.mu.Lock()
		g := a.findLocked(id)
		a.mu.Unlock()
		if g == nil {
			t.Fatalf("Durchlauf %d: Spiel fehlt", i)
		}
		must(t, os.Remove(f))
		a.scan()
	}
}
