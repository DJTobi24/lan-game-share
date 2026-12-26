package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	stQueued  = "queued"
	stRunning = "running"
	stDone    = "done"
	stError   = "error"
	stStopped = "stopped"
)

type Job struct {
	ID       string     `json:"id"`
	PeerID   string     `json:"peer"`
	PeerName string     `json:"peer_name"`
	Game     RemoteGame `json:"game"`
	Update   bool       `json:"update"` // installiertes Spiel aktualisieren
	Target   string     `json:"target"` // Überordner
	Dest     string     `json:"dest"`   // tatsächlicher Spielordner
	State    string     `json:"state"`
	Step     string     `json:"step"`
	Error    string     `json:"error"`
	Hints    []string   `json:"hints"`
	Total    int64      `json:"total"`
	Done     int64      `json:"done"`
	Speed    float64    `json:"speed"`

	done   atomic.Int64
	cancel context.CancelFunc
}

// marker liegt im Zielordner, solange die Kopie unfertig ist. Nur Ordner mit marker
// werden fortgesetzt oder verworfen, alle anderen bleiben unangetastet.
type marker struct {
	Game string `json:"game"`
}

func readMarker(dir string) (m marker, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, markerName))
	return m, err == nil && json.Unmarshal(b, &m) == nil
}

func (a *App) kick() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (a *App) enqueue(peerID string, g RemoteGame, target string) error {
	if !filepath.IsAbs(target) {
		return errors.New("Vollständiger Ordnerpfad erforderlich")
	}
	return a.addJob(peerID, &Job{Game: g, Target: filepath.Clean(target)})
}

func (a *App) addJob(peerID string, n *Job) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.peers[peerID]
	if p == nil {
		return errors.New("PC nicht erreichbar")
	}
	for _, j := range a.jobs {
		if j.Game.ID == n.Game.ID && (j.State == stQueued || j.State == stRunning) {
			return errors.New("Spiel wird bereits geladen")
		}
	}
	n.ID, n.PeerID, n.PeerName, n.State, n.Total, n.Hints = randHex(6), peerID, p.Name, stQueued, n.Game.Size, []string{}
	a.jobs = append(a.jobs, n)
	a.kick()
	return nil
}

func (a *App) job(id string) *Job {
	for _, j := range a.jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func (a *App) jobAction(id, action string) error {
	trash, drop := "", ""
	defer func() {
		// Läuft nach dem Unlock, damit das Löschen großer Ordner nichts blockiert.
		if trash != "" {
			os.RemoveAll(trash)
		}
		if drop != "" {
			dropUpdate(drop)
		}
	}()
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.job(id)
	if j == nil {
		return errors.New("Übertragung nicht gefunden")
	}
	active := j.State == stRunning
	switch action {
	case "stop":
		if active {
			j.cancel()
		} else if j.State == stQueued {
			j.State = stStopped
		}
	case "resume":
		if j.State == stStopped || j.State == stError {
			j.State, j.Error = stQueued, ""
			a.kick()
		}
	case "remove", "discard":
		if active {
			return errors.New("Übertragung ist noch aktiv")
		}
		if action == "discard" && j.State != stDone && j.Update {
			drop = j.Dest
		} else if action == "discard" && j.State != stDone && j.Dest != "" {
			if m, ok := readMarker(j.Dest); ok && m.Game == j.Game.ID {
				trash = j.Dest
			}
		}
		for i, x := range a.jobs {
			if x == j {
				a.jobs = append(a.jobs[:i], a.jobs[i+1:]...)
				break
			}
		}
	default:
		return errors.New("unbekannte Aktion")
	}
	return nil
}

// jobLoop arbeitet die Warteschlange nacheinander ab.
func (a *App) jobLoop() {
	for range a.wake {
		for {
			a.mu.Lock()
			var j *Job
			for _, x := range a.jobs {
				if x.State == stQueued {
					j = x
					break
				}
			}
			if j == nil {
				a.mu.Unlock()
				break
			}
			ctx, cancel := context.WithCancel(context.Background())
			j.State, j.cancel, j.Speed = stRunning, cancel, 0
			a.mu.Unlock()

			go a.meter(ctx, j)
			hints, err := a.runJob(ctx, j)
			stopped := ctx.Err() != nil
			cancel()

			a.mu.Lock()
			j.Done, j.Speed, j.Step = j.done.Load(), 0, ""
			switch {
			case err == nil:
				j.State, j.Hints = stDone, hints
			case stopped:
				j.State = stStopped
			default:
				j.State, j.Error = stError, err.Error()
			}
			a.mu.Unlock()
			a.reportEnd(j, err == nil)
			what := "Kopieren"
			if j.Update {
				what = "Update"
			}
			switch {
			case err == nil:
				go a.scan()
				a.push(what+" abgeschlossen", j.Game.Name+" von "+j.PeerName)
			case !stopped:
				a.push(what+" fehlgeschlagen", j.Game.Name+": "+err.Error())
			}
		}
	}
}

// reportEnd sagt dem Absender Bescheid. Klappt das nicht, verschwindet die Anzeige dort von selbst.
func (a *App) reportEnd(j *Job, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b, _ := json.Marshal(map[string]any{"game": j.Game.ID, "ok": ok})
	if res, err := a.peerReq(ctx, j.PeerID, "POST", "/v1/end", b); err == nil {
		res.Body.Close()
	}
}

// meter misst die Geschwindigkeit, geglättet über einige Sekunden.
func (a *App) meter(ctx context.Context, j *Job) {
	last, t := int64(-1), time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		now, n := time.Now(), j.done.Load()
		a.mu.Lock()
		if j.State == stRunning {
			if last >= 0 {
				s := max(0, float64(n-last)/now.Sub(t).Seconds())
				if j.Speed == 0 {
					j.Speed = s
				}
				j.Speed = j.Speed*0.7 + s*0.3
			}
			j.Done = n
		}
		a.mu.Unlock()
		last, t = n, now
	}
}

