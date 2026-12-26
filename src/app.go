package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	peerPort = 47810 // TCP für Übertragung, UDP für die Suche
	uiPort   = 47811 // nur 127.0.0.1
)

// Env enthält die gefundenen Launcher-Pfade.
type Env struct {
	SteamDir      string
	EpicManifests string
	AmazonDB      string // GameInstallInfo.sqlite
	ItchDir       string
}

type Config struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	PIN     string          `json:"pin"`
	Shared  map[string]bool `json:"shared"`
	Folders []string        `json:"folders"`

	NoUpdateCheck bool `json:"no_update_check"`

	NoPush bool `json:"no_push"`

	Copies map[string]string `json:"copies"` // geholte Spiele: ID und Zielordner
}

type App struct {
	env     Env
	dataDir string
	port    int // eigener TCP-Port

	mu       sync.Mutex
	cfg      Config
	games    []*Game
	scanning bool
	rescan   bool
	peers    map[string]*Peer
	jobs     []*Job
	wake     chan struct{}
	pins     map[string]string // eingegebene PINs anderer PCs, nur im Speicher

	authMu sync.Mutex

	notify     func(title, text string)
	lastPoll   time.Time // letzte Abfrage der Oberfläche
	toldHidden bool

	srv peerServer
	upd updater
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func newApp(env Env, dataDir string, port int) (*App, error) {
	a := &App{env: env, dataDir: dataDir, port: port, peers: map[string]*Peer{}, pins: map[string]string{}, wake: make(chan struct{}, 1)}
	a.srv.init()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(a.cfgPath())
	if err == nil {
		err = json.Unmarshal(b, &a.cfg)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("Einstellungen unlesbar: " + a.cfgPath() + ": " + err.Error())
	}
	if a.cfg.Shared == nil {
		a.cfg.Shared = map[string]bool{}
	}
	if a.cfg.Copies == nil {
		a.cfg.Copies = map[string]string{}
	}
	if a.cfg.ID == "" {
		a.cfg.ID = randHex(8)
	}
	if a.cfg.Name == "" {
		if a.cfg.Name, _ = os.Hostname(); a.cfg.Name == "" {
			a.cfg.Name = "PC"
		}
	}
	return a, a.saveLocked()
}

func (a *App) cfgPath() string { return filepath.Join(a.dataDir, "config.json") }

func (a *App) saveLocked() error {
	b, _ := json.MarshalIndent(a.cfg, "", "  ")
	tmp := a.cfgPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.cfgPath())
}

// scan sucht die Spiele auf diesem PC. Läuft schon eine Suche, hängt sie eine weitere an,
// denn die laufende kann ein gerade fertig kopiertes Spiel verpasst haben.
func (a *App) scan() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scanning {
		a.rescan = true
		return
	}
	a.scanning = true
	for again := true; again; again = a.rescan {
		a.rescan = false
		folders := append([]string(nil), a.cfg.Folders...)
		a.mu.Unlock()
		games := a.env.scanGames(folders)
		a.mu.Lock()
		a.games = games
	}
	a.scanning = false
}

// sharedGame liefert ein Spiel nur, wenn es freigegeben ist.
func (a *App) sharedGame(id string) *Game {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.cfg.Shared[id] {
		return nil
	}
	return a.findLocked(id)
}

func (a *App) findLocked(id string) *Game {
	for _, g := range a.games {
		if g.ID == id {
			return g
		}
	}
	return nil
}

func (a *App) run() {
	go func() {
		a.scan()
		a.recoverUpdates()
		a.jobLoop()
	}()
	go func() {
		for range time.Tick(30 * time.Second) {
			if a.busy() {
				keepAwake()
			}
		}
	}()
}

func (a *App) busy() bool {
	for _, u := range a.srv.uploads() {
		if u.State == upSending {
			return true
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, j := range a.jobs {
		if j.State == stRunning {
			return true
		}
	}
	return false
}
