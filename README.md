# LAN Game Share

Kopiert installierte Spiele im lokalen Netz von PC zu PC, damit sie auf der LAN-Party nicht jeder neu herunterladen muss.
Kopiert werden nur Spieldateien. Zum Spielen braucht jeder das Spiel im eigenen Account.

## Benutzen

1. `LAN-Game-Share.exe` auf beiden PCs starten. Windows warnt beim ersten Start, weil die Datei nicht signiert ist: **Weitere Informationen > Trotzdem ausführen**.
2. Wenn die Firewall fragt, private **und** öffentliche Netzwerke erlauben. Alternativ: **Einstellungen > Firewall freigeben**.
3. Wer Spiele hat: **Meine Spiele teilen** und die Spiele einschalten. Eine PIN gibt es unter **Einstellungen**.
4. Wer Spiele will: **Spiele holen**, PC auswählen, **Holen** klicken.
5. Danach die angezeigten Schritte im Launcher ausführen (neu starten, Dateien überprüfen).

Das Programm läuft weiter, wenn das Fenster zu ist. Ein erneuter Start öffnet das Fenster wieder, **Beenden** schließt das Programm ganz.
Findet ihr euch nicht, hilft **PC per IP hinzufügen**.

## Launcher

| Launcher | Erkennen | Nach dem Kopieren |
| --- | --- | --- |
| Steam | ja | wird automatisch eingetragen |
| Epic Games | ja | wird automatisch eingetragen |
| GOG, Ubisoft Connect, EA App/Origin, Battle.net, Riot, Rockstar, Amazon Games, itch.io | ja | im Launcher auf den Ordner zeigen, das Programm nennt die Schritte |
| Spiele ohne Launcher | Ordner von Hand hinzufügen | fertig |
| Xbox / Microsoft Store | nein | Windows sperrt und verschlüsselt diese Dateien |

## Ist das sicher?

Du musst uns nicht glauben, du kannst nachsehen:

- **Kein Internet:** Das Programm spricht nur mit PCs im lokalen Netz. Es gibt keine Telemetrie, keine Werbung und keine automatischen Updates.
- **Nur Freigegebenes:** Andere sehen nur Spiele, die du einschaltest. Sie können bei dir nur lesen, nie schreiben (`server.go`).
- **Schreiben nur im Zielordner:** Empfangene Dateien können den Spielordner nicht verlassen (`files.go`, `download.go`).
- **Keine Konten:** Passwörter und Logins werden nicht gelesen. Beim Steam-Eintrag wird die Konto-ID des Absenders entfernt (`steam.go`).
- **Adminrechte** braucht nur der Knopf für die Firewall-Freigabe (`platform_windows.go`).

Was das Programm nicht leisten kann: Es prüft nicht, ob ein Spiel auf dem PC des Absenders sauber ist. Hol nur Spiele von Leuten, denen du vertraust, und lass den Launcher die Dateien danach überprüfen.

### Die exe selbst prüfen

Die exe unter **Releases** baut GitHub öffentlich aus diesem Quellcode. Der Bau ist reproduzierbar: Mit derselben Go-Version (steht in `go.mod`) ergibt `./build.sh` dieselbe SHA-256-Prüfsumme wie in `SHA256SUMS.txt`.

Unter Windows zeigt `Get-FileHash LAN-Game-Share.exe` in der PowerShell die Prüfsumme deiner Datei. Mit der GitHub CLI geht auch `gh attestation verify LAN-Game-Share.exe --repo DJTobi24/lan-game-share`.

## Technik

- Port 47810 TCP (Übertragung) und UDP (Suche), Oberfläche nur auf 127.0.0.1:47811.
- Dateien werden in 32-MB-Blöcken mit SHA-256 geprüft. Abgebrochene Übertragungen lassen sich fortsetzen.
- Vorhandene Ordner werden nie überschrieben.
- Die Übertragung ist unverschlüsselt. Die PIN hält Mitspieler ab, aber niemanden, der das Netz mitschneidet.
- Einstellungen und Protokoll: `%AppData%\LanGameShare`.
- Schriften: VT323 und Press Start 2P, beide unter der SIL Open Font License (Texte in `web/fonts`).

Bauen: `./build.sh`, testen: `go test ./...`

## Lizenz

MIT, siehe `LICENSE`. Die Schriften in `web/fonts` stehen unter der SIL Open Font License.
