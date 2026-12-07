# Ein NAS oder eine USB-Platte als Sicherungsziel einhängen

Jeder Rechner sichert sich selbst in einen **festen** Ordner: `/var/backups/cd/`, darunter
`controller/` und `api/`, je Lauf ein Unterordner mit Zeitstempel (etwa `2026-12-06T121000Z`)
und einer `LIESMICH.txt`. Der Pfad lässt sich nicht einstellen. Wer die Sicherung auf einem
anderen Gerät haben will, hängt dieses Gerät **genau dort** ein.

**Warum das wichtig ist:** Zwei Ordner auf derselben Platte sind keine Trennung. Stirbt die
Platte, sind Anlage und Sicherung weg (`docs/sicherung-und-weg-zurueck.md`, Abschnitt 9). Liegt
`/var/backups/cd` auf demselben Gerät wie `/var/lib/cd`, **warnt** CirroDesk in der Liste der
Sicherungen („gleiche Platte"). Die Liste im Webinterface kommt mit dem Fenster zu A22. Die Befehle
(`cd-controller sicherung`, `cd-api sicherung`) warnen **nicht**; bis dahin prüfst du es selbst (Abschnitt 4).

Alles unten tust du als root auf dem Rechner, den du sichern willst.

## 1. Vorbereiten: leere Ordner auf der Systemplatte entfernen

Ulh legt bei der Installation `/var/backups/cd/controller` auf der Systemplatte an, auf einem
Rechner, dessen API ihre Datenbank selbst hält (SQLite, `cd-all`), auch `/var/backups/cd/api`. Eine
API auf MariaDB hat keinen eigenen Ordner: Ihre Daten sichert `cd-controller sicherung` auf den
Datenbankservern. Hängst du das Gerät darüber ein, sind die Ordner nur **verdeckt**, nicht weg. Fehlt
das NAS später beim Start (`nofail`), landet die Sicherung still dort und füllt die Systemplatte;
nur die Liste warnt. Entferne sie deshalb **vor** dem ersten Einhängen, wenn sie leer sind:

```bash
rmdir /var/backups/cd/controller
rmdir /var/backups/cd/api        # nur, wo es ihn gibt
```

Dann scheitert ein Lauf ohne NAS laut, statt die Systemplatte zu füllen. (`rmdir` weigert sich bei
einem Ordner mit Inhalt; dann sichere ihn erst weg.)

## 2. Das Gerät einhängen

Nimm **eine** der drei Möglichkeiten. In jeder steht `nofail`: Fehlt das Gerät beim Start (NAS
aus, Platte abgezogen), kommt der Rechner trotzdem hoch. Ohne `nofail` bleibt er beim Starten
hängen.

**USB-Platte** (vorher einmal mit `ext4` formatiert; **das löscht die Platte**):

```bash
blkid /dev/sdX1
```

Die `UUID=` aus der Ausgabe kommt in `/etc/fstab`:

```
UUID=<die-uuid>  /var/backups/cd  ext4  defaults,nofail,x-systemd.device-timeout=10  0  2
```

**NFS-Freigabe** (Paket `nfs-common`):

```
nas.example.lan:/volume1/cd-sicherung  /var/backups/cd  nfs  nofail,_netdev,x-systemd.mount-timeout=15  0  0
```

**SMB-Freigabe** (Paket `cifs-utils`; die Zugangsdaten stehen in einer eigenen Datei, nie in
`fstab`):

```bash
install -m 0600 /dev/null /root/.cd-sicherung-smb
printf 'username=<name>\npassword=<passwort>\n' > /root/.cd-sicherung-smb
```

```
//nas.example.lan/cd-sicherung  /var/backups/cd  cifs  credentials=/root/.cd-sicherung-smb,uid=0,gid=0,file_mode=0600,dir_mode=0750,nofail,_netdev  0  0
```

Dann einhängen und prüfen:

```bash
systemctl daemon-reload
mount /var/backups/cd
findmnt /var/backups/cd
```

`findmnt` muss das Gerät nennen, nicht `/dev/...` der Systemplatte.

## 3. Die Unterordner auf dem neuen Gerät anlegen

Die Ordner, die ulh angelegt hat, liegen unter dem Einhängepunkt und sind jetzt verdeckt. Auf dem
**neuen** Gerät fehlen sie, und ohne sie wird `cd.backup` nicht angeboten, und `sicherung` meldet
„Der Sicherungsordner … fehlt":

```bash
install -d -m 0700 /var/backups/cd/controller
install -d -m 0700 -o <cd-api-Benutzer> /var/backups/cd/api
```

(Die zweite Zeile nur auf einem Rechner, dessen API SQLite hat. `<cd-api-Benutzer>` ist auf cd-all
heute root: `cd-api` läuft dort ohne `User=`, U35 in `docs/was-fehlt.md`.) **Rechte:** CirroDesk
prüft den Besitzer des Ordners nicht und lehnt keinen Modus ab. Neuere Fassungen melden
Schreibrecht für Gruppe oder andere (Maske `0o022`) in einer Logzeile und mit einem Satz in der
Meldung jedes Laufs; gesichert wird trotzdem. CirroDesk legt darin als der Benutzer des Dienstes an
(Lauf-Ordner `0700`, Dateien `0600`). Darum gilt:
Der Benutzer jedes Dienstes braucht Schreibrecht auf **seinem** Unterordner und mindestens `x` auf
`/var/backups/cd` selbst, sonst kommt er nicht bis dorthin. Sonst darf **niemand** Schreibrecht
haben; empfohlen ist `0700` je Unterordner und `0755` für `/var/backups/cd`.

- **root** muss in `/var/backups/cd` schreiben können; die Sicherung schreibt als root.
- Der Benutzer von `cd-api` braucht Schreibrecht auf `api/`. Auf einer NFS-Freigabe heißt das:
  Exportiere mit `root_squash` und bilde root über `anonuid=` und `anongid=` auf einen **eigenen
  Benutzer** ab, dem der Exportordner auf dem NAS gehört. Die Dateien sind ohnehin verschlüsselt,
  und `no_root_squash` gäbe dem Rechner root auf dem NAS. Nimm `no_root_squash` nur als
  Notlösung. Auf SMB setze `uid=` und `gid=` dieses Benutzers statt `0`.
- Die Dienste öffnen den Ordner beim Start. Wer das Gerät **danach** einhängt, startet sie neu; bis
dahin lehnen Sicherung und Liste mit „Der Sicherungsordner wurde nach dem Start eingehängt oder
ersetzt. Bitte den Dienst neu starten." ab, statt in den verdeckten Ordner auf der Systemplatte zu schreiben:

```bash
systemctl restart cd-controller
systemctl restart cd-api
```

Teste es einmal, bevor du dich darauf verlässt:

```bash
cd-controller sicherung
```

Bei einem Rechner, dessen API SQLite hat, zusätzlich `cd-api sicherung`. Danach liegt unter
`/var/backups/cd/controller/` (bzw. `api/`) ein neuer Ordner mit `LIESMICH.txt`.

## 4. Prüfen, dass die Warnung weg ist

Die Warnung „gleiche Platte" verschwindet, wenn `/var/backups/cd` auf einem **anderen Gerät** als
`/var/lib/cd` liegt. Du kannst es selbst nachsehen:

```bash
findmnt -no SOURCE /var/lib/cd /var/backups/cd
```

Zwei **verschiedene** Zeilen heißen: getrennt. Zwei gleiche heißen: nicht eingehängt, und die
Sicherung liegt auf der Systemplatte.

## 5. Der Schlüssel liegt NICHT in der Sicherung

Die Dateien sind verschlüsselt und öffnen sich **nur** mit dem Schlüssel des Rechners:

- **Controller:** der `dbKey` in `/etc/cd/controller.json`.
- **API mit eigener SQLite:** der Schlüssel `db.key` in `/etc/cd/api.json`.

Ohne ihn ist die Sicherung wertlos, und eine zweite Kopie gibt es nirgends. **Lege diese Dateien in
deinen Passwortmanager** (jeder Rechner hat seinen eigenen Schlüssel) und **nicht** auf dasselbe
NAS wie die Sicherung. Die Liste in der Oberfläche zeigt je Rechner eine Schlüsselkennung, mit der du den
richtigen verwahrten Schlüssel findest.

## 6. Zurückspielen

- `cd-controller restore <Lauf>`: stellt den **ganzen Rechner** wieder her. Der Controller muss
  gestoppt sein. Jeder Teil wird erst geprüft, und eine vorhandene `state.db` wird nie
  überschrieben. Liegt neben der fehlenden `state.db` noch `state.db-wal` oder `state.db-shm` einer
  anderen Datenbank, lehnt auch dieser Befehl ab und lässt die Dateien liegen: verschiebe sie
  selbst, sie können die letzten Schreibvorgänge der alten Datenbank enthalten.
- `cd-api restore <Lauf>`: stellt nur die **eigene SQLite** der API wieder her. Die API muss
  gestoppt sein, und eine schon vorhandene andere Datenbank wird nie überschrieben (wie `state.db`).
  Liegt neben der fehlenden Datenbank noch eine Journal-Datei einer anderen Datenbank (der Pfad
  aus `db.path` in `/etc/cd/api.json` mit `-wal` oder `-shm` dahinter), lehnt der Befehl ebenfalls
  ab, denn SQLite würde sie auf die zurückgelegte anwenden. Sie wird nie gelöscht, weil sie die
  letzten Schreibvorgänge jener Datenbank enthalten kann: **verschiebe** beide Dateien an einen
  anderen Ort und rufe den Befehl noch einmal auf.
- `<Lauf>` ist der Ordnername, zum Beispiel `2026-12-06T121000Z`.
- Container entstehen nicht aus der Sicherung. Nach dem Zurückspielen eines ganzen Rechners
  aktivierst du jede App in der Oberfläche erneut.

Der nächtliche Lauf (`cd-controller sicherung`, `cd-api sicherung`) kommt aus einem systemd-Timer,
den ulh anlegt; der Dienst läuft dabei weiter.
