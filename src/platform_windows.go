package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func detectEnv(e *Env) {
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		p, _, _ := k.GetStringValue("SteamPath")
		k.Close()
		e.SteamDir = firstDir(filepath.FromSlash(p))
	}
	if e.SteamDir == "" {
		e.SteamDir = firstDir(filepath.Join(os.Getenv("ProgramFiles(x86)"), "Steam"))
	}
	e.AmazonDB = filepath.Join(os.Getenv("LocalAppData"), "Amazon Games", "Data", "Games", "Sql", "GameInstallInfo.sqlite")
	e.ItchDir = firstDir(filepath.Join(os.Getenv("AppData"), "itch"))
	e.EpicManifests = filepath.Join(os.Getenv("ProgramData"), "Epic", "EpicGamesLauncher", "Data", "Manifests")
}

// regEach ruft fn für jeden Unterschlüssel auf, in der 32- und der 64-Bit-Ansicht.
func regEach(path string, fn func(name string, get func(string) string)) {
	for _, view := range []uint32{registry.WOW64_32KEY, registry.WOW64_64KEY} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.READ|view)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			s, err := registry.OpenKey(registry.LOCAL_MACHINE, path+`\`+n, registry.QUERY_VALUE|view)
			if err != nil {
				continue
			}
			fn(n, func(v string) string {
				x, _, _ := s.GetStringValue(v)
				return strings.Trim(strings.TrimSpace(x), `"`)
			})
			s.Close()
		}
	}
}

const uninstall = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

func (e *Env) scanPlatform() []*Game {
	var out []*Game
	add := func(launcher, key, name, dir string) {
		if key != "" && filepath.IsAbs(dir) {
			if name == "" {
				name = filepath.Base(filepath.Clean(dir))
			}
			out = append(out, newGame(launcher, key, name, dir))
		}
	}

	regEach(`SOFTWARE\GOG.com\Games`, func(id string, get func(string) string) {
		if get("dependsOn") == "" { // DLCs überspringen
			add(LGOG, id, get("gameName"), get("path"))
		}
	})

	ubi := map[string]string{}
	regEach(uninstall, func(id string, get func(string) string) {
		if n, ok := strings.CutPrefix(id, "Uplay Install "); ok {
			ubi[n] = get("DisplayName")
		}
	})
	regEach(`SOFTWARE\Ubisoft\Launcher\Installs`, func(id string, get func(string) string) {
		add(LUbi, id, ubi[id], filepath.FromSlash(get("InstallDir")))
	})

	// EA: jeder Hersteller hat eigene Schlüssel, der Eintrag "Install Dir" ist aber immer gleich.
	for _, p := range []string{`SOFTWARE\EA Games`, `SOFTWARE\Electronic Arts`, `SOFTWARE\EA Sports`, `SOFTWARE\Respawn`, `SOFTWARE\BioWare`, `SOFTWARE\Criterion Games`, `SOFTWARE\Maxis`} {
		regEach(p, func(id string, get func(string) string) {
			dir := get("Install Dir")
			if dir == "" {
				dir = get("InstallDir")
			}
			// Der Ordner __Installer liegt nur bei echten EA-/Origin-Spielen.
			if dir != "" && isDir(filepath.Join(dir, "__Installer")) {
				add(LEA, id, get("DisplayName"), dir)
			}
		})
	}
	regEach(uninstall, func(id string, get func(string) string) {
		dir, pub := get("InstallLocation"), get("Publisher")
		rock := rockstarID.FindStringSubmatch(get("UninstallString"))
		bnet := bnetID.FindStringSubmatch(get("UninstallString"))
		switch {
		case dir == "":
		case rock != nil:
			if k := strings.ToLower(rock[1]); k != "launcher" && k != "socialclub" {
				add(LRockstar, k, get("DisplayName"), dir)
			}
		case bnet != nil: // auch Spiele anderer Hersteller, z. B. Call of Duty
			if bnet[1] != "battle.net" {
				add(LBnet, bnet[1], get("DisplayName"), dir)
			}
		case strings.HasPrefix(pub, "Blizzard Entertainment"):
			if n := get("DisplayName"); n != "Battle.net" {
				add(LBnet, id, n, dir)
			}
		case strings.HasPrefix(pub, "Electronic Arts") && isDir(filepath.Join(dir, "__Installer")):
			add(LEA, get("DisplayName"), get("DisplayName"), dir)
		}
	})

	// Riot (LoL, Valorant) speichert den Pfad in kleinen YAML-Dateien.
	files, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramData"), "Riot Games", "Metadata", "*", "*.product_settings.yaml"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if m := riotPath.FindStringSubmatch(string(b)); m != nil {
			key := strings.TrimSuffix(filepath.Base(f), ".product_settings.yaml")
			if strings.HasPrefix(strings.ToLower(key), "riot") { // der Riot Client selbst
				continue
			}
			add(LRiot, key, "", filepath.FromSlash(m[1]))
		}
	}
	return out
}

