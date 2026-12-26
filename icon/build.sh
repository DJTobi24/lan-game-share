#!/bin/sh
# Erzeugt die Icons und src/rsrc_windows_amd64.syso. Go baut diese Datei von selbst in die exe ein.
set -e
cd "$(dirname "$0")/.."
go run icon/gen.go
cp icon/256.png src/web/icon.png
go run github.com/tc-hib/go-winres@v0.3.3 make --in icon/winres.json --out src/rsrc --arch amd64
