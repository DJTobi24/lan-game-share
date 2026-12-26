package main

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// PeerGame ist ein Spiel eines anderen PCs, ergänzt um das, was auf diesem PC schon da ist.
type PeerGame struct {
	RemoteGame
	Have  string `json:"have"`  // "", "installed", "copied" oder "partial"
	Where string `json:"where"` // Ordner auf diesem PC
	Into  string `json:"into"`  // dessen Überordner, Ziel beim Fortsetzen
	Mine  string `json:"mine"`  // hier installierte Version
	Order int    `json:"order"` // -1: hier älter als beim anderen PC, 1: hier neuer
	Other string `json:"other"` // Launcher, bei dem ein Spiel mit gleichem Namen installiert ist
}

// plainName macht Namen vergleichbar: ohne Groß-/Kleinschreibung, Leer- und Sonderzeichen wie ™.
func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

func hasFiles(dir string) bool {
	es, err := os.ReadDir(dir)
	return err == nil && len(es) > 0
}

// present prüft für jedes Spiel, ob es hier installiert, schon kopiert oder angefangen ist.
func (a *App) present(gs []RemoteGame) []PeerGame {
	a.mu.Lock()
	own := map[string]*Game{}
	names := map[string]*Game{}
	for _, g := range a.games {
		own[g.ID] = g
		names[plainName(g.Name)] = g
	}
	copies := map[string]string{}
	for k, v := range a.cfg.Copies {
		copies[k] = v
	}
	a.mu.Unlock()

	targets := map[string][]Target{}
	out := []PeerGame{}
	for _, g := range gs {
		g.Version = cleanText(g.Version, 64)
		p := PeerGame{RemoteGame: g}
		same := names[plainName(g.Name)]
		// Die ID eigener Ordner entsteht aus dem Pfad und sagt über PCs hinweg nichts aus, dort zählt der Name.
		if o := own[g.ID]; o != nil && g.Launcher != LFolder {
			p.Have, p.Where, p.Mine = "installed", o.Dir, o.Version
			if c, ok := cmpVersion(o.Version, g.Version); ok && c != 0 && !g.Partial {
				p.Order = max(-1, min(1, c))
			}
		} else if g.Launcher == LFolder && same != nil && same.Launcher == LFolder {
			p.Have, p.Where = "copied", same.Dir
		} else {
			dirs := []string{}
			if d := copies[g.ID]; d != "" {
				dirs = append(dirs, d)
			}
			if checkName(g.Dir) == nil {
				if targets[g.Launcher] == nil {
					targets[g.Launcher] = a.targets(g.Launcher)
				}
				for _, t := range targets[g.Launcher] {
					dirs = append(dirs, filepath.Join(t.Path, g.Dir))
				}
			}
			for _, d := range dirs {
				if m, ok := readMarker(d); ok {
					if m.Game == g.ID {
						p.Have, p.Where = "partial", d
						break
					}
				} else if hasFiles(d) {
					p.Have, p.Where = "copied", d
					break
				}
			}
			if same != nil && same.Launcher != g.Launcher {
				p.Other = same.Launcher
			}
		}
		if p.Where != "" {
			p.Into = filepath.Dir(p.Where)
		}
		out = append(out, p)
	}
	return out
}