var rockstarID = regexp.MustCompile(`(?i)(?:Launcher|uninstall)\.exe.+uninstall=(\w+)`)

var bnetID = regexp.MustCompile(`(?i)Battle\.net.*--uid=([^\s"]+)`)

var riotPath = regexp.MustCompile(`(?m)^product_install_full_path:\s*"?([^"\r\n]+?)"?\s*$`)

func drives() (out []string) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := windows.UTF16PtrFromString(root)
		if windows.GetDriveType(p) == windows.DRIVE_FIXED {
			out = append(out, root)
		}
	}
	return
}

func freeSpace(p string) (int64, error) {
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(u, &free, nil, nil)
	return int64(free), err
}

// openUI öffnet die Oberfläche als eigenes Edge-Fenster, sonst im Standardbrowser.
func openUI(url string) {
	if focusUI() {
		return
	}
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		edge := filepath.Join(os.Getenv(v), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(edge); err == nil && exec.Command(edge, "--app="+url, "--window-size=1180,820").Start() == nil {
			return
		}
	}
	openBrowser(url)
}

func openBrowser(url string) { shell("open", url, "") }

func shell(verb, file, args string) error {
	v, _ := windows.UTF16PtrFromString(verb)
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	a, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, v, f, a, nil, windows.SW_HIDE)
}

func pickFolder() (string, error) {
	const ps = `[Console]::OutputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Windows.Forms;` +
		`$o=New-Object Windows.Forms.Form -Property @{TopMost=$true};` +
		`$d=New-Object Windows.Forms.FolderBrowserDialog; if($d.ShowDialog($o) -eq 'OK'){[Console]::Write($d.SelectedPath)}`
	c := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", ps)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	b, err := c.Output()
	if err != nil {
		return "", errors.New("Ordnerauswahl nicht verfügbar")
	}
	return strings.TrimSpace(string(b)), nil
}

// setupFirewall erlaubt eingehende Verbindungen nur aus dem lokalen Netz. Windows fragt vorher nach Adminrechten.
// Alte Regeln für diese exe werden entfernt, weil eine Sperrregel sonst Vorrang hätte.
func setupFirewall() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.ContainsAny(exe, `%"&^`) {
		return errors.New("Programmpfad enthält ungültige Zeichen (% & ^)")
	}
	args := `/c netsh advfirewall firewall delete rule name=all program="` + exe + `" & ` +
		`netsh advfirewall firewall add rule name="LAN Game Share" dir=in action=allow program="` + exe + `" remoteip=localsubnet profile=any enable=yes`
	return shell("runas", filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), args)
}

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

// keepAwake setzt den Energiespar-Timer zurück, damit der PC während einer Übertragung nicht einschläft.
func keepAwake() { kernel32.NewProc("SetThreadExecutionState").Call(1) }

func alertBox(msg string) {
	t, _ := windows.UTF16PtrFromString("LAN Game Share")
	m, _ := windows.UTF16PtrFromString(msg)
	windows.MessageBox(0, m, t, windows.MB_ICONERROR)
}

// isRunning sucht einen laufenden Prozess nach Dateinamen.
func isRunning(name string) bool {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(h, &p); err == nil; err = windows.Process32Next(h, &p) {
		if strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), name) {
			return true
		}
	}
	return false
}

// Autostart über den Run-Schlüssel des angemeldeten Benutzers, ohne Administratorrechte.
const (
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run` // Schalter im Task-Manager
	runName     = "LAN Game Share"
)

func runCommand() (string, error) {
	exe, err := os.Executable()
	return `"` + exe + `" -no-open`, err
}

func autostart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	have, _, err := k.GetStringValue(runName)
	want, _ := runCommand()
	if err != nil || !strings.EqualFold(have, want) {
		return false
	}
	if s, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.QUERY_VALUE); err == nil {
		defer s.Close()
		if b, _, err := s.GetBinaryValue(runName); err == nil && len(b) > 0 && b[0]&1 == 1 {
			return false
		}
	}
	return true
}

func setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if s, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE); err == nil {
		s.DeleteValue(runName)
		s.Close()
	}
	if !on {
		if err := k.DeleteValue(runName); !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	cmd, err := runCommand()
	if err != nil {
		return err
	}
	return k.SetStringValue(runName, cmd)
}
