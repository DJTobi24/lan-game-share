package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Dieser Teil ist im LAN erreichbar. Er liest nur, und nur aus freigegebenen Spielen.

const blockSize = 32 << 20

type listing struct {
	id, game string
	dir      string
	files    []FileEntry
	used     time.Time
}

type upload struct {
	ID       string  `json:"id"`
	Who      string  `json:"who"`
	Game     string  `json:"game"`
	Launcher string  `json:"launcher"`
	Done     int64   `json:"done"`
	Total    int64   `json:"total"`
	Speed    float64 `json:"speed"`
	State    string  `json:"state"`

	last   time.Time
	base   int64 // Stand laut Empfänger, dazu kommt, was seitdem gesendet wurde
	since  int64
	window int64 // Bytes seit der letzten Messung
	mark   time.Time
}

const (
	upSending = "sending"
	upDone    = "done"
	upStopped = "stopped"
)

func (u *upload) add(n int64, now time.Time) {
	u.since += n
	u.window += n
	u.last = now
	u.Done = min(u.base+u.since, u.Total)
	if d := now.Sub(u.mark).Seconds(); d >= 1 {
		s := float64(u.window) / d
		if u.Speed == 0 {
			u.Speed = s
		}
		u.Speed, u.window, u.mark = u.Speed*0.6+s*0.4, 0, now
	}
}

type peerServer struct {
	mu       sync.Mutex
	listings map[string]*listing
	tokens   map[string]bool
	fails    map[string][]time.Time
	ups      map[string]*upload
	told     map[string]time.Time // wann zuletzt über diese Übertragung benachrichtigt wurde
}

func (s *peerServer) init() {
	s.listings, s.tokens = map[string]*listing{}, map[string]bool{}
	s.fails, s.ups, s.told = map[string][]time.Time{}, map[string]*upload{}, map[string]time.Time{}
}

func (s *peerServer) resetTokens() {
	s.mu.Lock()
	s.tokens = map[string]bool{}
	s.mu.Unlock()
}

func (s *peerServer) uploads() []upload {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []upload{}
	for k, u := range s.ups {
		keep := 15 * time.Second
		if u.State != upSending {
			keep = time.Minute // Ergebnis noch eine Weile zeigen
		}
		if time.Since(u.last) > keep {
			delete(s.ups, k)
			continue
		}
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Who+out[i].Game < out[j].Who+out[j].Game })
	return out
}

type InfoResp struct {
	App  string `json:"app"`
	ID   string `json:"id"`
	Name string `json:"name"`
	Port int    `json:"port"`
	PIN  bool   `json:"pin"`
}

