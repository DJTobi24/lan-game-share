package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Aktualisiert ein installiertes Spiel mit der neueren Version eines anderen PCs.
//
// Geänderte Dateien landen zuerst in <Spiel>/.lan-game-share-update/neu. Erst wenn alle geprüft
// sind, werden sie getauscht, die alten liegen so lange in "alt". Schlägt etwas fehl oder stürzt
// der PC ab, stellt undoSwap den vorherigen Stand wieder her.

const updDir = ".lan-game-share-update"

var (
	updNew  = filepath.Join(updDir, "neu")
	updOld  = filepath.Join(updDir, "alt")
	updPlan = filepath.Join(updDir, "plan.json") // vorhanden, solange getauscht wird
)

// personal erkennt Spielstände und Einstellungen. Die bleiben beim Aktualisieren unverändert.
func personal(p string) bool {
	p = strings.ToLower(p)
	if slices.Contains([]string{".sav", ".save", ".ini", ".cfg", ".conf", ".settings", ".log", ".dmp"}, path.Ext(p)) {
		return true
	}
	parts := strings.Split(p, "/")
	for _, d := range parts[:len(parts)-1] {
		switch strings.NewReplacer(" ", "", "_", "", "-", "").Replace(d) {
		case "save", "saves", "saved", "savegame", "savegames", "savedgames", "savedata", "userdata", "profiles", "screenshots", "logs", "crashes":
			return true
		}
	}
	return false
}

func (a *App) enqueueUpdate(peerID string, g RemoteGame) error {
	a.mu.Lock()
	own := a.findLocked(g.ID)
	a.mu.Unlock()
	if own == nil {
		return errors.New("Spiel ist nicht installiert")
	}
	if c, ok := cmpVersion(own.Version, g.Version); !ok || c >= 0 || g.Partial {
		return errors.New("Keine neuere Version vorhanden")
	}
	return a.addJob(peerID, &Job{Game: g, Target: filepath.Dir(own.Dir), Dest: own.Dir, Update: true})
}

var procRunning = isRunning

// launcherClosed: Steam und Epic überschreiben ihre Einträge beim Beenden und müssen deshalb geschlossen sein.
func launcherClosed(launcher string) error {
	switch {
	case launcher == LSteam && procRunning("steam.exe"):
		return errors.New("Steam ist geöffnet")
	case launcher == LEpic && procRunning("EpicGamesLauncher.exe"):
		return errors.New("Epic Games Launcher ist geöffnet")
	}
	return nil
}

