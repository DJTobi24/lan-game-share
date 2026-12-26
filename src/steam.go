package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// steamLibraries liefert alle Steam-Bibliotheksordner (die Ordner, die "steamapps" enthalten).
func (e *Env) steamLibraries() []string {
	if e.SteamDir == "" {
		return nil
	}
	libs := []string{}
	add := func(p string) {
		if p == "" || !isDir(filepath.Join(p, "steamapps")) {
			return
		}
		p = filepath.Clean(p)
		for _, l := range libs {
			if samePath(l, p) {
				return
			}
		}
		libs = append(libs, p)
	}
	add(e.SteamDir)
	b, err := os.ReadFile(filepath.Join(e.SteamDir, "steamapps", "libraryfolders.vdf"))
	if err != nil {
		return libs
	}
	root, err := parseVDF(string(b))
	if err != nil {
		return libs
	}
	for _, k := range root.Get("libraryfolders").kids() {
		if _, err := strconv.Atoi(k.Key); err != nil {
			continue
		}
		if k.IsMap {
			add(k.Str("path"))
		} else {
			add(k.Value) // altes Format
		}
	}
	return libs
}

func (n *VDF) kids() []*VDF {
	if n == nil {
		return nil
	}
	return n.Kids
}

func (e *Env) scanSteam() []*Game {
	var out []*Game
	for _, lib := range e.steamLibraries() {
		files, _ := filepath.Glob(filepath.Join(globEscape(lib), "steamapps", "appmanifest_*.acf"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			root, err := parseVDF(string(b))
			if err != nil {
				continue
			}
			app := root.Get("AppState")
			id, dir := app.Str("appid"), app.Str("installdir")
			// 228980 sind nur die gemeinsamen Laufzeitpakete von Steam.
			if id == "" || id == "228980" || checkName(dir) != nil {
				continue
			}
			g := newGame(LSteam, id, app.Str("name"), filepath.Join(lib, "steamapps", "common", dir))
			g.Size, _ = strconv.ParseInt(app.Str("SizeOnDisk"), 10, 64)
			g.Partial = !steamComplete(app)
			// Konto-ID und lokale Pfade verlassen diesen PC nicht.
			app.Kids = slices.DeleteFunc(app.Kids, func(k *VDF) bool {
				return strings.EqualFold(k.Key, "LastOwner") || strings.EqualFold(k.Key, "LauncherPath")
			})
			g.Steam = app
			out = append(out, g)
		}
	}
	return out
}

// globEscape schützt Sonderzeichen in Pfaden. Unter Windows kennt Glob kein Escape,
// dort sind [ ] als Zeichenklasse nötig.
func globEscape(p string) string {
	return strings.ReplaceAll(p, "[", "[[]")
}

// steamComplete: installiert (4) und kein offenes Update. 64 heißt nur, dass das Spiel gerade läuft.
func steamComplete(app *VDF) bool {
	n, err := strconv.Atoi(app.Str("StateFlags"))
	return err == nil && n&^64 == 4
}

var digits = regexp.MustCompile(`^[0-9]{1,20}$`)

// steamManifest baut aus den Angaben des Gegenübers ein neues appmanifest.
// Übernommen werden nur bekannte Felder, Konto- und Pfadangaben bleiben draußen.
func steamManifest(src *VDF, appid, installdir string) (string, error) {
	if !digits.MatchString(appid) {
		return "", fmt.Errorf("ungültige Steam-AppID %q", appid)
	}
	num := func(key, def string) string {
		if v := src.Str(key); digits.MatchString(v) {
			return v
		}
		return def
	}
	app := &VDF{Key: "AppState", IsMap: true}
	app.add("appid", appid)
	app.add("universe", "1")
	app.add("name", src.Str("name"))
	state := "4" // vollständig installiert
	if n, _ := strconv.Atoi(src.Str("StateFlags")); n&4 == 0 {
		state = "2" // war beim Absender nie fertig installiert
	} else if !steamComplete(src) {
		state = "6" // installiert, aber Steam soll ein Update nachladen
	}
	app.add("StateFlags", state)
	app.add("installdir", installdir)
	app.add("LastUpdated", strconv.FormatInt(time.Now().Unix(), 10))
	app.add("SizeOnDisk", num("SizeOnDisk", "0"))
	app.add("StagingSize", "0")
	app.add("buildid", num("buildid", "0"))
	app.add("LastOwner", "0")
	app.add("AutoUpdateBehavior", "0")
	app.add("AllowOtherDownloadsWhileRunning", "0")
	app.add("ScheduledAutoUpdate", "0")

	depots := &VDF{Key: "InstalledDepots", IsMap: true}
	for _, d := range src.Get("InstalledDepots").kids() {
		if !digits.MatchString(d.Key) {
			continue
		}
		nd := &VDF{Key: d.Key, IsMap: true}
		for _, f := range []string{"manifest", "size", "dlcappid"} {
			if v := d.Str(f); digits.MatchString(v) {
				nd.add(f, v)
			}
		}
		depots.Kids = append(depots.Kids, nd)
	}
	app.Kids = append(app.Kids, depots)

	shared := &VDF{Key: "SharedDepots", IsMap: true}
	for _, d := range src.Get("SharedDepots").kids() {
		if digits.MatchString(d.Key) && digits.MatchString(d.Value) {
			shared.add(d.Key, d.Value)
		}
	}
	if len(shared.Kids) > 0 {
		app.Kids = append(app.Kids, shared)
	}
	for _, sec := range []string{"UserConfig", "MountedConfig"} {
		c := &VDF{Key: sec, IsMap: true}
		if l := src.Get(sec).Str("language"); l != "" {
			c.add("language", l)
		}
		app.Kids = append(app.Kids, c)
	}
	return (&VDF{IsMap: true, Kids: []*VDF{app}}).String(), nil
}

// steamLibraryOf liefert die Bibliothek, wenn target deren steamapps/common ist.
func (e *Env) steamLibraryOf(target string) string {
	for _, l := range e.steamLibraries() {
		if samePath(filepath.Join(l, "steamapps", "common"), target) {
			return l
		}
	}
	return ""
}