type RemoteGame struct {
	ID       string `json:"id"`
	Launcher string `json:"launcher"`
	Key      string `json:"key"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Partial  bool   `json:"partial"`
	Dir      string `json:"dir"` // nur der Ordnername, nicht der Pfad
	Version  string `json:"version"`
}

type FilesResp struct {
	Game    RemoteGame      `json:"game"`
	Listing string          `json:"listing"`
	DirName string          `json:"dir_name"`
	Files   []FileEntry     `json:"files"`
	Steam   *VDF            `json:"steam,omitempty"`
	Epic    json.RawMessage `json:"epic,omitempty"`
}

const appTag = "lan-game-share"

func (a *App) info() InfoResp {
	a.mu.Lock()
	defer a.mu.Unlock()
	return InfoResp{appTag, a.cfg.ID, a.cfg.Name, a.port, a.cfg.PIN != ""}
}

var cgnat = net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

func isLAN(remote string) bool {
	h, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip))
}

func hostOf(remote string) string { h, _, _ := net.SplitHostPort(remote); return h }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func httpErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (a *App) peerHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, a.info()) })
	mux.HandleFunc("POST /v1/auth", a.handleAuth)
	mux.HandleFunc("GET /v1/games", a.authed(func(w http.ResponseWriter, r *http.Request) {
		out := []RemoteGame{}
		a.mu.Lock()
		for _, g := range a.games {
			if a.cfg.Shared[g.ID] {
				out = append(out, remote(g))
			}
		}
		a.mu.Unlock()
		writeJSON(w, 200, out)
	}))
	mux.HandleFunc("GET /v1/games/{id}/files", a.authed(a.handleFiles))
	mux.HandleFunc("GET /v1/block", a.authed(a.handleBlock))
	mux.HandleFunc("GET /v1/sum", a.authed(a.handleSum))
	mux.HandleFunc("POST /v1/end", a.authed(a.handleEnd))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Browser schicken Origin mit. Webseiten sollen hier nichts abfragen können.
		if !isLAN(r.RemoteAddr) || r.Header.Get("Origin") != "" {
			httpErr(w, 403, "Nur im lokalen Netzwerk verfügbar")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func remote(g *Game) RemoteGame {
	key := g.Key
	if g.Launcher == LFolder {
		key = "" // wäre der volle lokale Pfad
	}
	return RemoteGame{g.ID, g.Launcher, key, g.Name, g.Size, g.Partial, filepath.Base(g.Dir), g.Version}
}

func (a *App) handleAuth(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PIN string `json:"pin"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil {
		httpErr(w, 400, "ungültige Anfrage")
		return
	}
	a.mu.Lock()
	pin := a.cfg.PIN
	a.mu.Unlock()
	ip, now := hostOf(r.RemoteAddr), time.Now()

	s := &a.srv
	s.mu.Lock()
	defer s.mu.Unlock()
	recent := s.fails[ip][:0]
	for _, t := range s.fails[ip] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	s.fails[ip] = recent
	if len(recent) >= 5 {
		httpErr(w, 429, "Zu viele Fehlversuche. In einer Minute erneut versuchen.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(pin), []byte(in.PIN)) != 1 {
		s.fails[ip] = append(recent, now)
		httpErr(w, 403, "Falsche PIN")
		return
	}
	delete(s.fails, ip)
	t := randHex(16)
	s.tokens[t] = true
	writeJSON(w, 200, map[string]string{"token": t})
}

func (a *App) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		need := a.cfg.PIN != ""
		a.mu.Unlock()
		if need {
			a.srv.mu.Lock()
			ok := a.srv.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
			a.srv.mu.Unlock()
			if !ok {
				httpErr(w, 401, "PIN erforderlich")
				return
			}
		}
		next(w, r)
	}
}

func (a *App) handleFiles(w http.ResponseWriter, r *http.Request) {
	g := a.sharedGame(r.PathValue("id"))
	if g == nil {
		httpErr(w, 404, "Spiel ist nicht mehr freigegeben")
		return
	}
	files, err := listFiles(g.Dir)
	if err != nil {
		httpErr(w, 500, "Spielordner nicht lesbar: "+err.Error())
		return
	}
	l := &listing{id: randHex(12), game: g.ID, dir: g.Dir, files: files, used: time.Now()}
	s := &a.srv
	s.mu.Lock()
	for len(s.listings) >= 64 {
		var old *listing
		for _, x := range s.listings {
			if old == nil || x.used.Before(old.used) {
				old = x
			}
		}
		delete(s.listings, old.id)
	}
	s.listings[l.id] = l
	s.mu.Unlock()
	writeJSON(w, 200, FilesResp{remote(g), l.id, filepath.Base(g.Dir), files, g.Steam, g.Epic})
}

// openBlock prüft die Anfrage und öffnet die Datei. Im Fehlerfall ist f nil und die Antwort schon geschrieben.
func (a *App) openBlock(w http.ResponseWriter, r *http.Request) (f *os.File, off, n int64, g *Game, l *listing) {
	q := r.URL.Query()
	i, e1 := strconv.Atoi(q.Get("i"))
	at, e2 := strconv.ParseInt(q.Get("o"), 10, 64)
	s := &a.srv
	s.mu.Lock()
	l = s.listings[q.Get("l")]
	if l != nil {
		l.used = time.Now()
	}
	s.mu.Unlock()
	if l == nil {
		httpErr(w, 410, "Dateiliste abgelaufen")
		return
	}
	g = a.sharedGame(l.game)
	if g == nil {
		httpErr(w, 404, "Spiel ist nicht mehr freigegeben")
		return
	}
	if e1 != nil || e2 != nil || i < 0 || i >= len(l.files) || l.files[i].D || at < 0 || at >= l.files[i].S {
		httpErr(w, 400, "ungültiger Block")
		return
	}
	fe := l.files[i]
	root, err := os.OpenRoot(l.dir)
	if err != nil {
		httpErr(w, 500, "Spielordner nicht lesbar")
		return
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(fe.P))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			httpErr(w, 409, "Datei nicht gefunden: "+fe.P)
		} else {
			httpErr(w, 423, "Datei in Benutzung: "+fe.P)
		}
		return
	}
	defer func() {
		if f == nil {
			file.Close()
		}
	}()
	if fi, err := file.Stat(); err != nil || fi.Size() != fe.S || fi.ModTime().Unix() != fe.M {
		httpErr(w, 409, "Datei wurde geändert: "+fe.P)
		return
	}
	if _, err := file.ReadAt(make([]byte, 1), at); err != nil { // z. B. vom laufenden Spiel gesperrt
		httpErr(w, 423, "Datei in Benutzung: "+fe.P)
		return
	}
	return file, at, min(blockSize, fe.S-at), g, l
}

