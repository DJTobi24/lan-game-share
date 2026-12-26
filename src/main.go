// LAN Game Share: installierte Spiele im lokalen Netz von PC zu PC kopieren.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	var env Env
	dataDir := flag.String("data", "", "Ordner für Einstellungen")
	port := flag.Int("port", peerPort, "Port für Übertragungen")
	ui := flag.Int("ui-port", uiPort, "Port der Oberfläche auf 127.0.0.1")
	steam := flag.String("steam", "", "Steam-Ordner (sonst automatisch)")
	epic := flag.String("epic", "", "Epic-Manifestordner (sonst automatisch)")
	noOpen := flag.Bool("no-open", false, "Oberfläche nicht automatisch öffnen")
	flag.Parse()

	detectEnv(&env)
	if *steam != "" {
		env.SteamDir = *steam
	}
	if *epic != "" {
		env.EpicManifests = *epic
	}
	if *dataDir == "" {
		d, err := os.UserConfigDir()
		if err != nil {
			fatal(err)
		}
		*dataDir = filepath.Join(d, "LanGameShare")
	}
	open := func(u string) {
		fmt.Println("Oberfläche:", u)
		if !*noOpen {
			openUI(u)
		}
	}

	// Läuft das Programm schon, wird nur dessen Fenster wieder geöffnet.
	urlFile := filepath.Join(*dataDir, "ui-url")
	host := fmt.Sprintf("127.0.0.1:%d", *ui)
	uln, err := net.Listen("tcp4", host)
	if err != nil {
		if b, e := os.ReadFile(urlFile); e == nil && strings.HasPrefix(string(b), "http://"+host+"/") {
			open(string(b))
			return
		}
		fatal(fmt.Errorf("Port %d ist belegt: %w", *ui, err))
	}

	a, err := newApp(env, *dataDir, *port)
	if err != nil {
		fatal(err)
	}
	ctx, quit := context.WithCancel(context.Background())
	next := "" // nach einem Update: die neue exe
	u := &uiServer{a: a, token: randHex(16), host: host, quit: quit, restart: func(exe string) { next = exe; quit() }}

	pln, err := net.Listen("tcp4", fmt.Sprintf(":%d", *port))
	if err != nil {
		fatal(fmt.Errorf("Port %d ist belegt: %w", *port, err))
	}
	if f, err := os.OpenFile(filepath.Join(*dataDir, "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		log.SetOutput(f)
	}
	go func() {
		if err := a.discover(ctx); err != nil {
			log.Println("Suche:", err)
			a.mu.Lock()
			u.warn = "Automatische Suche nicht verfügbar. PCs per IP hinzufügen."
			a.mu.Unlock()
		}
	}()
	go (&http.Server{Handler: a.peerHandler(), ReadHeaderTimeout: 10 * time.Second}).Serve(pln)
	go (&http.Server{Handler: u.handler(), ReadHeaderTimeout: 10 * time.Second}).Serve(uln)
	a.run()
	go a.updateLoop(ctx)
	go cleanUpdate()

	url := "http://" + host + "/?t=" + u.token
	if err := os.WriteFile(urlFile, []byte(url), 0o600); err != nil {
		fatal(err)
	}
	icon := startTray(func() { openUI(url) }, quit)
	a.mu.Lock()
	a.notify = icon.notify
	a.mu.Unlock()
	go a.trayLoop(ctx, icon)
	open(url)
	<-ctx.Done()
	icon.close()
	os.Remove(urlFile)
	if next != "" {
		// Ports freigeben, damit die neue Version sie übernehmen kann.
		uln.Close()
		pln.Close()
		if err := exec.Command(next, os.Args[1:]...).Start(); err != nil {
			fatal(fmt.Errorf("Neustart nach Update fehlgeschlagen: %w", err))
		}
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	alertBox(err.Error())
	os.Exit(1)
}