func (a *App) step(j *Job, s string) {
	a.mu.Lock()
	j.Step = s
	a.mu.Unlock()
}

func (a *App) fetchListing(ctx context.Context, j *Job) (*FilesResp, string, error) {
	var fr FilesResp
	if err := a.peerJSON(ctx, j.PeerID, "GET", "/v1/games/"+j.Game.ID+"/files", nil, 512<<20, &fr); err != nil {
		return nil, "", err
	}
	if fr.Game.ID != j.Game.ID || len(fr.Files) == 0 {
		return nil, "", errors.New("Keine Dateien gefunden")
	}
	h := sha256.New()
	seen := map[string]bool{}
	for _, f := range fr.Files {
		k := strings.ToLower(f.P)
		if err := checkRel(f.P); err != nil {
			return nil, "", err
		}
		if seen[k] || f.S < 0 {
			return nil, "", fmt.Errorf("ungültiger Eintrag %q in der Dateiliste", f.P)
		}
		seen[k] = true
		fmt.Fprintf(h, "%q %d %d %t\n", f.P, f.S, f.M, f.D)
	}
	if err := checkName(fr.DirName); err != nil {
		return nil, "", err
	}
	return &fr, hex.EncodeToString(h.Sum(nil)), nil
}

func writeHelp(err error) error {
	if errors.Is(err, os.ErrPermission) {
		return errors.New("Keine Schreibrechte im Zielordner")
	}
	return err
}