func (a *App) runUpdate(ctx context.Context, j *Job) ([]string, error) {
	a.mu.Lock()
	own := a.findLocked(j.Game.ID)
	a.mu.Unlock()
	if own == nil || !samePath(own.Dir, j.Dest) {
		return nil, errors.New("Spiel ist nicht installiert")
	}
	dir := realDir(own.Dir)
	root, err := os.OpenRoot(dir) // Schreibzugriffe können diesen Ordner nicht verlassen
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := undoSwap(root); err != nil {
		return nil, writeHelp(err)
	}
	if err := root.RemoveAll(updOld); err != nil {
		return nil, writeHelp(err)
	}
	if err := root.MkdirAll(updNew, 0o755); err != nil {
		return nil, writeHelp(err)
	}
	local, err := listFiles(dir)
	if err != nil {
		return nil, err
	}
	exes := []string{}
	for _, f := range local {
		if strings.EqualFold(path.Ext(f.P), ".exe") {
			exes = append(exes, f.P)
		}
	}
	closed := func(files []string) error {
		if err := launcherClosed(own.Launcher); err != nil {
			return err
		}
		return notInUse(ctx, root, files)
	}
	if err := closed(exes); err != nil {
		return nil, err
	}

	var fr *FilesResp
	var todo map[int]bool
	for pass := 0; ; pass++ {
		if pass > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(retryPause):
			}
			j.done.Store(0)
		}
		var sig string
		if fr, sig, err = a.fetchListing(ctx, j); err != nil {
			return nil, err
		}
		if c, ok := cmpVersion(own.Version, fr.Game.Version); !ok || c >= 0 {
			return nil, errors.New("Keine neuere Version vorhanden")
		}
		if fr.Game.Partial {
			return nil, errors.New("Update beim Absender nicht abgeschlossen")
		}
		var skipped []FileEntry
		if todo, err = a.changedFiles(ctx, j, root, fr, sig); err == nil {
			skipped, err = a.stage(ctx, j, root, dir, fr, sig, todo)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		retry := errors.Is(err, errChanged) || errors.Is(err, errSkip)
		if err == nil && len(skipped) == 0 {
			break
		}
		if err != nil && !retry {
			return nil, writeHelp(err)
		}
		if pass >= 2 { // eine halbe Aktualisierung wäre schlimmer als keine
			return nil, errors.New("Dateien beim Absender in Benutzung")
		}
	}

	a.step(j, "Dateien werden ersetzt")
	files := []string{}
	for i := range todo {
		files = append(files, fr.Files[i].P)
	}
	slices.Sort(files)
	if err := closed(append(exes, files...)); err != nil {
		return nil, err
	}
	// Ab hier nicht mehr abbrechen, der Tausch dauert nur Sekunden.
	ctx = context.WithoutCancel(ctx)
	err = swapFiles(ctx, root, files)
	if err == nil {
		err = a.env.updateRecord(own, fr)
	}
	if err != nil {
		if e := undoSwap(root); e != nil {
			log.Println("Zurücksetzen:", own.Name, e)
			return nil, fmt.Errorf("%w (Zurücksetzen fehlgeschlagen, Dateien im Launcher überprüfen)", writeHelp(err))
		}
		return nil, writeHelp(err)
	}
	if err := patiently(ctx, func() error { return root.Remove(updPlan) }); err != nil {
		return nil, err
	}
	patiently(ctx, func() error { return root.RemoveAll(updDir) })
	j.done.Store(j.Total)
	return updateHints(own.Launcher), nil
}

func updateHints(launcher string) []string {
	return map[string][]string{
		LSteam: {"Steam starten", "Eigenschaften > Installierte Dateien > Dateien auf Fehler überprüfen"},
		LEpic:  {"Epic Games Launcher starten", "Bibliothek > Spiel > Verwalten > Überprüfen"},
		LGOG:   {"GOG Galaxy: Installation verwalten > Überprüfen/Reparieren"},
		LEA:    {"EA App: Spiel > Verwalten > Reparieren"},
		LBnet:  {"Battle.net: Scannen und reparieren"},
	}[launcher]
}

// stage holt die geänderten Dateien in den Zwischenordner.
func (a *App) stage(ctx context.Context, j *Job, root *os.Root, dir string, fr *FilesResp, sig string, todo map[int]bool) ([]FileEntry, error) {
	st, err := root.OpenRoot(updNew)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return a.copyPass(ctx, j, st, filepath.Join(dir, updNew), fr, sig, todo)
}

