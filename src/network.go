package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Source ist ein PC, der ein Spiel anbietet. Game ist die ID des Spiels auf diesem PC.
type Source struct {
	Peer    string `json:"peer"`
	Name    string `json:"name"`
	Game    string `json:"game"`
	Size    int64  `json:"size"`
	Version string `json:"version"`
	Partial bool   `json:"partial"`
}

// NetGame ist ein Spiel mit allen PCs, die es anbieten. Der beste steht vorn, seine Angaben gelten für das Spiel.
type NetGame struct {
	PeerGame
	Sources []Source `json:"sources"`
}

type peerRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type NetGames struct {
	Games  []NetGame `json:"games"`
	Locked []peerRef `json:"locked"` // PIN fehlt
	Failed []peerRef `json:"failed"` // keine Antwort
}

type offer struct {
	peerRef
	g PeerGame
}

// networkGames fragt alle erreichbaren PCs gleichzeitig ab.
func (a *App) networkGames(ctx context.Context) NetGames {
	a.mu.Lock()
	ps := []peerRef{}
	for _, p := range a.peers {
		if time.Since(p.Seen) < peerTTL || p.Manual {
			ps = append(ps, peerRef{p.ID, p.Name})
		}
	}
	self := a.cfg.ID
	a.mu.Unlock()
	slices.SortFunc(ps, func(x, y peerRef) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.ID, y.ID))
	})

	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	lists, errs := make([][]RemoteGame, len(ps)), make([]error, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = a.peerJSON(ctx, p.ID, "GET", "/v1/games", nil, 16<<20, &lists[i])
		}()
	}
	wg.Wait()

	out := NetGames{Locked: []peerRef{}, Failed: []peerRef{}}
	all, from := []RemoteGame{}, []peerRef{}
	for i, p := range ps {
		var pe *peerError
		switch {
		case errors.As(errs[i], &pe) && pe.Code == http.StatusUnauthorized:
			out.Locked = append(out.Locked, p)
		case errs[i] != nil:
			out.Failed = append(out.Failed, p)
		default:
			for _, g := range lists[i] {
				all, from = append(all, g), append(from, p)
			}
		}
	}
	offers := []offer{}
	for i, g := range a.present(all) {
		offers = append(offers, offer{from[i], g})
	}
	out.Games = mergeGames(self, offers)
	return out
}

// mergeGames fasst gleiche Spiele zusammen und ordnet die PCs: vollständig vor unvollständig, neu vor alt.
// Bei Gleichstand entscheidet eine Zahl, die auf jedem PC anders ausfällt. So holen nicht alle vom selben.
func mergeGames(self string, offers []offer) []NetGame {
	groups := map[string][]offer{}
	for _, o := range offers {
		k := o.g.Launcher + "/" + o.g.ID
		if o.g.Launcher == LFolder {
			k = LFolder + "/" + plainName(o.g.Name) // die ID entsteht dort aus dem Pfad
		}
		groups[k] = append(groups[k], o)
	}
	out := []NetGame{}
	for _, os := range groups {
		// Nicht jede Version ist mit jeder vergleichbar. Darum zählt, wie viele andere PCs eine neuere haben.
		older := map[string]int{}
		for _, x := range os {
			if _, ok := older[x.g.Version]; ok {
				continue
			}
			n := 0
			if x.g.Version == "" {
				n = len(os)
			}
			for _, y := range os {
				if c, ok := cmpVersion(x.g.Version, y.g.Version); ok && c < 0 {
					n++
				}
			}
			older[x.g.Version] = n
		}
		part := func(o offer) int {
			if o.g.Partial {
				return 1
			}
			return 0
		}
		slices.SortStableFunc(os, func(x, y offer) int {
			return cmp.Or(part(x)-part(y), older[x.g.Version]-older[y.g.Version],
				cmp.Compare(gameID(self, x.ID+x.g.ID), gameID(self, y.ID+y.g.ID)))
		})
		n := NetGame{PeerGame: os[0].g}
		for _, o := range os {
			n.Sources = append(n.Sources, Source{o.ID, o.Name, o.g.ID, o.g.Size, o.g.Version, o.g.Partial})
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(x, y NetGame) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.Launcher, y.Launcher), cmp.Compare(x.ID, y.ID))
	})
	return out
}
