package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Die einzige Internetverbindung des Programms: Es fragt GitHub nach der neuesten Version.
// Mitgeschickt wird dabei nichts über dich, deine Spiele oder dein Netzwerk. Installiert wird nur auf Klick.

const (
	repo    = "DJTobi24/lan-game-share"
	exeName = "LAN-Game-Share.exe"
	pageURL = "https://github.com/" + repo + "/releases/latest"
	linkURL = pageURL + "/download/" + exeName
)

// Als Variablen, damit der Test einen eigenen Server einsetzen kann (nur beim Bauen möglich).
var (
	version = "0.1.1"
	ghAPI   = "https://api.github.com"
	ghWeb   = "https://github.com"
)

type updater struct {
	mu     sync.Mutex
	latest string // z. B. "0.2.0"
	state  string // "", "checking", "loading", "restart"
	err    string
	done   int64
	total  int64
}

type updateInfo struct {
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	State     string `json:"state"`
	Error     string `json:"error"`
	Done      int64  `json:"done"`
	Total     int64  `json:"total"`
	Auto      bool   `json:"auto"`
	Install   bool   `json:"install"` // Selbst-Update auf diesem System möglich
	Link      string `json:"link"`
}

func (u *updater) info() updateInfo {
	u.mu.Lock()
	defer u.mu.Unlock()
	return updateInfo{Latest: u.latest, Available: newer(u.latest, version), State: u.state, Error: u.err,
		Done: u.done, Total: u.total, Install: runtime.GOOS == "windows", Link: linkURL}
}

var verRe = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

func newer(a, b string) bool {
	x, y := verRe.FindStringSubmatch(a), verRe.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

var webHTTP = &http.Client{Timeout: 10 * time.Minute}

func webGet(ctx context.Context, url string, limit int64, progress func(done, total int64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "lan-game-share")
	res, err := webHTTP.Do(req)
	if err != nil {
		return nil, errors.New("GitHub ist nicht erreichbar. Gibt es hier Internet?")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub antwortet mit Fehler %d, bitte später noch einmal versuchen", res.StatusCode)
	}
	var b bytes.Buffer
	buf := make([]byte, 64<<10)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if int64(b.Len()) > limit {
			return nil, errors.New("Antwort von GitHub ist zu groß")
		}
		if progress != nil {
			progress(int64(b.Len()), res.ContentLength)
		}
		if err == io.EOF {
			return b.Bytes(), nil
		}
		if err != nil {
			return nil, errors.New("Download abgebrochen, bitte noch einmal versuchen")
		}
	}
}

// begin sorgt dafür, dass nie zwei Vorgänge gleichzeitig laufen.
func (u *updater) begin(state string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.state != "" {
		return false
	}
	u.state, u.err, u.done, u.total = state, "", 0, 0
	return true
}

func (u *updater) end(state string, err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.state = state
	if err != nil {
		u.err = err.Error()
	}
}

func (u *updater) check(ctx context.Context) error {
	if !u.begin("checking") {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := webGet(ctx, ghAPI+"/repos/"+repo+"/releases/latest", 4<<20, nil)
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if err == nil && json.Unmarshal(b, &rel) != nil {
		err = errors.New("Antwort von GitHub ist unlesbar")
	}
	if v := strings.TrimPrefix(rel.Tag, "v"); err == nil && verRe.MatchString(v) {
		u.mu.Lock()
		u.latest = v
		u.mu.Unlock()
	}
	u.end("", nil)
	return err
}

// fetch lädt die neue exe und prüft sie gegen die veröffentlichte Prüfsumme.
func (u *updater) fetch(ctx context.Context) ([]byte, error) {
	base := ghWeb + "/" + repo + "/releases/download/v" + u.info().Latest + "/"
	sums, err := webGet(ctx, base+"SHA256SUMS.txt", 64<<10, nil)
	if err != nil {
		return nil, err
	}
	want := ""
	for _, l := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(l); len(f) == 2 && strings.TrimPrefix(f[1], "*") == exeName {
			want = strings.ToLower(f[0])
		}
	}
	exe, err := webGet(ctx, base+exeName, 200<<20, func(d, t int64) {
		u.mu.Lock()
		u.done, u.total = d, t
		u.mu.Unlock()
	})
	if err != nil {
		return nil, err
	}
	if h := sha256.Sum256(exe); hex.EncodeToString(h[:]) != want {
		return nil, errors.New("Die Prüfsumme des Updates stimmt nicht. Es wurde nichts verändert.")
	}
	return exe, nil
}

// swap ersetzt die laufende exe. Windows erlaubt das Umbenennen, aber nicht das Überschreiben.
func swap(ctx context.Context, path string, exe []byte) error {
	neu, alt := path+".neu", path+".alt"
	os.Remove(neu)
	if err := os.WriteFile(neu, exe, 0o755); err != nil {
		return errors.New("Keine Schreibrechte im Programmordner. Lade die neue Version bitte über die Download-Seite.")
	}
	if err := patiently(ctx, func() error {
		if err := os.Remove(alt); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.Rename(path, alt)
	}); err != nil {
		os.Remove(neu)
		return errors.New("Das Programm ließ sich nicht ersetzen. Lade die neue Version bitte über die Download-Seite.")
	}
	if err := patiently(ctx, func() error { return os.Rename(neu, path) }); err != nil {
		os.Rename(alt, path) // alten Stand wiederherstellen
		os.Remove(neu)
		return errors.New("Das Programm ließ sich nicht ersetzen, die alte Version bleibt aktiv.")
	}
	return nil
}

// install läuft im Hintergrund, den Stand zeigt info. restart wird nach Erfolg aufgerufen.
func (a *App) installUpdate(restart func(exe string)) error {
	inf := a.upd.info()
	if !inf.Install {
		return errors.New("Das geht nur unter Windows")
	}
	if !inf.Available {
		return errors.New("Es gibt keine neuere Version")
	}
	if a.busy() {
		return errors.New("Gerade läuft noch eine Übertragung. Bitte erst fertig kopieren lassen.")
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	if !a.upd.begin("loading") {
		return errors.New("Das Update läuft schon")
	}
	go func() {
		ctx := context.Background()
		exe, err := a.upd.fetch(ctx)
		if err == nil && a.busy() {
			err = errors.New("Inzwischen läuft eine Übertragung. Bitte erst fertig kopieren lassen.")
		}
		if err == nil {
			err = swap(ctx, path, exe)
		}
		if err != nil {
			a.upd.end("", err)
			return
		}
		a.upd.end("restart", nil)
		time.Sleep(1500 * time.Millisecond) // die Oberfläche soll den Neustart noch anzeigen
		restart(path)
	}()
	return nil
}

func (a *App) updateLoop(ctx context.Context) {
	wait := 2 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		a.mu.Lock()
		off := a.cfg.NoUpdateCheck
		a.mu.Unlock()
		wait = 6 * time.Hour
		if !off && a.upd.check(ctx) != nil {
			wait = 30 * time.Minute // auf LAN-Partys oft normal: kein Internet
		}
	}
}

// cleanUpdate entfernt die alte exe, sobald sie beendet ist.
func cleanUpdate() {
	if path, err := os.Executable(); err == nil {
		for i := 0; i < 20; i++ {
			if err := os.Remove(path + ".alt"); err == nil || errors.Is(err, os.ErrNotExist) {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
}
