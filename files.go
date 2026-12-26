package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	partSuffix = ".lgs-part"
	markerName = ".lan-game-share.json" // liegt im Zielordner, solange die Kopie unfertig ist
)

// FileEntry ist eine Datei (oder ein leerer Ordner) eines Spiels, Pfad relativ mit "/".
type FileEntry struct {
	P string `json:"p"`
	S int64  `json:"s"`
	M int64  `json:"m"` // Änderungszeit in Sekunden
	D bool   `json:"d,omitempty"`
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func firstDir(ps ...string) string {
	for _, p := range ps {
		if p != "" && p != "." && isDir(p) {
			return filepath.Clean(p)
		}
	}
	return ""
}

func homeJoin(p string) string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, p)
}

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true, "conin$": true, "conout$": true}

func init() {
	for _, d := range "0123456789¹²³" {
		reserved["com"+string(d)], reserved["lpt"+string(d)] = true, true
	}
}

// checkName prüft einen einzelnen Datei- oder Ordnernamen. Namen kommen von fremden PCs
// und dürfen deshalb nie aus dem Zielordner herausführen.
func checkName(n string) error {
	bad := n == "" || n == "." || n == ".." || len(n) > 255 || strings.ContainsAny(n, `/\:*?"<>|`) ||
		strings.HasSuffix(n, ".") || strings.HasSuffix(n, " ")
	for _, r := range n {
		bad = bad || r < 32
	}
	stem, _, _ := strings.Cut(strings.ToLower(n), ".")
	if bad || reserved[strings.TrimSpace(stem)] {
		return fmt.Errorf("unzulässiger Name %q", n)
	}
	return nil
}

func checkRel(p string) error {
	if len(p) > 2000 {
		return errors.New("Pfad zu lang")
	}
	parts := strings.Split(p, "/")
	for _, c := range parts {
		if err := checkName(c); err != nil {
			return fmt.Errorf("unzulässiger Pfad %q", p)
		}
	}
	last := strings.ToLower(parts[len(parts)-1])
	if strings.HasSuffix(last, partSuffix) || strings.EqualFold(p, markerName) {
		return fmt.Errorf("unzulässiger Pfad %q", p)
	}
	return nil
}

// listFiles liest den Spielordner ein. Verknüpfungen werden ausgelassen, damit nichts außerhalb geteilt wird.
func listFiles(dir string) ([]FileEntry, error) {
	dir = realDir(dir)
	var out []FileEntry
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if checkRel(rel) != nil {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if es, err := os.ReadDir(p); err == nil && len(es) == 0 {
				out = append(out, FileEntry{P: rel, D: true})
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, FileEntry{P: rel, S: fi.Size(), M: fi.ModTime().Unix()})
		return nil
	})
	return out, err
}

// writeNew legt eine Datei an und überschreibt nie eine vorhandene.
func writeNew(p string, b []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(p)
	}
	return err
}

// realDir löst den Spielordner selbst auf, falls er per Junction auf eine andere Platte zeigt.
func realDir(dir string) string {
	if p, err := filepath.EvalSymlinks(dir); err == nil {
		return p
	}
	return dir
}
