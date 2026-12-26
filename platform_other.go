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
func pickFolder() (string, error)    { return "", errors.New("Bitte den Pfad eintippen") }
func setupFirewall() error           { return errors.New("nur unter Windows verfügbar") }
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
