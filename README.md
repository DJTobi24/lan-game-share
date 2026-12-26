<div align="center">

<img src="src/web/icon.png" width="96" alt="">

# LAN Game Share

**Installierte Spiele auf der LAN-Party von PC zu PC kopieren, statt sie neu herunterzuladen.**

[![Bauen und testen](https://github.com/DJTobi24/lan-game-share/actions/workflows/build.yml/badge.svg)](https://github.com/DJTobi24/lan-game-share/actions/workflows/build.yml)
[![Version](https://img.shields.io/github/v/release/DJTobi24/lan-game-share?label=Version)](https://github.com/DJTobi24/lan-game-share/releases/latest)
[![Lizenz: MIT](https://img.shields.io/badge/Lizenz-MIT-blue)](LICENSE)

### [Für Windows herunterladen](https://github.com/DJTobi24/lan-game-share/releases/latest/download/LAN-Game-Share.exe)

Eine einzelne Datei, keine Installation

![Spiele von einem anderen PC holen](docs/spiele-holen.png)

</div>

Einer hat das Spiel schon, die anderen wollen mitspielen, und das Internet ist zu langsam. LAN Game Share findet die PCs im Netzwerk, zeigt die freigegebenen Spiele an und kopiert sie direkt in deine Bibliothek. Das klappt auch bei Spielen, die nicht von Steam kommen.

> [!IMPORTANT]
> Kopiert werden nur Spieldateien. Zum Spielen braucht jeder das Spiel im eigenen Account.

> [!NOTE]
> Version 0.1.2 ist eine frühe Version. Getestet ist sie bisher mit automatischen Tests, auch unter Windows, aber noch nicht mit echten Launchern. Probiert sie vor der Party mit einem kleinen Spiel aus und [meldet Probleme](https://github.com/DJTobi24/lan-game-share/issues).

## Was es kann

- **Automatische Suche** nach anderen PCs, alternativ per IP-Adresse
- **Zehn Launcher** werden erkannt, weitere Spielordner lassen sich hinzufügen
- **Freigabe pro Spiel**, optional mit PIN
- **Status in der Liste**: installiert, kopiert oder angefangen
- **Läuft im Hintergrund** mit Symbol neben der Uhr und Benachrichtigungen
- **Fortsetzen** nach Abbrüchen
- **SHA-256-Prüfung** aller übertragenen Daten
- **Kein Überschreiben** vorhandener Spielordner
- **Updates** direkt im Programm

## Loslegen

1. [LAN-Game-Share.exe herunterladen](https://github.com/DJTobi24/lan-game-share/releases/latest/download/LAN-Game-Share.exe) und auf **beiden** PCs starten.
2. Windows warnt beim ersten Start, weil die Datei nicht signiert ist: **Weitere Informationen > Trotzdem ausführen**.
3. Fragt die Firewall, private **und** öffentliche Netzwerke erlauben.

**Spiele teilen:** Unter **Freigaben** die gewünschten Spiele einschalten. Eine PIN lässt sich unter **Einstellungen** festlegen.

**Spiele holen:** Unter **Spiele** den PC auswählen, auf **Holen** klicken und die Bibliothek wählen. Danach zeigt das Programm die letzten Schritte für den jeweiligen Launcher an.

| Freigeben | Ziel wählen |
| --- | --- |
| ![Eigene Spiele freigeben](docs/spiele-teilen.png) | ![Zielordner auswählen](docs/ziel-waehlen.png) |

Das Programm läuft weiter, wenn du das Fenster schließt. Du findest es unten rechts neben der Uhr: Ein Klick öffnet das Fenster, ein Rechtsklick zeigt **Beenden**.

## Unterstützte Launcher

| Launcher | Spiele erkennen | Nach dem Kopieren |
| --- | :---: | --- |
| Steam | ✅ | wird automatisch eingetragen |
| Epic Games | ✅ | wird automatisch eingetragen |
| EA App / Origin | ✅ | Ordner im Launcher auswählen |
| Ubisoft Connect | ✅ | Ordner im Launcher auswählen |
| Battle.net | ✅ | Ordner im Launcher auswählen |
| GOG Galaxy | ✅ | Ordner im Launcher auswählen |
| Rockstar Games | ✅ | Ordner im Launcher auswählen |
| Riot Games | ✅ | Ordner im Launcher auswählen |
| Amazon Games | ✅ | Ordner im Launcher auswählen |
| itch.io | ✅ | Ordner im Launcher auswählen |
| Spiele ohne Launcher | von Hand | fertig |
| Xbox / Microsoft Store | ❌ | Windows sperrt diese Dateien |

Lass den Launcher die Dateien nach dem Kopieren einmal überprüfen oder reparieren. Er lädt dann nur nach, was fehlt.

## Hilfe bei Problemen

<details>
<summary><b>Die PCs finden sich nicht</b></summary>

1. Beide PCs müssen im selben Netzwerk sein, und das Programm muss auf beiden laufen.
2. Auf beiden PCs unter **Einstellungen > Firewall** auf **Freigeben** klicken.
3. Hilft das nicht: **PC hinzufügen**. Die IP-Adresse steht auf dem anderen PC oben rechts im Programm.

Gäste-WLANs trennen Geräte oft voneinander. Dann hilft nur ein anderes Netz oder ein Kabel.
</details>

<details>
<summary><b>Steam oder Epic zeigt das Spiel nicht an</b></summary>

Den Launcher komplett beenden, auch im Infobereich neben der Uhr, und neu starten. Danach die Dateien überprüfen lassen.
</details>

<details>
<summary><b>„Keine Schreibrechte im Zielordner“</b></summary>

Einen anderen Ordner wählen oder das Programm per Rechtsklick als Administrator starten.
</details>

<details>
<summary><b>„Ordner existiert bereits“</b></summary>

Im Ziel liegt bereits ein Ordner mit diesem Namen, oft ein Rest einer alten Installation. Das Programm rührt ihn nicht an. Verschiebe ihn oder lösche ihn selbst, wenn du ihn nicht mehr brauchst.
</details>

<details>
<summary><b>„Dateien beim Absender in Benutzung“</b></summary>

Auf dem anderen PC läuft das Spiel gerade oder es wird aktualisiert. Dort das Spiel schließen und auf **Fortsetzen** klicken. Bereits Kopiertes bleibt erhalten.
</details>

<details>
<summary><b>Das Kopieren ist langsam</b></summary>

Nimm ein Netzwerkkabel statt WLAN. Gigabit-LAN schafft höchstens rund 110 bis 120 MB/s, das sind etwa 15 Minuten für 100 GB. Eine alte Festplatte kann zusätzlich bremsen.
</details>

<details>
<summary><b>Mein Spiel fehlt in der Liste</b></summary>

Mit **Ordner hinzufügen** kannst du es sofort teilen. Melde es bitte trotzdem als [Problem](https://github.com/DJTobi24/lan-game-share/issues), mit Namen und Launcher des Spiels.
</details>

## Ist das sicher?

| Eigenschaft | Im Code |
| --- | --- |
| Spiele werden nur im lokalen Netz übertragen, ohne Telemetrie und Werbung | [`peers.go`](src/peers.go) |
| Einzige Internetverbindung: die Frage bei GitHub nach einer neuen Version. Sie ist abschaltbar, installiert wird nur auf Klick | [`update.go`](src/update.go) |
| Andere sehen nur freigegebene Spiele und können bei dir nichts schreiben | [`server.go`](src/server.go) |
| Empfangene Dateien können den Spielordner nicht verlassen | [`files.go`](src/files.go), [`download.go`](src/download.go) |
| Liest keine Passwörter, deine Steam-Konto-ID wird nicht mitgeschickt | [`steam.go`](src/steam.go) |
| Adminrechte braucht nur der Knopf für die Firewall | [`platform_windows.go`](src/platform_windows.go) |

**Grenzen:** Das Programm prüft nicht, ob ein Spiel beim Absender sauber ist. Hol nur Spiele von Leuten, denen du vertraust. Die Übertragung ist nicht verschlüsselt. Die PIN hält Mitspieler ab, aber niemanden, der das Netz mitschneidet.

### Die exe selbst prüfen

GitHub baut die exe unter [Releases](https://github.com/DJTobi24/lan-game-share/releases) öffentlich aus diesem Quellcode. So prüfst du deine Datei in der PowerShell:

```powershell
# Prüfsumme anzeigen und mit SHA256SUMS.txt im Release vergleichen
Get-FileHash LAN-Game-Share.exe

# Herkunft bestätigen (braucht die GitHub CLI)
gh attestation verify LAN-Game-Share.exe --repo DJTobi24/lan-game-share
```

Der Bau ist reproduzierbar: Baust du denselben Stand mit der Go-Version aus [`go.mod`](go.mod), kommt dieselbe Prüfsumme heraus.

## Selbst bauen

Du brauchst [Go](https://go.dev/dl/). Unter Linux oder WSL:

```sh
git clone https://github.com/DJTobi24/lan-game-share.git
cd lan-game-share
go test ./...
./build.sh        # erzeugt dist/LAN-Game-Share.exe
```

| Ordner | Inhalt |
| --- | --- |
| [`src`](src) | Programmcode und Tests |
| [`src/web`](src/web) | Oberfläche und Schriften |
| [`icon`](icon) | Programmsymbol |
| [`docs`](docs) | Bilder für diese Anleitung |

<details>
<summary><b>Technische Details</b></summary>

- Port 47810 TCP für Übertragungen und UDP für die Suche. Die Oberfläche ist nur auf 127.0.0.1:47811 erreichbar.
- Übertragen wird in 32-MB-Blöcken, jeder mit eigener SHA-256-Prüfsumme.
- Einstellungen und Protokoll liegen in `%AppData%\LanGameShare`.
</details>

## Mitmachen

Fehler und Ideen gern als [Issue](https://github.com/DJTobi24/lan-game-share/issues). Bei Fehlern helfen der Launcher, der Name des Spiels und die genaue Meldung.

## Lizenz

[MIT](LICENSE). Die Schriften VT323 und Press Start 2P stehen unter der SIL Open Font License, die Texte liegen in [`src/web/fonts`](src/web/fonts).

LAN Game Share ist ein privates Projekt und steht in keiner Verbindung zu den genannten Launchern oder ihren Herstellern.
