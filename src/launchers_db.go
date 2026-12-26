package main

import (
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	_ "modernc.org/sqlite"
)

// querySQLite liest aus einer Kopie der Datenbank, damit ein laufender Launcher nicht gestört wird.
func querySQLite(path, query string, row func(*sql.Rows) error) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "lgs")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, ext := range []string{"", "-wal"} { // im -wal stehen die neuesten Änderungen
		b, err := os.ReadFile(path + ext)
		if err != nil {
			if ext == "" {
				return err
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(tmp, "db"+ext), b, 0o600); err != nil {
			return err
		}
	}
	u := url.URL{Scheme: "file", Opaque: filepath.ToSlash(filepath.Join(tmp, "db"))}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	rs, err := db.Query(query)
	if err != nil {
		return err
	}
	defer rs.Close()
	for rs.Next() {
		if err := row(rs); err != nil {
			return err
		}
	}
	return rs.Err()
}

func (e *Env) scanAmazon() (out []*Game) {
	if e.AmazonDB == "" {
		return nil
	}
	querySQLite(e.AmazonDB, `SELECT Id, ProductTitle, InstallDirectory FROM DbSet WHERE Installed = 1`, func(r *sql.Rows) error {
		var id, title, dir sql.NullString
		if err := r.Scan(&id, &title, &dir); err != nil {
			return err
		}
		if id.String != "" && filepath.IsAbs(filepath.FromSlash(dir.String)) {
			out = append(out, newGame(LAmazon, id.String, title.String, filepath.FromSlash(dir.String)))
		}
		return nil
	})
	return out
}

// itchLocations liefert die Installationsorte der itch-App, der Standardordner kommt zuerst.
func (e *Env) itchLocations() (out []string) {
	if e.ItchDir == "" {
		return nil
	}
	add := func(p string) {
		if p == "" || !isDir(p) {
			return
		}
		for _, o := range out {
			if samePath(o, p) {
				return
			}
		}
		out = append(out, filepath.Clean(p))
	}
	add(filepath.Join(e.ItchDir, "apps"))
	querySQLite(filepath.Join(e.ItchDir, "db", "butler.db"), `SELECT path FROM install_locations`, func(r *sql.Rows) error {
		var p sql.NullString
		if err := r.Scan(&p); err != nil {
			return err
		}
		add(filepath.FromSlash(p.String))
		return nil
	})
	return out
}

func (e *Env) scanItch() (out []*Game) {
	for _, loc := range e.itchLocations() {
		es, _ := os.ReadDir(loc)
		for _, d := range es {
			dir := filepath.Join(loc, d.Name())
			f, err := os.Open(filepath.Join(dir, ".itch", "receipt.json.gz"))
			if err != nil {
				continue
			}
			var rc struct {
				Game struct {
					ID    int64  `json:"id"`
					Title string `json:"title"`
				} `json:"game"`
			}
			z, err := gzip.NewReader(f)
			if err == nil {
				err = json.NewDecoder(io.LimitReader(z, 64<<20)).Decode(&rc)
			}
			f.Close()
			if err == nil && rc.Game.ID != 0 {
				out = append(out, newGame(LItch, strconv.FormatInt(rc.Game.ID, 10), rc.Game.Title, dir))
			}
		}
	}
	return out
}
