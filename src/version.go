package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Installierte Version eines Spiels, soweit der Launcher sie lesbar ablegt.
// Bei EA, GOG und Battle.net steht sie im Spielordner und wird beim Kopieren mit übertragen.

var eaVersion = regexp.MustCompile(`<gameVersion\s[^>]*?version="([^"]{1,64})"`)

func gameVersion(g *Game) string {
	switch g.Launcher {
	case LSteam:
		if v := g.Steam.Str("buildid"); v != "0" {
			return v
		}
	case LEpic:
		var it struct{ AppVersionString string }
		json.Unmarshal(g.Epic, &it)
		return it.AppVersionString
	case LGOG:
		var in struct {
			BuildID string `json:"buildId"`
		}
		if checkName(g.Key) == nil {
			json.Unmarshal(readSmall(filepath.Join(g.Dir, "goggame-"+g.Key+".info")), &in)
		}
		return in.BuildID
	case LEA:
		if m := eaVersion.FindSubmatch(readSmall(filepath.Join(g.Dir, "__Installer", "installerdata.xml"))); m != nil {
			return string(m[1])
		}
	case LBnet:
		return buildInfoVersion(string(readSmall(filepath.Join(g.Dir, ".build.info"))))
	}
	return ""
}

func readSmall(p string) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 4<<20))
	return b
}

// buildInfoVersion liest die aktive Version aus Blizzards .build.info: Tabelle mit "|", Kopfzeile "Name!TYP:Länge".
func buildInfoVersion(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r", ""), "\n")
	active, version := -1, -1
	for i, c := range strings.Split(lines[0], "|") {
		switch n, _, _ := strings.Cut(c, "!"); n {
		case "Active":
			active = i
		case "Version":
			version = i
		}
	}
	out := ""
	for _, l := range lines[1:] {
		c := strings.Split(l, "|")
		if active < 0 || version < 0 || len(c) <= max(active, version) || c[active] != "1" {
			continue
		}
		if out != "" && out != c[version] {
			return "" // mehrere Produkte im selben Ordner
		}
		out = c[version]
	}
	return out
}

var (
	verToken  = regexp.MustCompile(`[0-9]+|[^0-9]+`)
	dottedVer = regexp.MustCompile(`^[vV]?([0-9]+(?:\.[0-9]+)+)`)
)

func cmpNumber(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// cmpVersion vergleicht zwei Versionen. ok ist false, wenn sich keine Reihenfolge ableiten lässt.
func cmpVersion(a, b string) (c int, ok bool) {
	if a == "" || b == "" {
		return 0, false
	}
	if a == b {
		return 0, true
	}
	// Gleicher Aufbau, nur andere Zahlen, z. B. "++Spiel+Release-1.2-CL-345"
	x, y := verToken.FindAllString(a, -1), verToken.FindAllString(b, -1)
	if len(x) == len(y) {
		same := true
		for i := range x {
			dx, dy := x[i][0] >= '0' && x[i][0] <= '9', y[i][0] >= '0' && y[i][0] <= '9'
			if dx != dy || !dx && x[i] != y[i] {
				same = false
				break
			}
			if dx && c == 0 {
				c = cmpNumber(x[i], y[i])
			}
		}
		if same {
			return c, true
		}
	}
	// Sonst zählt der Anfang, z. B. "1.0.4" und "1.0.5-hotfix"
	m, n := dottedVer.FindStringSubmatch(a), dottedVer.FindStringSubmatch(b)
	if m == nil || n == nil {
		return 0, false
	}
	p, q := strings.Split(m[1], "."), strings.Split(n[1], ".")
	for i := range min(len(p), len(q)) {
		if c := cmpNumber(p[i], q[i]); c != 0 {
			return c, true
		}
	}
	return len(p) - len(q), len(p) != len(q)
}
