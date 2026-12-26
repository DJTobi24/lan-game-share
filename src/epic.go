package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type epicItem struct {
	DisplayName          string
	InstallLocation      string
	AppName              string
	MainGameAppName      string
	InstallationGuid     string
	InstallSize          int64
	BIsIncompleteInstall bool `json:"bIsIncompleteInstall"`
	AppCategories        []string
}

func (e *Env) scanEpic() []*Game {
	if e.EpicManifests == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(globEscape(e.EpicManifests), "*.item"))
	var out []*Game
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var it epicItem
		if json.Unmarshal(b, &it) != nil || it.AppName == "" || it.InstallLocation == "" {
			continue
		}
		// DLCs liegen im Ordner des Hauptspiels und werden damit schon mitkopiert.
		if it.MainGameAppName != "" && it.MainGameAppName != it.AppName {
			continue
		}
		g := newGame(LEpic, it.AppName, it.DisplayName, it.InstallLocation)
		g.Size, g.Partial, g.Epic = it.InstallSize, it.BIsIncompleteInstall, b
		out = append(out, g)
	}
	return out
}

var hex32 = regexp.MustCompile(`^[0-9A-Fa-f]{32}$`)

// registerEpic legt die .item-Datei an, damit der Epic Launcher das Spiel als installiert erkennt.
func (e *Env) registerEpic(raw json.RawMessage, appName, dest string) error {
	if e.EpicManifests == "" || !isDir(e.EpicManifests) {
		return errors.New("Epic Games Launcher nicht gefunden")
	}
	name, b, err := epicRecord(raw, appName, dest)
	if err != nil {
		return err
	}
	return writeNew(filepath.Join(e.EpicManifests, name), b)
}

// epicRecord baut aus dem Eintrag des Absenders den für diesen PC.
func epicRecord(raw json.RawMessage, appName, dest string) (name string, b []byte, err error) {
	var m map[string]any
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	if err := d.Decode(&m); err != nil {
		return "", nil, errors.New("Epic-Daten ungültig")
	}
	guid, _ := m["InstallationGuid"].(string)
	if !hex32.MatchString(guid) || m["AppName"] != appName {
		return "", nil, errors.New("Epic-Daten unvollständig")
	}
	m["InstallLocation"] = dest
	m["ManifestLocation"] = filepath.Join(dest, ".egstore")
	m["StagingLocation"] = filepath.Join(dest, ".egstore", "bps")
	m["bIsIncompleteInstall"] = false
	m["bNeedsValidation"] = true // Epic prüft die Dateien dann selbst
	if b, err = json.MarshalIndent(m, "", "\t"); err != nil {
		return "", nil, err
	}
	return strings.ToUpper(guid) + ".item", b, nil
}
