#!/bin/sh
# Baut dist/LAN-Game-Share.exe für Windows (64 Bit).
set -e
cd "$(dirname "$0")"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui" -o dist/LAN-Game-Share.exe ./src
sha256sum dist/LAN-Game-Share.exe
