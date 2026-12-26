//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func detectEnv(e *Env) {
	e.SteamDir = firstDir(homeJoin(".local/share/Steam"), homeJoin(".steam/steam"))
}
func (e *Env) scanPlatform() []*Game { return nil }
func drives() []string               { return nil }
func openUI(url string)              { exec.Command("xdg-open", url).Start() }
func pickFolder() (string, error)    { return "", errors.New("Ordnerauswahl nicht verfügbar") }
func setupFirewall() error           { return errors.New("Nur unter Windows verfügbar") }
func keepAwake()                     {}
func alertBox(string)                {}

func freeSpace(p string) (int64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(p, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

func homeJoin(p string) string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, p)
}

func openBrowser(url string) { openUI(url) }

// Symbol und Benachrichtigungen gibt es nur unter Windows.
type tray struct{ ok bool }

func startTray(open, quit func()) *tray  { return &tray{} }
func (t *tray) setTip(string)            {}
func (t *tray) notify(title, txt string) {}
func (t *tray) close()                   {}

func isRunning(string) bool   { return false }
func autostart() bool         { return false }
func setAutostart(bool) error { return errors.New("Nur unter Windows verfügbar") }
