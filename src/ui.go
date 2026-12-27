package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

//go:embed web
var webFS embed.FS

// uiServer ist nur auf 127.0.0.1 erreichbar und verlangt den Schlüssel aus der Start-URL.
type uiServer struct {
	a     *App
	token string
	host  string
	warn  string
	quit  func()

	restart func(exe string)
}

type uiGame struct {
	*Game
	Shared bool `json:"shared"`
}

type uiPeer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	PIN    bool   `json:"pin"`
	Online bool   `json:"online"`
}

func (u *uiServer) state() any {
	a := u.a
	ips := []string{}
	for _, n := range localNets() {
		ips = append(ips, n.IP.String())
	}
	if len(ips) == 0 {
		// Ersatzweg: Das System nach der Absenderadresse fragen. Dabei wird nichts gesendet.
		if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
			ips = append(ips, c.LocalAddr().(*net.UDPAddr).IP.String())
			c.Close()
		}
	}
	ups := a.srv.uploads()
	upd := a.upd.info()
	a.mu.Lock()
	defer a.mu.Unlock()
	upd.Auto = !a.cfg.NoUpdateCheck
	a.lastPoll = time.Now()
	games := []uiGame{}
	have := map[string]bool{}
	for _, g := range a.games {
		games = append(games, uiGame{g, a.cfg.Shared[g.ID]})
		have[g.ID] = true
	}
	needed := map[string]bool{}
	for _, j := range a.jobs {
		needed[j.PeerID] = true
	}
	peers := []uiPeer{}
	for id, p := range a.peers {
		on := time.Since(p.Seen) < peerTTL || p.Manual
		if !on && !needed[id] && time.Since(p.Seen) > 10*time.Minute {
			delete(a.peers, id)
			continue
		}
		peers = append(peers, uiPeer{p.ID, p.Name, p.Addr, p.PIN, on})
	}
	sort.Slice(peers, func(i, j int) bool {
		return strings.ToLower(peers[i].Name)+peers[i].ID < strings.ToLower(peers[j].Name)+peers[j].ID
	})
	jobs := []json.RawMessage{}
	for _, j := range a.jobs {
		b, _ := json.Marshal(j)
		jobs = append(jobs, b)
	}
	return map[string]any{"version": version, "name": a.cfg.Name, "pin": a.cfg.PIN, "ips": ips, "port": a.port,
		"scanning": a.scanning, "games": games, "peers": peers, "jobs": jobs, "uploads": ups, "warn": u.warn, "update": upd, "push": !a.cfg.NoPush, "autostart": autostart()}
}

var pinRe = regexp.MustCompile(`^[0-9]{4,12}$`)

type uiReq struct {
	ID, Name, PIN, Path, Addr, Peer, Game, Target, Action, Launcher string
	On, All                                                         bool
}