func (a *App) runJob(ctx context.Context, j *Job) ([]string, error) {
	j.done.Store(0)
	a.step(j, "Dateiliste wird geladen")
	if j.Update {
		return a.runUpdate(ctx, j)
	}
	fr, sig, err := a.fetchListing(ctx, j)
	if err != nil {
		return nil, err
	}
	dest := filepath.Join(j.Target, fr.DirName)
	if lib := a.env.steamLibraryOf(j.Target); lib != "" && fr.Game.Launcher == LSteam {
		for _, l := range a.env.steamLibraries() {
			if _, err := os.Stat(filepath.Join(l, "steamapps", "appmanifest_"+fr.Game.Key+".acf")); err == nil {
				return nil, errors.New("Spiel ist in Steam bereits vorhanden")
			}
		}
	}

	// Vorhandene Ordner nur anfassen, wenn sie von einer abgebrochenen Übertragung stammen.
	old, resumed := readMarker(dest)
	if resumed && old.Game != fr.Game.ID {
		return nil, errors.New("Ordner wird bereits verwendet: " + dest)
	}
	if !resumed {
		if es, err := os.ReadDir(dest); err == nil && len(es) > 0 {
			return nil, errors.New("Ordner existiert bereits: " + dest)
		}
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, writeHelp(err)
	}
	root, err := os.OpenRoot(dest) // Schreibzugriffe können diesen Ordner nicht verlassen
	if err != nil {
		return nil, err
	}
	defer root.Close()
	mb, _ := json.Marshal(marker{fr.Game.ID})
	if err := root.WriteFile(markerName, mb, 0o644); err != nil {
		return nil, writeHelp(err)
	}
	a.mu.Lock()
	j.Dest = dest
	a.cfg.Copies[fr.Game.ID] = dest
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}

	// Spielt der Absender gerade, sind einzelne Dateien gesperrt oder ändern sich.
	// Die werden übersprungen und in einem neuen Durchgang noch einmal versucht.
	var skipped []FileEntry
	for pass := 0; ; pass++ {
		if pass > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(retryPause):
			}
			dir := fr.DirName
			if fr, sig, err = a.fetchListing(ctx, j); err != nil {
				return nil, err
			}
			if fr.DirName != dir {
				return nil, errors.New("Spiel wurde beim Absender verschoben")
			}
			j.done.Store(0)
		}
		skipped, err = a.copyPass(ctx, j, root, dest, fr, sig, nil)
		if errors.Is(err, errChanged) && pass < 4 {
			continue
		}
		if err != nil {
			return nil, writeHelp(err)
		}
		if len(skipped) == 0 || pass >= 2 {
			break
		}
	}
	var lost int64
	names := []string{}
	for _, f := range skipped {
		lost += f.S
		if len(names) < 3 {
			names = append(names, f.P)
		}
	}
	list := strings.Join(names, ", ")
	if lost > 64<<20 || len(skipped) > 50 {
		return nil, fmt.Errorf("%d Dateien beim Absender in Benutzung (z. B. %s)", len(skipped), list)
	}

	a.step(j, "Launcher-Eintrag wird erstellt")
	removeParts(root)
	hints := a.register(fr, j.Target, dest)
	if len(skipped) > 0 {
		hints = append([]string{fmt.Sprintf("Übersprungen, da in Benutzung: %s (%d)", list, len(skipped))}, hints...)
	}
	j.done.Store(j.Total)
	if err := patiently(ctx, func() error { return root.Remove(markerName) }); err != nil {
		return nil, err
	}
	return hints, nil
}

var retryPause = 3 * time.Second

// copyPass kopiert alles, was im Zielordner noch fehlt, und liefert die übersprungenen Dateien.
// Mit only werden nur diese Dateien beachtet.
func (a *App) copyPass(ctx context.Context, j *Job, root *os.Root, dest string, fr *FilesResp, sig string, only map[int]bool) ([]FileEntry, error) {
	a.step(j, "Dateien werden geprüft")
	var have, total int64
	todo := []int{}
	for i, f := range fr.Files {
		if only != nil && !only[i] {
			continue
		}
		total += f.S
		p := filepath.FromSlash(f.P)
		if f.D {
			if err := root.MkdirAll(p, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		if fi, err := root.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Size() == f.S && abs(fi.ModTime().Unix()-f.M) <= 2 {
			have += f.S
			j.done.Add(f.S)
			continue
		}
		if fi, err := root.Stat(partName(f)); err == nil {
			have += min(fi.Size(), f.S)
		}
		todo = append(todo, i)
	}
	a.mu.Lock()
	j.Total = total
	a.mu.Unlock()
	if free, err := freeSpace(dest); err == nil && free < total-have+(256<<20) {
		return nil, fmt.Errorf("Zu wenig Speicherplatz (%.1f GB benötigt, %.1f GB frei)", gb(total-have), gb(free))
	}

	a.step(j, "Dateien werden kopiert")
	wctx, stop := context.WithCancel(ctx)
	defer stop()
	ch := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	var skipped []FileEntry
	ref := &listingRef{id: fr.Listing}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range ch {
				err := a.fetchFile(wctx, j, root, fr.Files[i], i, ref, sig)
				if err == nil {
					continue
				}
				mu.Lock()
				if errors.Is(err, errSkip) {
					skipped = append(skipped, fr.Files[i])
					mu.Unlock()
					continue
				}
				if first == nil {
					first = err
				}
				mu.Unlock()
				stop()
				return
			}
		}()
	}
feed:
	for _, i := range todo {
		select {
		case ch <- i:
		case <-wctx.Done():
			break feed
		}
	}
	close(ch)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return skipped, first
}

var (
	errSkip    = errors.New("Datei in Benutzung")
	errChanged = errors.New("Spiel wurde beim Absender geändert")
)

// partName enthält Größe und Zeitstempel, damit nie Teile verschiedener Versionen gemischt werden.
func partName(f FileEntry) string {
	return fmt.Sprintf("%s.%x-%x%s", filepath.FromSlash(f.P), f.S, f.M, partSuffix)
}

