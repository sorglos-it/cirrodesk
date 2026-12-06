# Sicherung und Rücksicherung in der Oberfläche (A22) – Entwurf

Stand 06.12.2026, `main` = `e53ffbac`. Grundlage: `docs/sicherung-und-weg-zurueck.md` (gemessen),
`docs/recovery-modus.md` Zeile 18 (Backup später mit DEK-Schlüssel), Entscheidung A23 vom
20.11.2026 (Protokoll des Kernentwurfs). Rangfolge: Stabilität vor Sicherheit vor Leistung.

## 1. Was heute fehlt

Sichern geht nur per Befehl und nur stückweise (`cd-controller backup`: `state.db`;
`cd-api backup`: SQLite; `cd-db backup`: MariaDB, auf keinem Knoten installiert, S9). Die
App-Datenordner sichert nur `tools/sicherung.sh` von außen per ssh. Zurückspielen kann nur
`cd-db restore`; `tools/sicherung-zurueck` legt Benutzer und leere Datenordner an. In der
Oberfläche gibt es beides nicht.

## 2. Wer sichert was, wohin

**Jeder Rechner sichert sich selbst**, im Hintergrund, nicht über ssh und nicht durch den Browser:

| Wer | was | Datei im Sicherungsordner |
|---|---|---|
| Controller jedes Knotens | eigene `state.db` (`state.Backup`) | `state.cdb` |
| derselbe | jeden App-Datenordner `/var/lib/cd/apps/<app>/` (`tar --numeric-owner`, als root bei laufendem Dienst) | `app-<app>.cdb` je App |
| Controller mit Rolle `db` | MariaDB: `dbcli.Backup` im Prozess (mariabackup `--backup --galera-info` + `--prepare` in einen lokalen Zwischenordner, dann eingepackt, Zwischenordner gelöscht) | `mariadb.cdb` |
| API mit SQLite | eigene Datenbank (`dbopen.Backup`) | `api.cdb` |

**Ziel:** fester Ordner `/var/backups/cd/controller/` bzw. `/var/backups/cd/api/`, darunter je Lauf
ein neuer Ordner mit Zeitstempel (`2026-12-06T1210Z`), nie ein vorhandener. Der Browser nennt
**keinen Pfad**: ein root-Prozess schreibt nur dorthin. Ein NAS oder eine USB-Platte wird dort
eingehängt (Anleitung). Liegt das Ziel auf demselben Gerät wie `/var/lib/cd` (`st_dev`), sagt jede
Liste das als Warnung (gemessen: zwei Ordner auf einer Platte sind keine Trennung, Abschnitt 9).
**Aufbewahrung:** die sieben neuesten vollständigen Läufe; ein älterer wird erst gelöscht, wenn ein
neuer vollständig und geprüft ist. Fest, nicht einstellbar.

**Zeitplan:** derselbe Code als `cd-controller sicherung` / `cd-api sicherung`; nachts per
systemd-Timer aus ulh (Folgeauftrag an cd-ulh). Er läuft auch, wenn API oder Oberfläche weg sind.

## 3. Mit welchem Schlüssel

Jede `.cdb`-Datei: AES-256-CTR, dann HMAC-SHA256 über Kopf und Geheimtext (Encrypt-then-MAC),
beides aus der Standardbibliothek; Schlüssel per `crypto/hkdf` aus dem **dbKey dieses Rechners**
(API: Schlüssel ihrer SQLite), Info `cd/backup/v1/enc` und `…/mac`, IV je Datei zufällig. Kein
eigenes Blockformat, nur Kopf (Magie, Fassung, Teil, IV) + Strom + 32 Byte Marke am Ende.
Zurückgelesen wird in einen frischen Zwischenordner; erst wenn die Marke am Ende stimmt, kommt er an
seinen Platz, sonst wird er gelöscht.

Warum der dbKey: er öffnet `state.db` und die App-Ordner ohnehin; mit A23 (1) kommt er über die
alte `controller.json` zurück (`kept_key`). Ein zweiter Schlüssel wäre ein zweiter, getrennt
verlierbarer (Stabilität). Der Recovery-Modus (Welle 2) ersetzt nur die Ableitung (DEK statt
dbKey), eine Stelle. **Kein Schlüssel verlässt den Rechner**, auch nicht in die Oberfläche: sonst
sähe die API die dbKeys aller Knoten. Die Liste zeigt stattdessen eine **Schlüsselkennung**
(HKDF, Info `cd/backup/v1/id`, 8 Byte hex), mit der der Admin prüft, ob sein verwahrter Schlüssel
zu dieser Sicherung passt. Jeder Lauf schreibt `inhalt.json` (Teile, Größen, Kennung, Fassung; keine
Geheimnisse) und `LIESMICH.txt` mit den Befehlen für den Weg zurück.

Schließt nebenbei eine Lücke: `app-daten.tar` lag bei `tools/sicherung.sh` zuerst im Klartext, und
die Aria-Systemtabellen einer mariabackup-Kopie (Kennwort-Hashes) sind nicht `innodb`-verschlüsselt
(nicht gemessen) – hier geht nichts unverschlüsselt aufs Ziel.