func (u *uiServer) handler() http.Handler {
	a := u.a
	mux := http.NewServeMux()
	api := func(path string, fn func(ctx context.Context, in uiReq) (any, error)) {
		mux.HandleFunc("POST /api/"+path, func(w http.ResponseWriter, r *http.Request) {
			var in uiReq
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
				httpErr(w, 400, "ungültige Anfrage")
				return
			}
			out, err := fn(r.Context(), in)
			var pe *peerError
			switch {
			case errors.As(err, &pe) && pe.Code == 401:
				writeJSON(w, 200, map[string]any{"need_pin": true})
			case err != nil:
				httpErr(w, 400, err.Error())
			case out == nil:
				writeJSON(w, 200, map[string]any{"ok": true})
			default:
				writeJSON(w, 200, out)
			}
		})
	}
	api("state", func(context.Context, uiReq) (any, error) { return u.state(), nil })
	api("scan", func(context.Context, uiReq) (any, error) { go a.scan(); return nil, nil })
	api("settings", func(_ context.Context, in uiReq) (any, error) {
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || len(in.Name) > 60 {
			return nil, errors.New("Name: 1 bis 60 Zeichen")
		}
		if in.PIN != "" && !pinRe.MatchString(in.PIN) {
			return nil, errors.New("PIN: 4 bis 12 Ziffern")
		}
		a.mu.Lock()
		changed := a.cfg.PIN != in.PIN
		a.cfg.Name, a.cfg.PIN = in.Name, in.PIN
		err := a.saveLocked()
		a.mu.Unlock()
		if changed {
			a.srv.resetTokens()
		}
		return nil, err
	})
	api("share", func(_ context.Context, in uiReq) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, g := range a.games {
			if in.All || g.ID == in.ID {
				if in.On {
					a.cfg.Shared[g.ID] = true
				} else {
					delete(a.cfg.Shared, g.ID)
				}
			}
		}
		return nil, a.saveLocked()
	})
	api("pick", func(context.Context, uiReq) (any, error) {
		p, err := pickFolder()
		return map[string]string{"path": p}, err
	})
	api("folder/add", func(_ context.Context, in uiReq) (any, error) {
		p := filepath.Clean(strings.Trim(strings.TrimSpace(in.Path), `"`))
		if !filepath.IsAbs(p) || !isDir(p) {
			return nil, errors.New("Ordner nicht gefunden")
		}
		if filepath.Dir(p) == p {
			return nil, errors.New("Laufwerke können nicht freigegeben werden")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if slices.ContainsFunc(a.cfg.Folders, func(f string) bool { return samePath(f, p) }) {
			return nil, errors.New("Ordner ist bereits vorhanden")
		}
		a.cfg.Folders = append(a.cfg.Folders, p)
		go a.scan()
		return nil, a.saveLocked()
	})
	api("folder/remove", func(_ context.Context, in uiReq) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cfg.Folders = slices.DeleteFunc(a.cfg.Folders, func(f string) bool { return gameID(LFolder, f) == in.ID })
		delete(a.cfg.Shared, in.ID)
		a.games = slices.DeleteFunc(slices.Clone(a.games), func(g *Game) bool { return g.ID == in.ID })
		return nil, a.saveLocked()
	})
	api("peer/add", func(ctx context.Context, in uiReq) (any, error) { return nil, a.connectManual(ctx, in.Addr) })
	api("peer/pin", func(ctx context.Context, in uiReq) (any, error) { return nil, a.peerAuth(ctx, in.ID, in.PIN) })
	api("peer/games", func(ctx context.Context, in uiReq) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		gs := []RemoteGame{}
		if err := a.peerJSON(ctx, in.ID, "GET", "/v1/games", nil, 16<<20, &gs); err != nil {
			return nil, err
		}
		return map[string]any{"games": a.present(gs)}, nil
	})
	api("network/games", func(ctx context.Context, _ uiReq) (any, error) { return a.networkGames(ctx), nil })
	api("targets", func(_ context.Context, in uiReq) (any, error) {
		return map[string]any{"targets": a.targets(in.Launcher)}, nil
	})
	api("download", func(ctx context.Context, in uiReq) (any, error) {
		gs := []RemoteGame{}
		if err := a.peerJSON(ctx, in.Peer, "GET", "/v1/games", nil, 16<<20, &gs); err != nil {
			return nil, err
		}
		for _, g := range gs {
			if g.ID == in.Game {
				return nil, a.enqueue(in.Peer, g, strings.Trim(strings.TrimSpace(in.Target), `"`))
			}
		}
		return nil, errors.New("Spiel ist nicht mehr freigegeben")
	})
	api("game/update", func(ctx context.Context, in uiReq) (any, error) {
		gs := []RemoteGame{}
		if err := a.peerJSON(ctx, in.Peer, "GET", "/v1/games", nil, 16<<20, &gs); err != nil {
			return nil, err
		}
		for _, g := range gs {
			if g.ID == in.Game {
				return nil, a.enqueueUpdate(in.Peer, g)
			}
		}
		return nil, errors.New("Spiel ist nicht mehr freigegeben")
	})
	api("autostart", func(_ context.Context, in uiReq) (any, error) { return nil, setAutostart(in.On) })
	api("job", func(_ context.Context, in uiReq) (any, error) { return nil, a.jobAction(in.ID, in.Action) })
	api("firewall", func(context.Context, uiReq) (any, error) { return nil, setupFirewall() })
	api("closed", func(context.Context, uiReq) (any, error) { go a.uiClosed(); return nil, nil })
	api("push", func(_ context.Context, in uiReq) (any, error) {
		a.mu.Lock()
		a.cfg.NoPush = !in.On
		err := a.saveLocked()
		a.mu.Unlock()
		if in.On && err == nil {
			a.push("LAN Game Share", "Benachrichtigungen aktiviert")
		}
		return nil, err
	})
	api("update/check", func(ctx context.Context, _ uiReq) (any, error) { return nil, a.upd.check(ctx) })
	api("update/install", func(context.Context, uiReq) (any, error) { return nil, a.installUpdate(u.restart) })
	api("update/auto", func(_ context.Context, in uiReq) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cfg.NoUpdateCheck = !in.On
		return nil, a.saveLocked()
	})
	api("repo", func(context.Context, uiReq) (any, error) { openBrowser("https://github.com/" + repo); return nil, nil })
	api("page", func(context.Context, uiReq) (any, error) { openBrowser(pageURL); return nil, nil })
	api("quit", func(context.Context, uiReq) (any, error) {
		time.AfterFunc(300*time.Millisecond, u.quit)
		return nil, nil
	})
	mux.HandleFunc("GET /icon.png", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("web/icon.png")
		w.Header().Set("Content-Type", "image/png")
		w.Write(b)
	})
	mux.HandleFunc("GET /fonts/{name}", func(w http.ResponseWriter, r *http.Request) {
		b, err := webFS.ReadFile("web/fonts/" + r.PathValue("name"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "font/woff2")
		w.Write(b)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; font-src 'self'; img-src 'self'; frame-ancestors 'none'")
		if r.Host != u.host { // schützt vor DNS-Rebinding
			http.Error(w, "forbidden", 403)
			return
		}
		eq := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(u.token)) == 1 }
		if r.Method == "GET" && r.URL.Path == "/" && eq(r.URL.Query().Get("t")) {
			http.SetCookie(w, &http.Cookie{Name: "lgs", Value: u.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie("lgs")
		if err != nil || !eq(c.Value) {
			http.Error(w, "Bitte das Programm neu starten, um diese Seite zu öffnen.", 403)
			return
		}
		if r.Method == "POST" && r.Header.Get("X-LGS") != "1" {
			http.Error(w, "forbidden", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
