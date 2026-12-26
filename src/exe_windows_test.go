package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

// TestExe startet die fertige exe auf echtem Windows. Der Test trägt Beispielspiele in die Registry
// ein und läuft deshalb nur, wenn LGS_EXE gesetzt ist (auf den Testrechnern von GitHub).
func TestExe(t *testing.T) {
	exe := os.Getenv("LGS_EXE")
	if exe == "" {
		t.Skip("LGS_EXE nicht gesetzt")
	}
	base := t.TempDir()
	dir := func(n string) string {
		p := filepath.Join(base, n)
		write(t, filepath.Join(p, "spiel.exe"), []byte("x"))
		return p
	}
	reg := func(root registry.Key, path string, vals ...string) {
		k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
		must(t, err)
		defer k.Close()
		for i := 0; i < len(vals); i += 2 {
			must(t, k.SetStringValue(vals[i], vals[i+1]))
		}
	}
	const wow = `SOFTWARE\WOW6432Node\`
	const uni = wow + `Microsoft\Windows\CurrentVersion\Uninstall\`
	steam := filepath.Join(base, "Steam")
	write(t, filepath.Join(steam, "steamapps", "appmanifest_4711.acf"), []byte(acf))
	write(t, filepath.Join(steam, "steamapps", "common", "Test Game", "a.exe"), []byte("x"))
	reg(registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath", filepath.ToSlash(steam))
	reg(registry.LOCAL_MACHINE, wow+`GOG.com\Games\99901`, "gameName", "T-GOG", "path", dir("gog"))
	reg(registry.LOCAL_MACHINE, wow+`Ubisoft\Launcher\Installs\99902`, "InstallDir", filepath.ToSlash(dir("T-Ubisoft"))+"/")
	reg(registry.LOCAL_MACHINE, uni+`LGS Rockstar`, "DisplayName", "T-Rockstar", "InstallLocation", dir("rock"), "UninstallString", `"C:\R\Launcher.exe" -enableFullMode -uninstall=rock5`)
	reg(registry.LOCAL_MACHINE, uni+`LGS Bnet`, "DisplayName", "T-Battle", "Publisher", "Activision", "InstallLocation", dir("bnet"), "UninstallString", `"C:\ProgramData\Battle.net\Agent\Blizzard Uninstaller.exe" --lang=deDE --uid=odin --displayname="T-Battle"`)
	ea := dir("ea")
	must(t, os.MkdirAll(filepath.Join(ea, "__Installer"), 0o755))
	reg(registry.LOCAL_MACHINE, wow+`EA Games\T-EA`, "DisplayName", "T-EA", "Install Dir", ea)
	write(t, filepath.Join(os.Getenv("ProgramData"), "Riot Games", "Metadata", "t.live", "t.live.product_settings.yaml"),
		[]byte("a: 1\nproduct_install_full_path: \""+filepath.ToSlash(dir("T-Riot"))+"\"\n"))

	data := filepath.Join(base, "daten")
	cmd := exec.Command(exe, "-no-open", "-data", data)
	must(t, cmd.Start())
	defer cmd.Process.Kill()
	var url string
	for range 100 {
		if b, err := os.ReadFile(filepath.Join(data, "ui-url")); err == nil && len(b) > 0 {
			url = string(b)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if url == "" {
		t.Fatal("Programm startet nicht")
	}
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	res, err := hc.Get(url)
	must(t, err)
	res.Body.Close()
	api := func(path string, out any) {
		r, _ := http.NewRequest("POST", strings.Split(url, "/?")[0]+"/api/"+path, bytes.NewReader([]byte("{}")))
		r.Header.Set("X-LGS", "1")
		res, err := hc.Do(r)
		must(t, err)
		defer res.Body.Close()
		must(t, json.NewDecoder(res.Body).Decode(out))
	}
	var st struct {
		Warn     string
		IPs      []string
		Scanning bool
		Games    []struct{ Launcher, Name string }
	}
	for range 50 {
		time.Sleep(200 * time.Millisecond)
		if api("state", &st); !st.Scanning && len(st.Games) > 0 {
			break
		}
	}
	got := map[string]string{}
	for _, g := range st.Games {
		got[g.Launcher] = g.Name
	}
	for l, n := range map[string]string{LSteam: `Test "Game"`, LGOG: "T-GOG", LUbi: "T-Ubisoft", LRockstar: "T-Rockstar", LBnet: "T-Battle", LEA: "T-EA", LRiot: "T-Riot"} {
		if got[l] != n {
			t.Errorf("%s: %q statt %q", l, got[l], n)
		}
	}
	if os.Getenv("LGS_WINE") == "" && (st.Warn != "" || len(st.IPs) == 0) {
		t.Errorf("Netzwerk: Warnung %q, IPs %v", st.Warn, st.IPs)
	}
	var ok any
	api("quit", &ok)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		must(t, err)
	case <-time.After(5 * time.Second):
		t.Error("Programm beendet sich nicht")
	}
}

// TestUpdateExe lässt eine alte exe sich selbst auf die neue aktualisieren und neu starten.
func TestUpdateExe(t *testing.T) {
	old, exe := os.Getenv("LGS_OLD_EXE"), os.Getenv("LGS_EXE")
	if old == "" {
		t.Skip("LGS_OLD_EXE nicht gesetzt")
	}
	neu, err := os.ReadFile(exe)
	must(t, err)
	b, err := os.ReadFile(old)
	must(t, err)
	base := t.TempDir()
	path, data := filepath.Join(base, "Mein Programm.exe"), filepath.Join(base, "daten")
	write(t, path, b)
	ln, err := net.Listen("tcp4", "127.0.0.1:47999")
	must(t, err)
	srv := &http.Server{Handler: fakeGitHub("v"+version, neu, "")}
	go srv.Serve(ln)
	defer srv.Close()

	must(t, exec.Command(path, "-no-open", "-data", data).Start())
	client := func(not string) (string, func(string, any)) {
		for range 150 {
			b, _ := os.ReadFile(filepath.Join(data, "ui-url"))
			if u := string(b); u != "" && u != not {
				jar, _ := cookiejar.New(nil)
				hc := &http.Client{Jar: jar, Timeout: 10 * time.Second}
				if res, err := hc.Get(u); err == nil {
					res.Body.Close()
					return u, func(path string, out any) {
						r, _ := http.NewRequest("POST", strings.Split(u, "/?")[0]+"/api/"+path, strings.NewReader("{}"))
						r.Header.Set("X-LGS", "1")
						res, err := hc.Do(r)
						must(t, err)
						defer res.Body.Close()
						must(t, json.NewDecoder(res.Body).Decode(out))
					}
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("Programm startet nicht")
		return "", nil
	}
	var st struct {
		Version string
		Update  updateInfo
	}
	var ok map[string]any
	u, api := client("")
	api("update/check", &ok)
	api("state", &st)
	if st.Version != "0.0.1" || !st.Update.Available {
		t.Fatalf("%+v", st)
	}
	api("update/install", &ok)
	if ok["error"] != nil {
		t.Fatal(ok)
	}
	_, api = client(u)
	api("state", &st)
	if st.Version != version {
		t.Fatalf("nach dem Update läuft %s", st.Version)
	}
	for i := 0; ; i++ {
		if _, err := os.Stat(path + ".alt"); err != nil {
			break
		}
		if i > 100 {
			t.Fatal("alte exe wurde nicht entfernt")
		}
		time.Sleep(100 * time.Millisecond)
	}
	api("quit", &ok)
	time.Sleep(1500 * time.Millisecond)
}

// Das Symbol neben der Uhr braucht einen Desktop. Auf den Testrechnern von GitHub gibt es einen.
func TestTray(t *testing.T) {
	if n := unsafe.Sizeof(notifyIconData{}); n != 976 {
		t.Fatal("notifyIconData hat die falsche Größe: ", n)
	}
	if os.Getenv("LGS_EXE") == "" || os.Getenv("LGS_WINE") != "" {
		t.Skip("kein Desktop")
	}
	tr := startTray(func() {}, func() {})
	defer tr.close()
	<-tr.ready
	if tr.wnd == 0 || !tr.ok {
		t.Fatalf("Symbol fehlt: Fenster %v, Symbol %v", tr.wnd != 0, tr.ok)
	}
	tr.setTip("LAN Game Share\nTest")
	tr.notify("Titel", strings.Repeat("ä", 400))
	time.Sleep(500 * time.Millisecond)
}

func TestAutostart(t *testing.T) {
	if autostart() {
		t.Fatal("Autostart ist schon an")
	}
	defer setAutostart(false)
	must(t, setAutostart(true))
	if !autostart() {
		t.Fatal("Autostart fehlt")
	}
	// im Task-Manager deaktiviert
	k, _, err := registry.CreateKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	must(t, err)
	defer k.Close()
	must(t, k.SetBinaryValue(runName, []byte{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}))
	if autostart() {
		t.Fatal("Task-Manager wird ignoriert")
	}
	must(t, setAutostart(true))
	if !autostart() {
		t.Fatal("lässt sich nicht wieder einschalten")
	}
	must(t, setAutostart(false))
	must(t, setAutostart(false))
	if autostart() {
		t.Fatal("Autostart bleibt an")
	}
}

// Ein laufendes Spiel wird erkannt und nicht angetastet.
func TestGameRunning(t *testing.T) {
	d := t.TempDir()
	self, err := os.ReadFile(os.Args[0])
	must(t, err)
	write(t, filepath.Join(d, "spiel.exe"), self)
	root, err := os.OpenRoot(d)
	must(t, err)
	defer root.Close()
	must(t, notInUse(context.Background(), root, []string{"spiel.exe", "fehlt.dll"}))
	must(t, root.Chmod("spiel.exe", 0o444))
	must(t, notInUse(context.Background(), root, []string{"spiel.exe"}))

	cmd := exec.Command(filepath.Join(d, "spiel.exe"), "-test.run=TestHelperSleep")
	cmd.Env = append(os.Environ(), "LGS_SLEEP=1")
	must(t, cmd.Start())
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	time.Sleep(500 * time.Millisecond)
	if !isRunning("SPIEL.exe") || isRunning("gibtsnicht.exe") {
		t.Error("Prozesssuche falsch")
	}
	if err := notInUse(context.Background(), root, []string{"spiel.exe"}); err == nil {
		t.Error("laufendes Spiel nicht erkannt")
	}
}

func TestHelperSleep(t *testing.T) {
	if os.Getenv("LGS_SLEEP") != "" {
		time.Sleep(20 * time.Second)
	}
}
