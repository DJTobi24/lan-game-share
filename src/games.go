package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	LSteam    = "steam"
	LEpic     = "epic"
	LGOG      = "gog"
	LEA       = "ea"
	LUbi      = "ubisoft"
	LBnet     = "battlenet"
	LRiot     = "riot"
	LRockstar = "rockstar"
	LAmazon   = "amazon"
	LItch     = "itch"
	LFolder   = "folder"
)

// Game ist ein auf diesem PC installiertes Spiel.
type Game struct {
	ID       string `json:"id"`
	Launcher string `json:"launcher"`
	Key      string `json:"key"` // ID beim Launcher, z. B. Steam-AppID
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Size     int64  `json:"size"`
	Version  string `json:"version"`
	Partial  bool   `json:"partial"` // Launcher meldet Update oder unvollständige Installation

	Steam *VDF            `json:"-"` // AppState aus dem appmanifest
	Epic  json.RawMessage `json:"-"` // Inhalt der .item-Datei
}

func gameID(launcher, key string) string {
	h := sha256.Sum256([]byte(launcher + "\x00" + strings.ToLower(key)))
	return launcher + "-" + hex.EncodeToString(h[:8])
}

func newGame(launcher, key, name, dir string) *Game {
	return &Game{ID: gameID(launcher, key), Launcher: launcher, Key: key, Name: name, Dir: filepath.Clean(dir)}
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// scanGames durchsucht alle bekannten Launcher und die eigenen Ordner.
func (e *Env) scanGames(folders []string) []*Game {
	var all []*Game
	all = append(all, e.scanSteam()...)
	all = append(all, e.scanEpic()...)
	all = append(all, e.scanPlatform()...)
	all = append(all, e.scanAmazon()...)
	all = append(all, e.scanItch()...)
	for _, f := range folders {
		all = append(all, newGame(LFolder, f, filepath.Base(f), f))
	}

	// Manche Spiele tauchen bei zwei Launchern auf (z. B. EA-Spiele aus Steam). Der erste gewinnt.
	var out []*Game
	seen := map[string]bool{}
	for _, g := range all {
		k := g.Dir
		if runtime.GOOS == "windows" {
			k = strings.ToLower(k)
		}
		// Laufwerkswurzeln werden nie geteilt.
		if g.Name == "" || seen[k] || seen[g.ID] || !isDir(g.Dir) || filepath.Dir(g.Dir) == g.Dir {
			continue
		}
		seen[k], seen[g.ID] = true, true
		if g.Size <= 0 {
			g.Size = dirSize(g.Dir)
		}
		g.Version = cleanText(gameVersion(g), 64)
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func dirSize(dir string) (n int64) {
	filepath.WalkDir(realDir(dir), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return
}
