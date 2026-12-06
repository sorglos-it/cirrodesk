# Ein NAS oder eine USB-Platte als Sicherungsziel einhängen

Jeder Rechner sichert sich selbst in einen **festen** Ordner: `/var/backups/cd/`, darunter
`controller/` und `api/`, je Lauf ein Unterordner mit Zeitstempel (etwa `2026-12-06T121000Z`)
und einer `LIESMICH.txt`. Der Pfad lässt sich nicht einstellen. Wer die Sicherung auf einem
anderen Gerät haben will, hängt dieses Gerät **genau dort** ein.

**Warum das wichtig ist:** Zwei Ordner auf derselben Platte sind keine Trennung. Stirbt die
Platte, sind Anlage und Sicherung weg (`docs/sicherung-und-weg-zurueck.md`, Abschnitt 9). Liegt
`/var/backups/cd` auf demselben Gerät wie `/var/lib/cd`, **warnt** CirroDesk in der Liste der
Sicherungen („gleiche Platte"). Die Liste im Webinterface kommt mit dem Fenster zu A22; die Warnung
steht bis dahin nur in der Ausgabe der Befehle.

Alles unten tust du als root auf dem Rechner, den du sichern willst.

## 1. Ordner anlegen

```bash
install -d -m 0750 /var/backups/cd
```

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

## 3. Rechte

- **root** muss in `/var/backups/cd` schreiben können; die Sicherung schreibt als root.
- Der Benutzer, unter dem `cd-api` läuft (`systemctl cat cd-api` zeigt `User=`), braucht
  Schreibrecht auf `api/`, sobald dort sein Ordner liegt. Auf einer NFS-Freigabe heißt das:
  die Freigabe darf root nicht auf „nobody" abbilden (`no_root_squash`) oder muss diesen
  Benutzer kennen. Auf SMB setze `uid=` und `gid=` dieses Benutzers statt `0`.
- Teste es einmal, bevor du dich darauf verlässt:

```bash
cd-controller sicherung
```

Bei einem Rechner mit API zusätzlich `cd-api sicherung`. Danach liegt unter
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
NAS wie die Sicherung. Die Oberfläche zeigt zu jeder Sicherung eine Schlüsselkennung, mit der du den
richtigen verwahrten Schlüssel findest.

## 6. Zurückspielen

- `cd-controller restore <Lauf>`: stellt den **ganzen Rechner** wieder her. Der Controller muss
  gestoppt sein. Jeder Teil wird erst geprüft, und eine vorhandene `state.db` wird nie
  überschrieben.
- `cd-api restore <Lauf>`: stellt nur die **eigene SQLite** der API wieder her. Die API muss
  gestoppt sein.
- `<Lauf>` ist der Ordnername, zum Beispiel `2026-12-06T121000Z`.
- Container entstehen nicht aus der Sicherung. Nach dem Zurückspielen eines ganzen Rechners
  aktivierst du jede App in der Oberfläche erneut.

Der nächtliche Lauf (`cd-controller sicherung`, `cd-api sicherung`) kommt aus einem systemd-Timer,
den ulh anlegt; der Dienst läuft dabei weiter.
