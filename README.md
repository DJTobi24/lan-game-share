<div align="center">

<img src="src/web/icon.png" width="96" alt="">

# LAN Game Share

**Installierte Spiele im lokalen Netzwerk von PC zu PC übertragen**

[![Bauen und testen](https://github.com/DJTobi24/lan-game-share/actions/workflows/build.yml/badge.svg)](https://github.com/DJTobi24/lan-game-share/actions/workflows/build.yml)
[![Version](https://img.shields.io/github/v/release/DJTobi24/lan-game-share?label=Version)](https://github.com/DJTobi24/lan-game-share/releases/latest)
[![Lizenz: MIT](https://img.shields.io/badge/Lizenz-MIT-blue)](LICENSE)

### [Download für Windows](https://github.com/DJTobi24/lan-game-share/releases/latest/download/LAN-Game-Share.exe)

Windows 10/11, 64 Bit, keine Installation erforderlich

![Spieleliste und laufende Übertragungen](docs/spiele-holen.png)

</div>

LAN Game Share überträgt installierte Spiele direkt zwischen Windows-PCs, ohne erneuten Download aus dem Internet. Das Programm erkennt die Bibliotheken gängiger Launcher, findet andere PCs im Netzwerk automatisch und kopiert freigegebene Spiele in die gewählte Bibliothek.

> [!IMPORTANT]
> Es werden ausschließlich Spieldateien übertragen. Zum Spielen ist eine eigene Lizenz erforderlich.

> [!NOTE]
> LAN Game Share befindet sich in einem frühen Entwicklungsstadium. Die Übernahme kopierter Spiele wurde noch nicht mit allen Launchern getestet. Fehler bitte als [Issue](https://github.com/DJTobi24/lan-game-share/issues) melden.

## Funktionen

- Automatische Erkennung anderer PCs, alternativ Verbindung per IP-Adresse
- Erkennung installierter Spiele aus zehn Launchern, weitere Ordner manuell hinzufügbar
- Freigabe pro Spiel, optionaler PIN-Schutz
- Anzeige bereits installierter, kopierter und unvollständiger Spiele
- Aktualisierung veralteter Spiele über andere PCs im Netzwerk
- Fortsetzen unterbrochener Übertragungen
- SHA-256-Prüfung aller übertragenen Daten
- Hintergrundbetrieb mit Symbol im Infobereich, Benachrichtigungen und optionalem Autostart
- Integrierte Updates

## Schnellstart

1. [LAN-Game-Share.exe](https://github.com/DJTobi24/lan-game-share/releases/latest/download/LAN-Game-Share.exe) herunterladen und auf beiden PCs starten.
2. Windows-SmartScreen über **Weitere Informationen > Trotzdem ausführen** bestätigen. Die Datei ist nicht signiert.
3. Den Netzwerkzugriff in der Windows-Firewall für private und öffentliche Netzwerke zulassen.

**Spiele freigeben:** Unter **Freigaben** die gewünschten Spiele aktivieren. Eine PIN kann unter **Einstellungen** festgelegt werden.

**Spiele übertragen:** Unter **Spiele** werden die Spiele aller PCs im Netzwerk angezeigt, wahlweise auch einzeln je PC. Beim gewünschten Spiel auf **Holen** klicken und den Zielordner bestätigen. Nach Abschluss werden die erforderlichen Schritte für den jeweiligen Launcher angezeigt.

| Freigaben | Zielordner |
| --- | --- |
| ![Freigaben verwalten](docs/spiele-teilen.png) | ![Zielordner auswählen](docs/ziel-waehlen.png) |

Nach dem Schließen des Fensters läuft das Programm im Infobereich der Taskleiste weiter. Zum Beenden das Symbol mit der rechten Maustaste anklicken und **Beenden** wählen.

## Spiele aktualisieren

Besitzt ein anderer PC eine neuere Version eines installierten Spiels, wird in der Spieleliste **Aktualisieren** angezeigt. Verfügbar für Steam, Epic Games, EA App, Battle.net und GOG Galaxy, sofern der Launcher eine vergleichbare Versionsangabe bereitstellt. Auf beiden PCs ist Version 0.1.3 oder neuer erforderlich.

- Übertragen werden nur neue und geänderte Dateien.
- Der Austausch beginnt erst nach vollständiger Übertragung und Prüfung. Bei einem Fehler wird die vorherige Version wiederhergestellt.
- Spielstände und Einstellungen im Spielordner werden anhand üblicher Datei- und Ordnernamen erkannt und nicht ersetzt. Zusätzliche Dateien bleiben erhalten, veränderte Spieldateien (Mods) werden ersetzt.
- Das Spiel sowie Steam oder der Epic Games Launcher müssen während der Aktualisierung geschlossen sein.

## Unterstützte Launcher

| Launcher | Erkennung | Einbindung nach der Übertragung |
| --- | --- | --- |
| Steam | Automatisch | Automatisch |
| Epic Games | Automatisch | Automatisch |
| EA App / Origin | Automatisch | Manuell im Launcher |
| Ubisoft Connect | Automatisch | Manuell im Launcher |
| Battle.net | Automatisch | Manuell im Launcher |
| GOG Galaxy | Automatisch | Manuell im Launcher |
| Rockstar Games | Automatisch | Manuell im Launcher |
| Riot Games | Automatisch | Manuell im Launcher |
| Amazon Games | Automatisch | Manuell im Launcher |
| itch.io | Automatisch | Manuell im Launcher |
| Ohne Launcher | Ordner hinzufügen | Nicht erforderlich |
| Xbox / Microsoft Store | Nicht unterstützt | Zugriff durch Windows gesperrt |

Nach der Übertragung wird eine Dateiüberprüfung im Launcher empfohlen. Fehlende Dateien werden dabei nachgeladen.

## Fehlerbehebung

<details>
<summary><b>PCs werden nicht gefunden</b></summary>

1. Sicherstellen, dass sich beide PCs im selben Netzwerk befinden und das Programm auf beiden läuft.
2. Auf beiden PCs unter **Einstellungen > Firewall** auf **Freigeben** klicken.
3. Den PC über **PC hinzufügen** manuell verbinden. Die IP-Adresse wird auf dem anderen PC oben rechts im Programm angezeigt.

Gäste-WLANs unterbinden häufig die Kommunikation zwischen Geräten.
</details>

<details>
<summary><b>Spiel erscheint nicht in Steam oder Epic Games</b></summary>

Den Launcher vollständig beenden, auch im Infobereich, und neu starten. Anschließend die Dateien überprüfen.
</details>

<details>
<summary><b>„Keine Schreibrechte im Zielordner“</b></summary>

Einen anderen Zielordner wählen oder das Programm als Administrator ausführen.
</details>

<details>
<summary><b>„Ordner existiert bereits“</b></summary>

Im Ziel befindet sich bereits ein gleichnamiger Ordner, beispielsweise aus einer früheren Installation. Den Ordner umbenennen, verschieben oder löschen und die Übertragung erneut starten.
</details>

<details>
<summary><b>„Dateien beim Absender in Benutzung“</b></summary>

Das Spiel ist auf dem anderen PC geöffnet oder wird aktualisiert. Das Spiel dort schließen und die Übertragung mit **Fortsetzen** wieder aufnehmen.
</details>

<details>
<summary><b>Niedrige Übertragungsgeschwindigkeit</b></summary>

Eine kabelgebundene Verbindung verwenden. Gigabit-Ethernet erreicht etwa 110 bis 120 MB/s, 100 GB benötigen damit rund 15 Minuten. Die Geschwindigkeit der Festplatten kann zusätzlich begrenzen.
</details>

<details>
<summary><b>Spiel wird nicht erkannt</b></summary>

Den Spielordner unter **Freigaben > Ordner hinzufügen** manuell angeben und das Spiel mit Name und Launcher als [Issue](https://github.com/DJTobi24/lan-game-share/issues) melden.
</details>

## Sicherheit und Datenschutz

| Eigenschaft | Quellcode |
| --- | --- |
| Übertragung von Spielen nur im lokalen Netzwerk, keine Telemetrie | [`peers.go`](src/peers.go) |
| Internetzugriff nur für Updates über GitHub, automatische Suche abschaltbar | [`update.go`](src/update.go) |
| Andere PCs haben nur Lesezugriff auf freigegebene Spiele | [`server.go`](src/server.go) |
| Empfangene Dateien werden nur innerhalb des Spielordners gespeichert | [`files.go`](src/files.go), [`download.go`](src/download.go) |
| Kein Auslesen von Passwörtern, keine Weitergabe der Steam-Konto-ID | [`steam.go`](src/steam.go) |
| Installierte Spiele werden nur nach Bestätigung aktualisiert | [`gameupdate.go`](src/gameupdate.go) |
| Administratorrechte nur für die Firewall-Freigabe | [`platform_windows.go`](src/platform_windows.go) |

**Einschränkungen**

- Übertragene Spiele werden nicht auf Schadsoftware geprüft. Spiele nur von vertrauenswürdigen Personen beziehen.
- Die Übertragung ist nicht verschlüsselt. Die PIN schützt vor unbefugtem Zugriff, nicht vor dem Mitlesen des Netzwerkverkehrs.

### Download verifizieren

Alle [Releases](https://github.com/DJTobi24/lan-game-share/releases) werden durch GitHub Actions aus diesem Quellcode erstellt und mit einem Herkunftsnachweis versehen.

```powershell
# Prüfsumme mit SHA256SUMS.txt aus dem Release vergleichen
Get-FileHash LAN-Game-Share.exe

# Herkunftsnachweis prüfen (GitHub CLI erforderlich)
gh attestation verify LAN-Game-Share.exe --repo DJTobi24/lan-game-share
```

Der Build ist reproduzierbar: Derselbe Quellcode ergibt mit der in [`go.mod`](go.mod) angegebenen Go-Version dieselbe Prüfsumme.

## Entwicklung

Voraussetzung ist [Go](https://go.dev/dl/). Build unter Linux oder WSL:

```sh
git clone https://github.com/DJTobi24/lan-game-share.git
cd lan-game-share
go test ./...
./build.sh        # erzeugt dist/LAN-Game-Share.exe
```

| Ordner | Inhalt |
| --- | --- |
| [`src`](src) | Quellcode und Tests |
| [`src/web`](src/web) | Benutzeroberfläche und Schriften |
| [`icon`](icon) | Programmsymbol |
| [`docs`](docs) | Bildschirmfotos |

<details>
<summary><b>Technische Details</b></summary>

- Port 47810: TCP für Übertragungen, UDP für die Suche
- Port 47811: Benutzeroberfläche, nur lokal erreichbar (127.0.0.1)
- Übertragung in Blöcken von 32 MB mit jeweils eigener SHA-256-Prüfsumme
- Einstellungen und Protokoll: `%AppData%\LanGameShare`
</details>

## Mitwirken

Fehlerberichte und Vorschläge werden als [Issue](https://github.com/DJTobi24/lan-game-share/issues) entgegengenommen. Fehlerberichte sollten Launcher, Spiel und den genauen Wortlaut der Meldung enthalten.

## Lizenz

Entwickelt von [DJTobi24](https://github.com/DJTobi24). Veröffentlicht unter der [MIT-Lizenz](LICENSE). Die Schriften VT323 und Press Start 2P stehen unter der SIL Open Font License, siehe [`src/web/fonts`](src/web/fonts).

LAN Game Share ist ein unabhängiges Projekt und steht in keiner Verbindung zu den genannten Unternehmen. Alle Marken gehören ihren jeweiligen Inhabern.