// changedFiles vergleicht den Inhalt aller Dateien mit dem Absender und liefert die abweichenden.
func (a *App) changedFiles(ctx context.Context, j *Job, root *os.Root, fr *FilesResp, sig string) (map[int]bool, error) {
	a.step(j, "Dateien werden verglichen")
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var seen atomic.Int64
	todo := map[int]bool{}
	ref := &listingRef{id: fr.Listing}
	ch := make(chan int)
	var total int64
	for _, f := range fr.Files {
		total += f.S
	}
	for range 4 {
		wg.Go(func() {
			for i := range ch {
				same, err := a.sameFile(ctx, j, root, fr.Files[i], i, ref, sig)
				if err != nil {
					stop(err)
					return
				}
				if !same {
					mu.Lock()
					todo[i] = true
					mu.Unlock()
				}
				n := seen.Add(fr.Files[i].S)
				a.step(j, fmt.Sprintf("Dateien werden verglichen (%d %%)", n*100/max(total, 1)))
			}
		})
	}
feed:
	for i, f := range fr.Files {
		if f.D || personal(f.P) {
			continue
		}
		select {
		case ch <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(ch)
	wg.Wait()
	return todo, context.Cause(ctx)
}

func (a *App) sameFile(ctx context.Context, j *Job, root *os.Root, fe FileEntry, idx int, ref *listingRef, sig string) (bool, error) {
	f, err := root.Open(filepath.FromSlash(fe.P))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("Datei nicht lesbar: %s", fe.P)
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() != fe.S {
		return false, err
	}
	for off := int64(0); off < fe.S; off += blockSize {
		h := sha256.New()
		if _, err := io.Copy(h, io.NewSectionReader(f, off, min(blockSize, fe.S-off))); err != nil {
			return false, fmt.Errorf("Datei nicht lesbar: %s", fe.P)
		}
		var sum struct{ SHA256 string }
		for try := 0; ; try++ {
			lid := ref.get()
			err := a.peerJSON(ctx, j.PeerID, "GET", fmt.Sprintf("/v1/sum?l=%s&i=%d&o=%d", lid, idx, off), nil, 1024, &sum)
			if err == nil {
				break
			}
			var pe *peerError
			if errors.As(err, &pe) {
				switch pe.Code {
				case 410:
					if err = a.renewListing(ctx, j, ref, lid, sig); errors.Is(err, errChanged) {
						return false, err
					}
				case 409, 423:
					return false, errSkip
				default:
					return false, err
				}
			}
			if try >= 4 {
				return false, err
			}
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-time.After(time.Duration(1<<try) * 300 * time.Millisecond):
			}
		}
		if sum.SHA256 != hex.EncodeToString(h.Sum(nil)) {
			return false, nil
		}
	}
	return true, nil
}

// notInUse prüft, ob sich die Dateien ersetzen lassen. Läuft das Spiel, sind sie gesperrt.
func notInUse(ctx context.Context, root *os.Root, files []string) error {
	for _, p := range files {
		p = filepath.FromSlash(p)
		open := func() error {
			f, err := root.OpenFile(p, os.O_RDWR, 0)
			if err == nil {
				return f.Close()
			}
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if errors.Is(err, os.ErrPermission) { // schreibgeschützt
				root.Chmod(p, 0o644)
			}
			return err
		}
		err := open()
		for i := 0; err != nil && i < 5; i++ { // Virenscanner sperren oft nur kurz
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
			err = open()
		}
		if errors.Is(err, os.ErrPermission) {
			return errors.New("Keine Schreibrechte im Spielordner")
		}
		if err != nil {
			return errors.New("Spiel ist geöffnet: " + filepath.Base(p))
		}
	}
	return nil
}

type swapPlan struct {
	Files []string `json:"files"`
}

func exists(root *os.Root, p string) bool { _, err := root.Lstat(p); return err == nil }

func moveFile(ctx context.Context, root *os.Root, from, to string) error {
	if err := root.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return patiently(ctx, func() error { return root.Rename(from, to) })
}

func swapFiles(ctx context.Context, root *os.Root, files []string) error {
	b, _ := json.Marshal(swapPlan{files})
	if err := root.WriteFile(updPlan+".tmp", b, 0o644); err != nil {
		return err
	}
	if err := root.Rename(updPlan+".tmp", updPlan); err != nil {
		return err
	}
	for _, f := range files {
		p := filepath.FromSlash(f)
		if exists(root, p) {
			if err := moveFile(ctx, root, p, filepath.Join(updOld, p)); err != nil {
				return err
			}
		}
		if err := moveFile(ctx, root, filepath.Join(updNew, p), p); err != nil {
			return err
		}
	}
	return nil
}

// undoSwap macht einen begonnenen Tausch rückgängig. Bereits geholte Dateien bleiben für den nächsten Versuch in "neu".
func undoSwap(root *os.Root) error {
	b, err := root.ReadFile(updPlan)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var plan swapPlan
	if err == nil {
		err = json.Unmarshal(b, &plan)
	}
	if err != nil {
		return err
	}
	ctx := context.Background()
	for _, f := range plan.Files {
		if err := checkRel(f); err != nil {
			return err
		}
		p := filepath.FromSlash(f)
		neu, alt := filepath.Join(updNew, p), filepath.Join(updOld, p)
		if !exists(root, neu) && exists(root, p) {
			if err := moveFile(ctx, root, p, neu); err != nil {
				return err
			}
		}
		if exists(root, alt) {
			if err := moveFile(ctx, root, alt, p); err != nil {
				return err
			}
		}
	}
	return patiently(ctx, func() error { return root.Remove(updPlan) })
}

// dropUpdate verwirft eine angefangene Aktualisierung, das installierte Spiel bleibt unverändert.
func dropUpdate(dir string) {
	root, err := os.OpenRoot(realDir(dir))
	if err != nil {
		return
	}
	defer root.Close()
	if err := undoSwap(root); err != nil {
		log.Println("Zurücksetzen:", dir, err)
		return // "alt" enthält noch Originale
	}
	root.RemoveAll(updDir)
}

// recoverUpdates setzt Aktualisierungen zurück, die durch einen Absturz mitten im Tausch stehen geblieben sind.
func (a *App) recoverUpdates() {
	a.mu.Lock()
	games := append([]*Game(nil), a.games...)
	a.mu.Unlock()
	undone := false
	for _, g := range games {
		dir := realDir(g.Dir)
		if _, err := os.Stat(filepath.Join(dir, updPlan)); err != nil {
			continue
		}
		root, err := os.OpenRoot(dir)
		if err == nil {
			err = undoSwap(root)
			root.Close()
		}
		log.Println("Unterbrochene Aktualisierung zurückgesetzt:", g.Name, err)
		undone = true
	}
	if undone {
		a.scan()
	}
}

// updateRecord trägt die neue Version beim Launcher ein. Bei den anderen Launchern steht sie im Spielordner.
func (e *Env) updateRecord(g *Game, fr *FilesResp) error {
	switch g.Launcher {
	case LSteam:
		return e.updateSteam(g, fr)
	case LEpic:
		return e.updateEpic(g, fr)
	}
	return nil
}

func (e *Env) updateSteam(g *Game, fr *FilesResp) error {
	lib := e.steamLibraryOf(filepath.Dir(g.Dir))
	if lib == "" {
		return errors.New("Steam-Bibliothek nicht gefunden")
	}
	p := filepath.Join(lib, "steamapps", "appmanifest_"+g.Key+".acf")
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	root, err := parseVDF(string(b))
	if err != nil {
		return err
	}
	app := root.Get("AppState")
	if app == nil {
		return errors.New("Steam-Eintrag ungültig")
	}
	s, err := steamManifest(fr.Steam, g.Key, app.Str("installdir"))
	if err != nil {
		return err
	}
	src, err := parseVDF(s)
	if err != nil {
		return err
	}
	// Sprache, Konto und andere eigene Angaben bleiben, Reste eines offenen Steam-Updates fallen weg.
	drop := []string{"TargetBuildID", "UpdateResult", "BytesToDownload", "BytesDownloaded", "BytesToStage", "BytesStaged", "StagedDepots"}
	take := []string{"StateFlags", "buildid", "SizeOnDisk", "LastUpdated", "StagingSize", "InstalledDepots", "SharedDepots"}
	app.Kids = slices.DeleteFunc(app.Kids, func(k *VDF) bool {
		return slices.ContainsFunc(drop, func(n string) bool { return strings.EqualFold(n, k.Key) })
	})
	for _, n := range take {
		neu := src.Get("AppState").Get(n)
		if neu == nil {
			continue
		}
		if old := app.Get(n); old != nil {
			*old = *neu
		} else {
			app.Kids = append(app.Kids, neu)
		}
	}
	return writeOver(p, []byte(root.String()))
}

func (e *Env) updateEpic(g *Game, fr *FilesResp) error {
	name, b, err := epicRecord(fr.Epic, g.Key, g.Dir)
	if err != nil {
		return err
	}
	// Der Eintrag hängt über seine Kennung an Dateien in .egstore, deshalb gilt ab jetzt der des Absenders.
	dst := filepath.Join(e.EpicManifests, name)
	files, _ := filepath.Glob(filepath.Join(globEscape(e.EpicManifests), "*.item"))
	if err := writeOver(dst, b); err != nil {
		return err
	}
	for _, f := range files {
		var it epicItem
		if json.Unmarshal(readSmall(f), &it) == nil && it.AppName == g.Key && !samePath(f, dst) {
			os.Remove(f)
		}
	}
	return nil
}

// writeOver ersetzt eine Datei in einem Schritt.
func writeOver(p string, b []byte) error {
	tmp := p + ".lgs-tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	err := patiently(context.Background(), func() error { return os.Rename(tmp, p) })
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
