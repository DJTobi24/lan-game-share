package main

import (
	"os"
	"path/filepath"
	"strings"
)

// register meldet das kopierte Spiel beim Launcher an, soweit das geht, und liefert die nächsten Schritte.
func (a *App) register(fr *FilesResp, target, dest string) []string {
	switch fr.Game.Launcher {
	case LSteam:
		lib := a.env.steamLibraryOf(target)
		if lib == "" {
			return []string{"Das Spiel liegt außerhalb einer Steam-Bibliothek, Steam erkennt es dort nicht automatisch."}
		}
		s, err := steamManifest(fr.Steam, fr.Game.Key, fr.DirName)
		if err == nil {
			err = writeNew(filepath.Join(lib, "steamapps", "appmanifest_"+fr.Game.Key+".acf"), []byte(s))
		}
		if err != nil {
			return []string{"Der Eintrag bei Steam hat nicht geklappt: " + err.Error(),
				"Klicke in Steam auf Installieren und wähle die Bibliothek " + lib + ". Steam findet die Dateien und prüft sie."}
		}
		return []string{"Steam komplett beenden (Steam > Beenden) und neu starten.",
			"Rechtsklick auf das Spiel > Eigenschaften > Installierte Dateien > Dateien auf Fehler überprüfen."}
	case LEpic:
		if err := a.env.registerEpic(fr.Epic, fr.Game.Key, dest); err != nil {
			return []string{"Der Eintrag bei Epic hat nicht geklappt: " + err.Error(),
				"Benenne den Ordner " + dest + " kurz um und starte die Installation in Epic an denselben Ort.",
				"Brich sie nach etwa einem Prozent ab, beende Epic und ersetze den neuen Ordner durch den kopierten.",
				"Setze die Installation fort. Epic prüft dann die vorhandenen Dateien."}
		}
		return []string{"Epic Games Launcher komplett beenden (auch im Infobereich) und neu starten.",
			"In der Bibliothek beim Spiel auf die drei Punkte > Verwalten > Überprüfen."}
	case LGOG:
		return []string{"In GOG Galaxy beim Spiel: Installation verwalten > Ordner verknüpfen/importieren und diesen Ordner wählen: " + dest,
			"Danach dort auf Überprüfen/Reparieren."}
	case LUbi:
		return []string{"In Ubisoft Connect das Spiel öffnen und \"Installiertes Spiel suchen\" wählen: " + dest,
			"Danach in den Spieleigenschaften die Dateien überprüfen."}
	case LEA:
		return []string{"In der EA App beim Spiel auf Herunterladen klicken und als Ort " + target + " wählen.",
			"Die App findet die vorhandenen Dateien und lädt nur nach, was fehlt."}
	case LBnet:
		return []string{"In Battle.net beim Spiel unter dem Installieren-Knopf auf \"Spiel lokalisieren\" klicken: " + dest,
			"Danach über das Zahnrad Scannen und reparieren."}
	case LRockstar:
		return []string{"Im Rockstar Games Launcher unter Einstellungen nach installierten Spielen suchen lassen.",
			"Taucht das Spiel nicht auf: Installation starten und als Ort " + dest + " wählen. Danach in den Spieleinstellungen die Integrität prüfen."}
	case LAmazon:
		return []string{"In Amazon Games die Installation starten und als Ort " + target + " wählen.",
			"Danach beim Spiel die Dateien überprüfen oder reparieren lassen."}
	case LItch:
		return []string{"In der itch-App unter Einstellungen > Installationsorte nach vorhandenen Spielen suchen lassen.",
			"Das Spiel liegt hier: " + dest}
	case LRiot:
		return []string{"Installation im Riot Client starten und als Ort " + target + " wählen. Vorhandene Dateien werden geprüft."}
	}
	return []string{"Der Ordner liegt hier: " + dest,
		"Falls das Spiel nicht startet, fehlen oft nur Laufzeitpakete wie DirectX oder Visual C++."}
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
			add(filepath.Join(l, "steamapps", "common"), "Steam-Bibliothek "+l)
		}
	}
	if launcher == LItch {
		for _, l := range a.env.itchLocations() {
			add(l, "itch-Ordner "+l)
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
