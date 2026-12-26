package main

import (
	"os"
	"path/filepath"
	"strings"
)

// register meldet das kopierte Spiel beim Launcher an, soweit das geht, und liefert die nächsten Schritte.
func (a *App) register(fr *FilesResp, target, dest string) []string {
	const check = "Dateien im Launcher überprüfen"
	switch fr.Game.Launcher {
	case LSteam:
		lib := a.env.steamLibraryOf(target)
		if lib == "" {
			return []string{"Außerhalb der Steam-Bibliothek gespeichert: " + dest}
		}
		s, err := steamManifest(fr.Steam, fr.Game.Key, fr.DirName)
		if err == nil {
			err = writeNew(filepath.Join(lib, "steamapps", "appmanifest_"+fr.Game.Key+".acf"), []byte(s))
		}
		if err != nil {
			return []string{"Steam-Eintrag fehlgeschlagen: " + err.Error(), "In Steam installieren, Bibliothek: " + lib}
		}
		return []string{"Steam neu starten", "Eigenschaften > Installierte Dateien > Dateien auf Fehler überprüfen"}
	case LEpic:
		if err := a.env.registerEpic(fr.Epic, fr.Game.Key, dest); err != nil {
			return []string{"Epic-Eintrag fehlgeschlagen: " + err.Error(),
				"Ordner umbenennen: " + dest,
				"Installation in Epic am selben Ort starten, bei 1 % abbrechen und Epic beenden",
				"Neuen Ordner durch den kopierten ersetzen und Installation fortsetzen"}
		}
		return []string{"Epic Games Launcher neu starten", "Bibliothek > Spiel > Verwalten > Überprüfen"}
	case LGOG:
		return []string{"GOG Galaxy: Installation verwalten > Ordner importieren: " + dest, "Überprüfen/Reparieren"}
	case LUbi:
		return []string{"Ubisoft Connect: Installiertes Spiel suchen: " + dest, check}
	case LEA:
		return []string{"EA App: Herunterladen, Speicherort: " + target}
	case LBnet:
		return []string{"Battle.net: Spiel lokalisieren: " + dest, "Scannen und reparieren"}
	case LRockstar:
		return []string{"Rockstar Launcher: Einstellungen > Nach installierten Spielen suchen", "Sonst installieren, Speicherort: " + dest}
	case LAmazon:
		return []string{"Amazon Games: Installieren, Speicherort: " + target, check}
	case LItch:
		return []string{"itch: Einstellungen > Installationsorte durchsuchen: " + dest}
	case LRiot:
		return []string{"Riot Client: Installieren, Speicherort: " + target}
	}
	return []string{"Gespeichert in: " + dest}
}

type Target struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Free  int64  `json:"free"`
}

// targets schlägt Zielordner vor, der beste zuerst.
func (a *App) targets(launcher string) []Target {
	out := []Target{}
	add := func(p, label string) {
		for _, t := range out {
			if samePath(t.Path, p) {
				return
			}
		}
		// Freien Platz am nächsten vorhandenen Überordner messen.
		q := p
		for !isDir(q) && filepath.Dir(q) != q {
			q = filepath.Dir(q)
		}
		free, _ := freeSpace(q)
		out = append(out, Target{p, label, free})
	}
	if launcher == LSteam {
		for _, l := range a.env.steamLibraries() {
			add(filepath.Join(l, "steamapps", "common"), l)
		}
	}
	if launcher == LItch {
		for _, l := range a.env.itchLocations() {
			add(l, l)
		}
	}
	a.mu.Lock()
	games := append([]*Game(nil), a.games...)
	a.mu.Unlock()
	if launcher != LSteam {
		for _, g := range games {
			if d := filepath.Dir(g.Dir); g.Launcher == launcher && filepath.Dir(d) != d {
				add(d, d)
			}
		}
		pf := os.Getenv("ProgramFiles")
		if d := map[string]string{LEpic: "Epic Games", LEA: "EA Games"}[launcher]; d != "" && isDir(filepath.Join(pf, d)) && pf != "" {
			add(filepath.Join(pf, d), filepath.Join(pf, d))
		}
	}
	for _, d := range drives() {
		p := filepath.Join(d, "LAN-Spiele")
		add(p, strings.TrimSuffix(p, `\`))
	}
	return out
}
