package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCmpVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
		ok   bool
	}{
		{"99", "100", -1, true}, {"100", "99", 1, true}, {"5", "5", 0, true}, {"", "5", 0, false},
		{"1.2.10", "1.2.9", 1, true}, {"1.2", "1.2.1", -1, true}, {"1.0.4", "1.0.5-hotfix", -1, true},
		{"1.0.5", "1.0.5-hotfix", 0, false}, {"++F+Release-27.00-CL-29", "++F+Release-27.10-CL-3", -1, true},
		{"a3f9", "77be", 0, false}, {"beta", "alpha", 0, false}, {"56789012345678901234567", "56789012345678901234568", -1, true},
	} {
		got, ok := cmpVersion(c.a, c.b)
		if ok != c.ok || ok && max(-1, min(1, got)) != c.want {
			t.Errorf("%q %q: %d %t", c.a, c.b, got, ok)
		}
	}
}

func TestGameVersion(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "__Installer", "installerdata.xml"), []byte(`<DiPManifest version="4.0"><buildMetaData><gameVersion version="1.96.365.1230"/></buildMetaData></DiPManifest>`))
	write(t, filepath.Join(d, "goggame-77.info"), []byte(`{"buildId":"5689","gameId":"77"}`))
	write(t, filepath.Join(d, ".build.info"), []byte("Branch!STRING:0|Active!DEC:1|Version!STRING:0|Product!STRING:0\r\neu|0|9.9|x\r\neu|1|12.0.1.66192|wow\r\n"))
	for l, want := range map[string]string{LEA: "1.96.365.1230", LGOG: "5689", LBnet: "12.0.1.66192", LUbi: ""} {
		if v := gameVersion(newGame(l, "77", "x", d)); v != want {
			t.Errorf("%s: %q", l, v)
		}
	}
	if v := gameVersion(&Game{Launcher: LEpic, Epic: []byte(`{"AppVersionString":"1.5"}`)}); v != "1.5" {
		t.Error(v)
	}
}

// oldInstall legt beim Empfänger Version 98 desselben Spiels an.
func oldInstall(t *testing.T, p *pair) (dir string, before map[string]string) {
	dir = filepath.Join(p.lib, "steamapps", "common", "Test Game")
	old := bytes.Clone(p.big)
	old[blockSize+5] ^= 1 // gleiche Größe, anderer Inhalt
	write(t, filepath.Join(dir, "data", "big.pak"), old)
	write(t, filepath.Join(dir, "gleich.bin"), []byte("gleich"))
	write(t, filepath.Join(p.game, "gleich.bin"), []byte("gleich"))
	write(t, filepath.Join(dir, "Spiel ä.exe"), []byte("alte exe"))
	write(t, filepath.Join(dir, "mod.dll"), []byte("eigene Mod"))
	write(t, filepath.Join(dir, "settings.ini"), []byte("meine"))
	write(t, filepath.Join(p.game, "settings.ini"), []byte("fremde"))
	write(t, filepath.Join(p.game, "Saves", "1.dat"), []byte("fremder Stand"))
	write(t, filepath.Join(p.game, "neu", "neu.txt"), []byte("neu"))
	s := strings.NewReplacer(`"99"`, `"98"`, `"german"`, `"french"`, "000001", "000002", `"buildid"`, "\"TargetBuildID\"\t\"99\"\n\t\"buildid\"").Replace(acf)
	write(t, filepath.Join(p.lib, "steamapps", "appmanifest_4711.acf"), []byte(s))
	p.src.scan()
	p.dst.scan()
	p.share()
	return dir, tree(t, dir)
}

func tree(t *testing.T, dir string) map[string]string {
	out := map[string]string{}
	must(t, filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			b, e := os.ReadFile(p)
			r, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(r)], err = string(b), e
		}
		return err
	}))
	return out
}