## 4. Wer darf

Neue Kern-App **`cd.backup`** („Sicherung“, eigenes Fenster: das sucht ein DSM-Nutzer). Alle
Aktionen nur Rolle `admin`.

| Aktion | Art | Aufgabe | kritisch |
|---|---|---|---|
| `cd.backup/controller/backup` | `call`, startet und antwortet sofort `{folder}` | Root-Aufgabe je Knoten | nein |
| `cd.backup/controller/list` | `call`: Läufe, laufender Auftrag, Warnungen, Kennung | Root-Aufgabe | nein |
| `cd.backup/controller/restore-app` | `call`, Parameter `folder` (nur Zeitstempel-Grammatik), `app`; startet | Root-Aufgabe | **ja**, immer |
| `cd.backup/api/backup`, `cd.backup/api/list` | `call` | keine | nein |

Root-Aufgabe heißt `MayRoot` auf diesem Knoten und eine signierte Aufgabe; „kritisch“ heißt die
vorhandene Nachbestätigung (Passkey/TOTP). Je Rechner höchstens ein Auftrag zur Zeit; ein zweiter
bekommt einen Fehler. Sichern und Zurückholen laufen im Controller weiter, auch wenn der Browser zu
ist; die Liste zeigt `läuft / ok / Fehler` mit Meldung.

`restore-app` holt die Daten **einer App** zurück, die auf diesem Knoten installiert und
**deaktiviert** ist (sonst Ablehnung mit Satz): MAC prüfen, in einen Zwischenordner *im*
Datenordner auspacken (gleiche fscrypt-Richtlinie), alten Inhalt beiseite, neuen hinein, alten erst
nach Erfolg löschen. Mehr Rücksicherung gibt es in der Oberfläche nicht (Abschnitt 5).

**Vertragsänderung (Koordinator):** `shared/core` (App `cd.backup`, fünf Aktionen,
`RestoreAppParams`, `BackupList`/`BackupStarted` als Ergebnisse, `Critical` für `restore-app`),
`shared/README.md` (Kern-Apps), `shared/testdata` (Beispiele), Web `contracts/core.js`. Neue Parser:
`inhalt.json` und der `.cdb`-Kopf, je mit Fuzz-Test.

## 5. Rücksicherung ohne laufende Anlage

Die Oberfläche braucht API, Datenbank und Anmeldung – wer die Maschine verloren hat, hat sie nicht.
Darum geht der ganze Weg zurück **auf der Befehlszeile des Rechners**, und die Oberfläche zeigt zu
jedem Lauf nur die Befehle:

1. Neue Maschine, die alte `/etc/cd/controller.json` (und `api.json`) aus der Verwahrung **vor** der
   Installation hinlegen; ulh behält den dbKey (A23 (1)).
2. Sicherungsordner nach `/var/backups/cd/…` kopieren.
3. Controller gestoppt: `cd-controller restore <ordner>` prüft alle Marken, legt `state.db` an ihren
   Pfad, legt je App Benutzer und Datenordner mit `runtime.EnsureUser`/`EnsureData` an (der
   ausdrückliche Schritt aus A23 (2), dieselben Funktionen wie `tools/sicherung-zurueck`) und packt
   die Daten hinein. Auf einem Datenbankknoten (MariaDB gestoppt, Datenordner leer) danach
   `dbcli.Restore` aus `mariadb.cdb`. SQLite: `cd-api restore <ordner>`, API gestoppt.
4. Controller starten; `node.Restore` fährt die Apps hoch wie nach jedem Neustart.

Ob Controller oder MariaDB laufen, prüft der Befehl und bricht ab (SQLite-Sperre, nicht leerer
Datenordner) – kein Überschreiben eines lebenden Knotens.

## 6. Nicht in diesem Paket

Schlüssel-Ausgabe in der Oberfläche (siehe 3); Ziel-Pfad oder Aufbewahrung einstellbar;
Sicherung zu Cloud-Zielen; `/etc/cd`, TLS und `/etc/mysql` (bleiben bei `tools/sicherung.sh` und der
Verwahrung der Schlüssel); systemd-Timer und Anlegen von `/var/backups/cd/{controller,api}`
(cd-ulh); `cd-db` auf die Knoten (S9, cd-dbknoten – A22 braucht das Programm nicht, der Controller
ruft `dbcli` im Prozess).

## 7. Offen für die Freigabe

1. Neue Kern-App `cd.backup` statt eines Reiters in `cd.users`.
2. CTR + HMAC aus der Standardbibliothek (Encrypt-then-MAC) statt eines eigenen GCM-Blockformats;
   kein Fremdmodul.
3. Fester Zielpfad, feste Aufbewahrung (7).
4. Ordner: `apps/server-controller/`, `apps/server-api/` (backup/restore, Aktionen), `apps/web/`
   (neues Fenster `apps/backup.js`, Tests mit Port 8151), `shared/` nur wie in 4.