// removeParts räumt angefangene Dateien weg, die zu einer älteren Version gehörten.
func removeParts(root *os.Root) {
	fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.HasSuffix(p, partSuffix) {
			root.Remove(filepath.FromSlash(p))
		}
		return nil
	})
}

// patiently wiederholt kurze Dateioperationen. Virenscanner halten neue Dateien
// unter Windows oft einen Moment lang fest.
func patiently(ctx context.Context, fn func() error) error {
	var err error
	for i := 0; i < 25; i++ {
		if err = fn(); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return err
}

func abs(n int64) int64  { return max(n, -n) }
func gb(n int64) float64 { return float64(n) / 1e9 }

// listingRef hält die Listen-ID beim Absender. Startet der neu, wird die Liste einmal neu geholt.
type listingRef struct {
	mu sync.Mutex
	id string
}

func (l *listingRef) get() string { l.mu.Lock(); defer l.mu.Unlock(); return l.id }

func (a *App) renewListing(ctx context.Context, j *Job, ref *listingRef, old, sig string) error {
	ref.mu.Lock()
	defer ref.mu.Unlock()
	if ref.id != old {
		return nil
	}
	fr, s, err := a.fetchListing(ctx, j)
	if err != nil {
		return err
	}
	if s != sig {
		return errChanged
	}
	ref.id = fr.Listing
	return nil
}

func (a *App) fetchFile(ctx context.Context, j *Job, root *os.Root, fe FileEntry, idx int, ref *listingRef, sig string) error {
	p := filepath.FromSlash(fe.P)
	if d := filepath.Dir(p); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	part := partName(fe)
	f, err := root.OpenFile(part, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	// Nur vollständig geprüfte Blöcke zählen, ein angefangener Block wird neu geladen.
	off := fi.Size() / blockSize * blockSize
	if off > fe.S {
		off = 0
	}
	if err := f.Truncate(off); err != nil {
		return err
	}
	j.done.Add(off)

	for off < fe.S {
		n := min(blockSize, fe.S-off)
		for try := 0; ; try++ {
			lid := ref.get()
			err := a.fetchBlock(ctx, j, f, lid, idx, off, n)
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var de *diskError
			if errors.As(err, &de) {
				return de.err
			}
			var pe *peerError
			if errors.As(err, &pe) {
				switch pe.Code {
				case 410:
					if err = a.renewListing(ctx, j, ref, lid, sig); err == nil && try < 6 {
						continue
					}
					if errors.Is(err, errChanged) {
						return err
					}
				case 401:
					return errors.New("PIN wurde geändert")
				case 404:
					return err
				case 409, 423:
					j.done.Add(-off)
					return errSkip
				}
			}
			if try >= 6 {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(1<<try) * 500 * time.Millisecond):
			}
		}
		off += n
	}
	if err := f.Close(); err != nil {
		return err
	}
	mt := time.Unix(fe.M, 0)
	if err := patiently(ctx, func() error { return root.Chtimes(part, mt, mt) }); err != nil {
		return err
	}
	return patiently(ctx, func() error { return root.Rename(part, p) })
}

type diskError struct{ err error }

func (d *diskError) Error() string { return d.err.Error() }

func (a *App) fetchBlock(ctx context.Context, j *Job, f *os.File, lid string, idx int, off, n int64) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ctx = context.WithValue(ctx, doneKey{}, j.done.Load())
	res, err := a.peerReq(ctx, j.PeerID, "GET", fmt.Sprintf("/v1/block?l=%s&i=%d&o=%d", lid, idx, off), nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	// Abbruch, wenn 30 Sekunden lang nichts ankommt.
	dog := time.AfterFunc(30*time.Second, cancel)
	defer dog.Stop()

	var got int64
	defer func() {
		if err != nil {
			j.done.Add(-got)
			f.Truncate(off)
		}
	}()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		m, rerr := res.Body.Read(buf)
		dog.Reset(30 * time.Second)
		if m > 0 {
			if got+int64(m) > n {
				return errors.New("Ungültige Daten empfangen")
			}
			h.Write(buf[:m])
			if _, werr := f.WriteAt(buf[:m], off+got); werr != nil {
				return &diskError{werr}
			}
			got += int64(m)
			j.done.Add(int64(m))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return errors.New("Verbindung unterbrochen")
		}
	}
	if got != n || res.Trailer.Get("X-Sha256") != hex.EncodeToString(h.Sum(nil)) {
		return errors.New("Prüfsumme ungültig")
	}
	return nil
}