// handleSum liefert die Prüfsumme eines Blocks, damit der Empfänger unveränderte Dateien nicht laden muss.
func (a *App) handleSum(w http.ResponseWriter, r *http.Request) {
	f, off, n, _, _ := a.openBlock(w, r)
	if f == nil {
		return
	}
	defer f.Close()
	h := sha256.New()
	if m, err := io.Copy(h, io.NewSectionReader(f, off, n)); err != nil || m != n {
		httpErr(w, 423, "Datei in Benutzung")
		return
	}
	writeJSON(w, 200, map[string]string{"sha256": hex.EncodeToString(h.Sum(nil))})
}

func (a *App) handleBlock(w http.ResponseWriter, r *http.Request) {
	f, off, n, g, l := a.openBlock(w, r)
	if f == nil {
		return
	}
	defer f.Close()
	s := &a.srv
	have, _ := strconv.ParseInt(r.Header.Get("X-Done"), 10, 64)
	u := a.beginUpload(r, g, l, have)
	w.Header().Set("Trailer", "X-Sha256")
	w.Header().Set("Content-Type", "application/octet-stream")
	h := sha256.New()
	cw := &countWriter{w: w, h: h, tick: func(n int) {
		s.mu.Lock()
		u.add(int64(n), time.Now())
		s.mu.Unlock()
	}}
	buf := make([]byte, 1<<20)
	if m, err := io.CopyBuffer(cw, struct{ io.Reader }{io.NewSectionReader(f, off, n)}, buf); err != nil || m != n {
		panic(http.ErrAbortHandler) // Verbindung abbrechen, der Empfänger versucht es erneut
	}
	w.Header().Set("X-Sha256", hex.EncodeToString(h.Sum(nil)))
}

type countWriter struct {
	w    io.Writer
	h    hash.Hash
	tick func(int)
}

func (c *countWriter) Write(b []byte) (int, error) {
	c.h.Write(b)
	n, err := c.w.Write(b)
	c.tick(n)
	return n, err
}

// beginUpload merkt sich, wer gerade was holt, und benachrichtigt beim ersten Block.
func (a *App) beginUpload(r *http.Request, g *Game, l *listing, have int64) *upload {
	s, now := &a.srv, time.Now()
	key := hostOf(r.RemoteAddr) + "|" + l.game
	s.mu.Lock()
	u := s.ups[key]
	if u == nil || u.State != upSending {
		who := cleanText(r.Header.Get("X-Name"), 40)
		if who == "" {
			who = hostOf(r.RemoteAddr)
		}
		u = &upload{ID: gameID("up", key), Who: who, Game: g.Name, Launcher: g.Launcher, State: upSending, mark: now}
		for _, f := range l.files {
			u.Total += f.S
		}
		s.ups[key] = u
	}
	u.base, u.since, u.last = max(0, min(have, u.Total)), 0, now
	u.Done = u.base
	tell := now.Sub(s.told[key]) > 10*time.Minute // nicht bei jedem Fortsetzen
	if tell {
		s.told[key] = now
	}
	s.mu.Unlock()
	if tell {
		go a.push("Upload gestartet", u.Game+" an "+u.Who)
	}
	return u
}

// handleEnd: Der Empfänger meldet, dass er fertig ist oder angehalten hat.
func (a *App) handleEnd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Game string `json:"game"`
		OK   bool   `json:"ok"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil {
		httpErr(w, 400, "ungültige Anfrage")
		return
	}
	key := hostOf(r.RemoteAddr) + "|" + in.Game
	s := &a.srv
	s.mu.Lock()
	u := s.ups[key]
	done := u != nil && u.State == upSending && in.OK
	if u != nil && u.State == upSending {
		u.State, u.Speed, u.last = upStopped, 0, time.Now()
		if in.OK {
			u.State, u.Done = upDone, u.Total
			delete(s.told, key)
		}
	}
	s.mu.Unlock()
	if done {
		go a.push("Upload abgeschlossen", u.Game+" an "+u.Who)
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
