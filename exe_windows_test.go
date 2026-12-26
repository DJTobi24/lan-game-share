package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
