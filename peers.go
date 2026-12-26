package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

type Peer struct {
	ID     string
	Name   string
	Addr   string // ip:port
	PIN    bool
	Manual bool
	Seen   time.Time
	token  string
}

const peerTTL = 15 * time.Second

func (a *App) addPeer(in InfoResp, addr string, manual bool) (isNew bool) {
	if in.App != appTag || in.ID == "" || len(in.ID) > 64 {
		return false
	}
	if len(in.Name) > 60 {
		in.Name = in.Name[:60]
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.ID == a.cfg.ID {
		return false
	}
	p := a.peers[in.ID]
	if p == nil {
		if len(a.peers) >= 500 {
			return false
		}
		p, isNew = &Peer{ID: in.ID}, true
		a.peers[in.ID] = p
	}
	// Ein noch aktiver PC behält seine Adresse (z. B. wenn er per LAN und WLAN verbunden ist).
	if isNew || manual || time.Since(p.Seen) > 8*time.Second || p.Addr == addr {
		p.Addr, p.Seen = addr, time.Now()
	}
	p.Name, p.PIN, p.Manual = in.Name, in.PIN, p.Manual || manual
	return
}

// discover sucht andere PCs per UDP-Broadcast.
func (a *App) discover(ctx context.Context) error {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: peerPort})
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); c.Close() }()
	go func() {
		for ctx.Err() == nil {
			b, _ := json.Marshal(a.info())
			for _, ip := range broadcastAddrs() {
				c.WriteToUDP(b, &net.UDPAddr{IP: ip, Port: peerPort})
			}
			time.Sleep(3 * time.Second)
		}
	}()
	buf := make([]byte, 2048)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			time.Sleep(50 * time.Millisecond) // Windows meldet hier auch harmlose ICMP-Fehler
			continue
		}
		var in InfoResp
		if json.Unmarshal(buf[:n], &in) != nil || in.Port < 1 || in.Port > 65535 || !isLAN(from.String()) {
			continue
		}
		if a.addPeer(in, net.JoinHostPort(from.IP.String(), strconv.Itoa(in.Port)), false) {
			b, _ := json.Marshal(a.info()) // neuen PCs direkt antworten
			c.WriteToUDP(b, from)
		}
	}
}

func localNets() (out []*net.IPNet) {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, x := range as {
			if n, ok := x.(*net.IPNet); ok && n.IP.To4() != nil {
				out = append(out, &net.IPNet{IP: n.IP.To4(), Mask: n.Mask})
			}
		}
	}
	return
}

func broadcastAddrs() []net.IP {
	out := []net.IP{net.IPv4bcast}
	for _, n := range localNets() {
		m := n.Mask
		if len(m) == 16 {
			m = m[12:]
		}
		b := make(net.IP, 4)
		for i := range b {
			b[i] = n.IP[i] | ^m[i]
		}
		out = append(out, b)
	}
	return out
}

var peerHTTP = &http.Client{
	Transport: &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		ResponseHeaderTimeout: 2 * time.Minute, // große Spielordner einlesen dauert
		MaxIdleConnsPerHost:   8,
		ReadBufferSize:        256 << 10,
		DisableCompression:    true,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type peerError struct {
	Code int
	Msg  string
}

// doneKey trägt den Fortschritt zum Absender, damit er ihn anzeigen kann.
type doneKey struct{}

func (e *peerError) Error() string { return e.Msg }

func (a *App) peerReq(ctx context.Context, id, method, path string, body []byte) (*http.Response, error) {
	a.mu.Lock()
	p := a.peers[id]
	var addr, token, name string
	if p != nil {
		addr, token = p.Addr, p.token
	}
	name = a.cfg.Name
	a.mu.Unlock()
	if addr == "" {
		return nil, errors.New("PC nicht erreichbar")
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if n, ok := ctx.Value(doneKey{}).(int64); ok {
		req.Header.Set("X-Done", strconv.FormatInt(n, 10))
	}
	req.Header.Set("X-Name", strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name))
	res, err := peerHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("Keine Verbindung zu %s", addr)
	}
	if res.StatusCode == http.StatusUnauthorized && a.reauth(ctx, id, token) {
		res.Body.Close()
		return a.peerReq(ctx, id, method, path, body)
	}
	if res.StatusCode != 200 {
		defer res.Body.Close()
		var e struct{ Error string }
		json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
		if e.Error == "" {
			e.Error = "Fehler " + res.Status
		}
		return nil, &peerError{res.StatusCode, e.Error}
	}
	return res, nil
}

func (a *App) peerJSON(ctx context.Context, id, method, path string, body []byte, limit int64, v any) error {
	res, err := a.peerReq(ctx, id, method, path, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, limit)).Decode(v); err != nil {
		return errors.New("Ungültige Antwort")
	}
	return nil
}

func (a *App) peerAuth(ctx context.Context, id, pin string) error {
	b, _ := json.Marshal(map[string]string{"pin": pin})
	var out struct{ Token string }
	if err := a.peerJSON(ctx, id, "POST", "/v1/auth", b, 4096, &out); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if p := a.peers[id]; p != nil {
		p.token = out.Token
	}
	a.pins[id] = pin
	return nil
}

// reauth meldet sich mit der schon eingegebenen PIN neu an, z. B. nach einem Neustart des Absenders.
func (a *App) reauth(ctx context.Context, id, used string) bool {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	a.mu.Lock()
	pin, ok := a.pins[id]
	p := a.peers[id]
	renewed := p != nil && p.token != used
	a.mu.Unlock()
	if renewed {
		return true // eine andere Anfrage war schneller
	}
	if !ok {
		return false
	}
	err := a.peerAuth(ctx, id, pin)
	var pe *peerError
	if errors.As(err, &pe) {
		a.mu.Lock()
		delete(a.pins, id)
		a.mu.Unlock()
	}
	return err == nil
}

// connectManual fügt einen PC per IP hinzu, falls die automatische Suche blockiert ist.
func (a *App) connectManual(ctx context.Context, addr string) error {
	addr = strings.TrimSpace(addr)
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		ip, err := netip.ParseAddr(addr)
		if err != nil {
			return errors.New("Ungültige IP-Adresse")
		}
		ap = netip.AddrPortFrom(ip, peerPort)
	}
	if !isLAN(ap.String()) {
		return errors.New("Adresse liegt nicht im lokalen Netzwerk")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+ap.String()+"/v1/info", nil)
	if err != nil {
		return err
	}
	res, err := peerHTTP.Do(req)
	if err != nil {
		return errors.New("Keine Verbindung zu " + ap.String())
	}
	defer res.Body.Close()
	var in InfoResp
	if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&in) != nil || in.App != appTag {
		return errors.New("LAN Game Share läuft nicht auf " + ap.String())
	}
	if in.ID == a.info().ID {
		return errors.New("Das ist die Adresse dieses PCs")
	}
	a.addPeer(in, ap.String(), true)
	return nil
}