func sameTree(t *testing.T, a, b map[string]string) {
	t.Helper()
	for k := range a {
		if a[k] != b[k] {
			t.Errorf("%s weicht ab", k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			t.Errorf("%s ist zu viel", k)
		}
	}
}

func (p *pair) update(t *testing.T) *Job {
	t.Helper()
	must(t, p.dst.enqueueUpdate(p.src.cfg.ID, remote(p.src.games[0])))
	return p.dst.jobs[len(p.dst.jobs)-1]
}

func TestGameUpdate(t *testing.T) {
	p := setup(t, nil)
	dir, want := oldInstall(t, p)
	if g := p.dst.present([]RemoteGame{remote(p.src.games[0])})[0]; g.Have != "installed" || g.Order != -1 || g.Mine != "98" || g.Version != "99" {
		t.Fatalf("%+v", g)
	}
	if g := p.src.present([]RemoteGame{remote(p.dst.games[0])})[0]; g.Order != 1 {
		t.Fatalf("%+v", g)
	}
	if p.src.enqueueUpdate("x", remote(p.dst.games[0])) == nil {
		t.Fatal("ältere Version angenommen")
	}
	j := p.update(t)
	if s := p.wait(t, j); s != stDone {
		t.Fatal(s, j.Error)
	}
	// big.pak, exe und neue Datei, aber nicht die gleiche Datei
	if n := int64(len(p.big) + 3 + 3); j.Total != n {
		t.Errorf("geladen %d statt %d", j.Total, n)
	}
	want["data/big.pak"], want["Spiel ä.exe"], want["neu/neu.txt"], want["leer.txt"] = string(p.big), "exe", "neu", ""
	sameTree(t, want, tree(t, dir))

	b, err := os.ReadFile(filepath.Join(p.lib, "steamapps", "appmanifest_4711.acf"))
	must(t, err)
	r, err := parseVDF(string(b))
	must(t, err)
	app := r.Get("AppState")
	if app.Str("buildid") != "99" || app.Get("TargetBuildID") != nil || app.Str("StateFlags") != "4" || app.Get("UserConfig").Str("language") != "french" ||
		app.Str("LastOwner") != "76561190000000002" || app.Get("InstalledDepots").Get("4712").Str("manifest") != "1234567890123456789" {
		t.Error(string(b))
	}
	p.dst.scan()
	p.scanned(t)
	if g := p.dst.present([]RemoteGame{remote(p.src.games[0])})[0]; g.Order != 0 || g.Have != "installed" {
		t.Errorf("%+v", g)
	}
}

// Läuft Steam oder scheitert der Eintrag, bleibt das Spiel genau wie vorher.
func TestGameUpdateFails(t *testing.T) {
	defer func() { procRunning = isRunning }()
	p := setup(t, nil)
	dir, before := oldInstall(t, p)
	procRunning = func(n string) bool { return n == "steam.exe" }
	j := p.update(t)
	if s := p.wait(t, j); s != stError || j.Error != "Steam ist geöffnet" {
		t.Fatal(s, j.Error)
	}
	procRunning = func(string) bool { return false }
	// Der Eintrag lässt sich nicht schreiben: ein Ordner blockiert die Zwischendatei.
	block := filepath.Join(p.lib, "steamapps", "appmanifest_4711.acf.lgs-tmp")
	must(t, os.Mkdir(block, 0o755))
	must(t, p.dst.jobAction(j.ID, "resume"))
	if s := p.wait(t, j); s != stError {
		t.Fatal(s)
	}
	must(t, p.dst.jobAction(j.ID, "discard"))
	sameTree(t, before, tree(t, dir))
	must(t, os.Remove(block))
	j = p.update(t)
	if s := p.wait(t, j); s != stDone {
		t.Fatal(s, j.Error)
	}
}

// Absturz an jeder Stelle des Tauschs: danach ist der alte Stand vollständig wieder da.
func TestSwapRecovery(t *testing.T) {
	files := []string{"a.exe", "data/b.pak", "neu/c.txt"}
	for stop := 0; stop <= 6; stop++ {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			d := t.TempDir()
			write(t, filepath.Join(d, "a.exe"), []byte("alt a"))
			write(t, filepath.Join(d, "data", "b.pak"), []byte("alt b"))
			write(t, filepath.Join(d, "bleibt.txt"), []byte("x"))
			before := tree(t, d)
			for _, f := range files {
				write(t, filepath.Join(d, updNew, f), []byte("neu "+f))
			}
			root, err := os.OpenRoot(d)
			must(t, err)
			defer root.Close()
			b, _ := json.Marshal(swapPlan{files})
			must(t, root.WriteFile(updPlan, b, 0o644))
			n := 0
			for _, f := range files { // wie swapFiles, bricht aber nach stop Schritten ab
				p := filepath.FromSlash(f)
				if n < stop && exists(root, p) {
					must(t, moveFile(context.Background(), root, p, filepath.Join(updOld, p)))
					n++
				}
				if n < stop {
					must(t, moveFile(context.Background(), root, filepath.Join(updNew, p), p))
					n++
				}
			}
			a, err := newApp(Env{}, t.TempDir(), 1)
			must(t, err)
			a.games = []*Game{newGame(LSteam, "1", "x", d)}
			a.recoverUpdates()
			for _, f := range files {
				if b, _ := root.ReadFile(filepath.Join(updNew, filepath.FromSlash(f))); string(b) != "neu "+f {
					t.Errorf("geholte Datei %s fehlt", f)
				}
			}
			must(t, root.RemoveAll(updDir))
			sameTree(t, before, tree(t, d))
		})
	}
}

func TestGameUpdateEpic(t *testing.T) {
	d := t.TempDir()
	e := &Env{EpicManifests: d}
	item := func(guid, ver string) string {
		return fmt.Sprintf(`{"AppName":"App","DisplayName":"E","InstallationGuid":"%s","InstallLocation":"/alt","AppVersionString":"%s"}`, guid, ver)
	}
	a, b := strings.Repeat("A", 32), strings.Repeat("B", 32)
	write(t, filepath.Join(d, a+".item"), []byte(item(a, "1.0")))
	write(t, filepath.Join(d, "andere.item"), []byte(`{"AppName":"X","InstallLocation":"/x"}`))
	g := newGame(LEpic, "App", "E", t.TempDir())
	must(t, e.updateRecord(g, &FilesResp{Epic: []byte(item(b, "1.1"))}))
	fs, _ := filepath.Glob(filepath.Join(d, "*"))
	got := e.scanEpic()
	if len(fs) != 2 || len(got) != 2 {
		t.Fatal(fs)
	}
	for _, x := range got {
		if x.Key == "App" && (gameVersion(x) != "1.1" || x.Dir != g.Dir) {
			t.Errorf("%+v", x)
		}
	}
}

// Ist eine Datei beim Absender dauerhaft gesperrt, wird nichts getauscht.
func TestGameUpdateLocked(t *testing.T) {
	p := setup(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/block" {
				httpErr(w, 423, "Datei in Benutzung")
				return
			}
			h.ServeHTTP(w, r)
		})
	})
	dir, before := oldInstall(t, p)
	j := p.update(t)
	if s := p.wait(t, j); s != stError || j.Error != "Dateien beim Absender in Benutzung" {
		t.Fatal(s, j.Error)
	}
	dropUpdate(dir)
	sameTree(t, before, tree(t, dir))
	if checkRel(updDir+"/plan.json") == nil || checkRel(strings.ToUpper(updDir)+"/x") == nil {
		t.Error(errors.New("Zwischenordner von außen beschreibbar"))
	}
}
