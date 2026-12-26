package main

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// push zeigt eine Windows-Benachrichtigung, wenn sie nicht abgeschaltet sind.
func (a *App) push(title, text string) {
	a.mu.Lock()
	fn, off := a.notify, a.cfg.NoPush
	a.mu.Unlock()
	if fn != nil && !off {
		fn(title, text)
	}
}

// cleanText entfernt Steuerzeichen und kürzt. Namen kommen von fremden PCs.
func cleanText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// status ist der Text am Symbol neben der Uhr.
func (a *App) status() string {
	pct := func(d, t int64) int64 { return d * 100 / max(t, 1) }
	out := []string{"LAN Game Share"}
	a.mu.Lock()
	for _, j := range a.jobs {
		if j.State == stRunning {
			out = append(out, fmt.Sprintf("Download %s: %d %%", cleanText(j.Game.Name, 30), pct(j.Done, j.Total)))
		}
	}
	a.mu.Unlock()
	for _, u := range a.srv.uploads() {
		if u.State == upSending && len(out) < 3 {
			out = append(out, fmt.Sprintf("Upload %s: %d %%", cleanText(u.Game, 30), pct(u.Done, u.Total)))
		}
	}
	return strings.Join(out, "\n")
}

func (a *App) trayLoop(ctx context.Context, t *tray) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
			t.setTip(a.status())
		}
	}
}

var closeDelay = 3 * time.Second

// uiClosed meldet einmal pro Start, dass das Programm ohne Fenster weiterläuft.
func (a *App) uiClosed() {
	at := time.Now()
	time.Sleep(closeDelay)
	a.mu.Lock()
	skip := a.toldHidden || a.lastPoll.After(at) // nur neu geladen oder zweites Fenster offen
	a.toldHidden = a.toldHidden || !skip
	a.mu.Unlock()
	if !skip {
		a.push("LAN Game Share", "Läuft im Hintergrund weiter")
	}
}
