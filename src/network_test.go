package main

import (
	"context"
	"testing"
	"time"
)

func TestNetworkGames(t *testing.T) {
	p := setup(t, nil)
	p.share()
	ctx := context.Background()
	r := p.dst.networkGames(ctx)
	if len(r.Games) != 1 || len(r.Games[0].Sources) != 1 || r.Games[0].Sources[0].Peer != p.src.cfg.ID || len(r.Locked)+len(r.Failed) != 0 {
		t.Fatalf("%+v", r)
	}
	// PC mit PIN
	p.src.mu.Lock()
	p.src.cfg.PIN = "1234"
	p.src.mu.Unlock()
	if r = p.dst.networkGames(ctx); len(r.Games) != 0 || len(r.Locked) != 1 {
		t.Fatalf("%+v", r)
	}
	must(t, p.dst.peerAuth(ctx, p.src.cfg.ID, "1234"))
	if r = p.dst.networkGames(ctx); len(r.Games) != 1 || len(r.Locked) != 0 {
		t.Fatalf("%+v", r)
	}
	// ein PC ohne Antwort hält die anderen nicht auf, ein abgemeldeter wird nicht gefragt
	p.dst.mu.Lock()
	p.dst.peers["weg"] = &Peer{ID: "weg", Name: "Weg", Addr: "127.0.0.1:1", Seen: time.Now()}
	p.dst.peers["alt"] = &Peer{ID: "alt", Name: "Alt", Addr: "127.0.0.1:1", Seen: time.Now().Add(-time.Hour)}
	p.dst.mu.Unlock()
	if r = p.dst.networkGames(ctx); len(r.Games) != 1 || len(r.Failed) != 1 || r.Failed[0].ID != "weg" {
		t.Fatalf("%+v", r)
	}
}

func TestMergeGames(t *testing.T) {
	o := func(peer, launcher, id, name, version string, partial bool) offer {
		return offer{peerRef{peer, peer}, PeerGame{RemoteGame: RemoteGame{ID: id, Launcher: launcher, Name: name, Version: version, Partial: partial}}}
	}
	gs := mergeGames("ich", []offer{
		o("a", LSteam, "s1", "Zebra", "100", false),
		o("b", LSteam, "s1", "Zebra", "120", false),
		o("c", LSteam, "s1", "Zebra", "130", true),
		o("d", LSteam, "s1", "Zebra", "", false),
		o("a", LEpic, "e1", "Zebra", "", false),
		o("a", LFolder, "f1", "Block Welt", "", false),
		o("b", LFolder, "f2", "blockwelt", "", false),
	})
	if len(gs) != 3 || len(gs[0].Sources) != 2 || gs[1].Launcher != LEpic || len(gs[2].Sources) != 4 {
		t.Fatalf("%+v", gs)
	}
	s := gs[2].Sources
	if s[0].Peer != "b" || s[1].Peer != "a" || s[2].Peer != "d" || s[3].Peer != "c" || gs[2].Version != "120" || gs[2].Partial {
		t.Fatalf("%+v", s)
	}
	for _, x := range gs[0].Sources { // jeder PC behält seine eigene ID
		if x.Peer == "a" && x.Game != "f1" || x.Peer == "b" && x.Game != "f2" {
			t.Fatalf("%+v", x)
		}
	}
	// gleichwertige PCs werden auf die Empfänger verteilt
	first := map[string]int{}
	for i := range 40 {
		g := mergeGames(string(rune('A'+i)), []offer{o("a", LSteam, "s", "x", "1", false), o("b", LSteam, "s", "x", "1", false)})
		first[g[0].Sources[0].Peer]++
	}
	if first["a"] < 8 || first["b"] < 8 {
		t.Fatalf("ungleich verteilt: %v", first)
	}
}
