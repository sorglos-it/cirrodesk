# CirroDesk – Entwurf für den Kern

**Stand:** 19.09.2026 · **Status:** Von Thomas am 19.09.2026 freigegeben. Nächster Schritt: der Umsetzungsplan
**Einstieg für die nächste Sitzung:** [`docs/STAND.md`](../../STAND.md)

---

## 1. Zielbild

Eine offene Alternative zu Synologys DSM, „nur besser und offen": ein neuer Arbeitsplatz im
Browser. Eine Seite, die alles kann, einfach und effizient, bei maximaler Sicherheit und
Kompatibilität.

- Das Webinterface sieht aus wie ein Desktop und verhält sich auch so: Fenster verschieben,
  Taskleiste, Startmenü. Eine Oberfläche für Tablet und Handy („Controller") ist integriert.
- Nach der Installation gibt es nur einen Grund-Login und den App-Store. Alles andere sind
  Apps, die man bei Bedarf aktiviert. Auf einem Raspberry Pi entstehen so kleine
  Cloud-Lösungen, eine Firewall oder was auch immer.
- Der App-Store ist „die erste App": Er bindet mehrere Stores an, darunter einen globalen
  Store von uns mit Gratis- und Kauf-Apps (Abo oder Kauf, pro Benutzer oder pro Site). Eigene
  Apps lassen sich hochladen.
- CirroDesk hat vier Teile: Webinterface, API, Datenbank und Server-Controller. Alle vier können auf
  einer Maschine laufen, müssen aber nicht. Das Webinterface spricht mit x APIs, die mit y
  Datenbanken arbeiten; die APIs können z Server-Controller haben.
- Endausbau, nicht der Anfang: Webinterface auf einem Webserver, API auf einem
  Application-Server, Datenbank auf einem Datenbankserver, auf jedem läuft ein Controller.
  Ein vierter Server bekommt die App LDAP/Active Directory zugewiesen, ein weiterer wird
  Fileserver und so weiter.

## 2. Grundsätze

### Sicherheit zuerst

Thomas: „sehr, sehr viel Sicherheit … das Ding muss sicher sein." Jede Entscheidung wird
zuerst daran gemessen. Das Sicherheitsmodell steht in 4.5, die verbindlichen Regeln für das
Programmieren in 4.6.

### Wir bauen nur die Pipeline

Thomas: „praktisch ein virtuelles Netzwerk".

```
App-Oberfläche (Browser)  ⇄  API  ⇄  Server-Controller  ⇄  Dienst
```

- Jede Station kennt nur die nächste. Die Oberfläche kennt nur die API. Die API weiß, auf
  welchem Server ein Dienst läuft. Der Controller liefert an den Dienst in der Form, die der
  Dienst braucht.
- API und Controller sind wie VPN-Server und VPN-Client. Der Controller baut die Verbindung
  selbst auf, auf den Servern muss dafür kein Port von außen offen sein.
- Wie ein Dienst programmiert ist, ist egal, solange er die Schnittstelle des Controllers
  spricht (4.3).
- Beispiele von Thomas: Beim Mail-Client läuft die Oberfläche im Browser. Erst beim Senden
  geht die Mail über die API zum Controller des Mailservers, der sie verschickt. Beim Terminal
  geht `cp -r` über API und Controller an den Dienst „virtuelles Terminal", die Ausgabe kommt
  denselben Weg zurück.

### Jeder Server läuft auch ohne API weiter

Über die API kommen Änderungen, den laufenden Betrieb braucht sie nicht. Der Controller hält
auf jedem Server alles vor, was der Server zum Weiterlaufen braucht, und stellt es nach einem
Verbindungsabbruch oder Neustart selbst wieder her (4.6). Beispiel von Thomas: Eine Firewall
muss weiterlaufen, auch wenn die Verbindung zur API abreißt.

### Rollen der vier Teile

| Teil | Rolle |
|---|---|
| Webinterface | Liegt auf jedem Webserver, Standard ist Apache. HTML, CSS, JS und PHP; PHP nur für das Webinterface selbst. |
| API | Eigener, dauerhaft laufender Dienst. Vermittler mit zwei Seiten (Webinterface und Controller) und „die Firewall zwischen GUI und Server". Macht Anmeldung, Rollen und Rechte und die Weiterleitung. Führt nie App-Code aus. Mehrere API-Server teilen sich die Last (4.2). |
| Server-Controller | Eigener, dauerhaft laufender Dienst auf jedem Server. Redet nur mit der API und tut, was sie sagt. Root-Aufgaben führt er nur mit Unterschrift des Benutzers aus (4.5). Hält seinen Zustand lokal in SQLite und startet die Dienste der Apps in Containern. |
| Datenbank | MariaDB als Standard, als Galera-Cluster mit mehreren Knoten oder als einzelner Server. SQLite, wenn alles auf einem Pi läuft. |

### Apps laufen auf dem Client

App-Oberflächen bestehen nur aus HTML, CSS und JavaScript und laufen nur im Browser. Kein Code
aus einem Store läuft auf dem Webserver oder in der API. Was auf einem Server passieren muss,
erledigt ein Dienst der App über den Controller. Die Dienste einer App dürfen ihre Daten in
SQLite ablegen. Jede App bekommt für ihre Dienste einen eigenen Container (4.3).

### Keine Abhängigkeiten

API, Controller und Werkzeuge sind je eine einzelne Go-Datei ohne Laufzeitumgebung. Fremdcode
wird ins Repo kopiert (`vendor/`), seine Herkunft steht in `THIRD-PARTY.md`. Das Webinterface
kommt ohne Framework und ohne Build-Schritt aus. Von außen kommen nur Apache, PHP, MariaDB
mit Galera und Podman aus den Paketquellen von Debian und Ubuntu, und die installieren die ulh-Skripte.

### Lizenz

CirroDesk steht unter der **AGPL-3.0**. `cd.js` und die Verträge in `shared/` stehen unter
**MIT**, damit auch geschlossene, bezahlte Apps möglich sind. Solange alle Rechte bei Thomas
liegen, kann er Firmen zusätzlich eine kommerzielle Lizenz verkaufen. Nimmt er Code von anderen
Entwicklern an, braucht er dafür deren schriftliche Zustimmung. Bevor CirroDesk öffentlich wird,
schaut jemand mit Ahnung von Lizenzrecht drauf.

### Sprachen und Plattformen

- API, Controller und Werkzeuge in **Go**, Webinterface in **HTML, CSS, JS und PHP**.
- **Debian und Ubuntu**, jeweils **amd64 und arm64**, damit CirroDesk auch auf dem Pi läuft.
- **Windows** wird nicht umgesetzt. Der Entwurf soll es nur nicht ausschließen.

## 3. Teilprojekte

| # | Teilprojekt | Inhalt |
|---|---|---|
| 1 | **Kern** | Die Pipeline von Anfang an verteilt auf sieben Servern: ein Webserver, zwei API-Server mit Lastverteilung, drei Datenbankknoten (MariaDB Galera) und ein Server für die Dienste der Apps, auf jedem ein Controller. Dasselbe läuft auch komplett auf einem Pi mit SQLite. Dazu App-Modell, App-Store mit mehreren Quellen, verschlüsselte Kauf-Apps, Benutzer & Rechte, Anmeldung mit Passwort oder Passkey, Sicherheitsmodell mit Ende-zu-Ende-Verschlüsselung, Dienste in Containern, Autoupdate für alle Teile, Beispiel-Apps und die Installation über ulh. |
| 2 | **CirroDesk-Zertifizierungsstelle** | Eigene App: Zertifikate für Server und Geräte, damit auch ein Heimnetz ohne Aufwand ein vertrauenswürdiges Zertifikat bekommt und auf Passkeys umstellen kann; PIV-Zertifikate für USB-/NFC-Sticks |
| 3 | **Verteilung** | Mehrere Server für Dienste (z Controller) und Dienste an bestimmte Server zuweisen. Mehrere APIs und Datenbanken mit Lastverteilung gibt es schon im Kern. |
| 4 | **Datenbanken** | MySQL, MSSQL und Oracle hinter derselben Schnittstelle wie MariaDB und SQLite |
| 5 | **Handy und Tablet** | Eine zweite Oberfläche für Touch, dieselben Apps im Vollbild |
| 6 | **Store-Server** | Serverseite des globalen Stores: Entwickler veröffentlichen Apps, Kunden bezahlen, der Server stellt die Lizenzen aus, jeweils mit dem Schlüssel der App für die Installation des Käufers |
| 7 | **Apps** | Endausbau: LDAP/AD, Fileserver, Firewall … |

Der Kern kommt zuerst, weil er die Schnittstellen festlegt, an die alles andere andockt. Direkt
danach kommt die Zertifizierungsstelle, weil sie das Problem mit Zertifikaten im Heimnetz löst,
einer der Gründe für CirroDesk. Die
Reihenfolge von 2 bis 7 können wir noch ändern. Jedes Teilprojekt bekommt einen eigenen
Entwurf, einen Plan und wird dann gebaut.

## 4. Der Kern

### 4.1 Erfolgskriterium

Der Kern ist fertig, wenn der folgende Ablauf zweimal klappt: einmal verteilt auf sieben
Servern und einmal komplett auf einem Pi mit SQLite. Installiert wird jeweils über ulh.

1. CirroDesk installieren und als erster Admin anmelden: mit Benutzer, Passwort und TOTP, solange das
   Zertifikat nicht vertrauenswürdig ist, sonst mit Passkey.
2. Im App-Store die Terminal-App aktivieren. Das Aktivieren ist eine Root-Aufgabe und gelingt
   nur mit der Unterschrift des Admins, die der Controller prüft.
3. Im Terminal-Fenster `cp -r` eintippen. Der Befehl läuft über API und Controller zum Dienst
   „virtuelles Terminal" in dessen Container, die Ausgabe kommt zurück.
4. Ein Benutzer ohne das Recht sieht die Terminal-App gar nicht.
5. Eine App aus einem Test-Store installieren und eine Kauf-App mit einer Test-Lizenz
   freischalten. Eine fremde Installation kann dieselbe Kauf-App nicht öffnen.
6. Die Angriffe aus dem Gesamttest scheitern (4.6).
7. Die Verbindung zwischen API und Controller wird getrennt, und der Server mit dem Controller
   wird neu gestartet. Der Controller stellt den Zustand seiner Apps trotzdem wieder her
   (Test-App mit Startaktion, 4.6).
8. Ein CirroDesk-Update und ein App-Update werden im Modus „automatisch" selbst eingespielt. Ein
   absichtlich kaputtes Update wird selbst zurückgenommen, und eine ältere Version lässt sich
   nicht einspielen (4.8).
9. Ein Mitschnitt auf dem API-Server zeigt vom Inhalt der Kanäle nichts, nur verschlüsselte
   Daten. Eine manipulierte Vertrauensliste lehnen Browser und Controller ab (4.5).
10. Im laufenden Betrieb fallen eine API und ein Datenbankknoten aus. Alles läuft weiter, und
    angemeldete Benutzer bleiben angemeldet (4.2).
11. Die Anmeldung mit einem YubiKey 5 NFC und einem Nitrokey 3 NFC klappt, jeweils mit PIN,
    per USB am Rechner und per NFC am Handy (4.5).
12. Mit einem vertrauenswürdigen Zertifikat stellt der Admin sich und eine Rolle auf Passkeys
    um. Danach ist für sie die Anmeldung per Passwort gesperrt. Root-Aufgaben gehen in beiden
    Stufen nur mit Unterschrift des Benutzers (4.5).

### 4.2 Überblick (Abschnitt 1, abgestimmt; an die späteren Abschnitte angepasst)

Aufbau auf sieben Servern:

```
Browser ─HTTPS─► Web (Apache + apps/web/) ─/api/─► API 1 oder API 2 ─TLS─► DB 1 bis 3 (Galera)
                                                          ▲
                                      Tunnel zu jeder API │
                                                          │
                                     Dienste: cd-controller ─stdin/stdout─► Dienst (Container)
                                            │
                                          SQLite (lokaler Zustand)
```

Auf jedem der sieben Server läuft außerdem ein Controller. Er hält einen Tunnel zu jeder API
und spielt die Updates für den Teil ein, der auf seinem Server liegt (4.8). Der Server
„Dienste" ist der Server für die Dienste der Apps.

**Lastverteilung** (am 19.09.2026 abgestimmt). Thomas: In der Konfiguration des Webinterface
stehen mehrere Server, auf denen die API läuft, und die Last verteilt sich über diese Server;
dasselbe für die Datenbank.

- In der PHP-Konfiguration des Webinterface steht die Liste der API-Server mit Hostname, Port
  und TLS-Fingerabdruck. Daraus richtet der Controller auf dem Webserver die Lastverteilung in Apache ein
  (`mod_proxy_balancer`) in einer eigenen Datei (`config.BalancerFile`), die vor seiner Kopplung
  cd-web schreibt. Ändert sich die Liste, stellt er Apache selbst um.
- Apache prüft laufend, welche APIs antworten, und schickt jede neue Verbindung an eine davon.
  Fällt eine API aus, verbindet sich der Browser neu und landet bei einer anderen. Weil die
  Sitzungen in der Datenbank liegen, geht es ohne neue Anmeldung weiter.
- Jeder Controller hält zu jeder API einen Tunnel, so erreicht jede API jeden Controller
  direkt.
- Ein neuer API-Server kommt über die Vertrauensliste dazu, also nur mit Unterschrift eines
  Admins. Einen fremden Server, der sich als API ausgibt, nehmen Controller und Browser nicht
  an. Er meldet sich mit Adresse und TLS-Fingerabdruck; der Admin vergleicht einen
  Fingerabdruck über alle Werte mit der Ausgabe des ulh-Skripts.
- Alle APIs einer Installation teilen sich deren Schlüssel,
  etwa den für die Kauf-Apps. Ein neuer API-Server bekommt sie beim Koppeln von einer laufenden
  API, über eine verschlüsselte Verbindung und nur mit Unterschrift eines Admins.
- In der Konfiguration der API steht ebenso die Liste der Datenbankknoten (4.6).

Alles auf einem Pi: dieselben Teile auf einer Maschine, mit einer API und SQLite statt MariaDB.

Apache reicht `/api/` an die APIs weiter. Der Browser kennt damit nur den Webserver, und die
API muss nicht offen im Netz stehen.

| Teil | Ordner | Aufgabe | Server im Kern-Aufbau |
|---|---|---|---|
| Webinterface | `apps/web/` | Desktop aus dem Prototyp (Fenster, Taskleiste, Startmenü). Anmeldung mit Passwort, TOTP oder Passkey, Verschlüsselung im Browser bis zum Dienst, Prüfung der Vertrauensliste, App-Fenster und `cd.js`, die Oberflächen der mitgelieferten Apps. PHP liefert die Desktop-Seite aus, verwaltet die Liste der APIs und merkt sich den Admin-Schlüssel der Vertrauensliste. | Web |
| API | `apps/server-api/`, `cd-store` in `apps/cli/` | Sitzungen und Sitzungszertifikate, Rechte, Weiterleitung, Tunnel zu den Controllern, Apps, Stores, Lizenzen und die Schlüssel der Kauf-Apps, Protokoll, Verteilung der Vertrauensliste und der Updates. Dazu das Werkzeug `cd-store`, das Apps packt, verschlüsselt und Kataloge signiert. | API 1 und 2 |
| Controller | `apps/server-controller/` | Tunnel zur API, Kopplung, Dienste in Containern starten, Ende-zu-Ende-Verschlüsselung, Vertrauensliste und Root-Unterschriften prüfen, Kauf-Apps entschlüsseln, lokaler Zustand, Updates einspielen und zurücknehmen, der Dienst „virtuelles Terminal" | alle sieben |
| Datenbank | `apps/server-db/` | MariaDB-Galera-Cluster einrichten und absichern, Datenzugriff für API und Controller (MariaDB und SQLite), Migrationen, Verschlüsselung der Geheimnisse | DB 1 bis 3 |
| Verträge | `shared/` | Schnittstellen zwischen den Teilen und Testdaten; gehört dem Koordinator (4.7) | – |
| Installation | im ulh-Repo: `scripts/cd-*.sh` | ulh-Skripte je Teil und für „alles auf einem Pi" | – |
| Mitgelieferte Apps | Oberflächen in `apps/web/`, Dienst des Terminals in `apps/server-controller/` | Fest dabei: **App-Store** und **Benutzer & Rechte**. Zum Aktivieren: **Rechner** aus dem Prototyp (nur Oberfläche) und **Terminal** (Oberfläche und Dienst). | – |
| Fremdcode | `vendor/` (Go), `apps/web/public/assets/vendor/` (Browser), `THIRD-PARTY.md` | Kopiert und mit Herkunft notiert, Kandidaten in Kapitel 7 | – |
| Prototyp | `docs/prototype.html` | Unverändert als Vorlage für den Desktop | – |
| Skripte | `tools/` | `check.sh` vor jedem Commit, später Bauen, Release und der Gesamttest | – |
| Tests | neben dem Code (Go), `apps/web/tests/` (Browser) | Browser-Tests mit Playwright (4.6); der Gesamttest über alle Teile als Skript in `tools/` | – |

**Regel für mehrere APIs:** Sitzungen und alles Wichtige liegen in der Datenbank, nicht im
Speicher einer einzelnen API. Jede API kann jede andere ersetzen.

**Nicht im Kern:** die Teilprojekte 2 bis 7.

### 4.3 Die Pipeline (Abschnitt 2, abgestimmt)

**Kanäle.** Alles, was durch CirroDesk läuft, ist ein Kanal, ähnlich wie ein Tunnel im VPN: öffnen,
Daten in beide Richtungen, schließen. „Mail senden" ist ein Kanal mit einer Nachricht hin und
einer zurück, ein Terminal ist ein Kanal, der offen bleibt. In einer App:

```js
await cd.call("mail", "send", mail)            // Auftrag, danach kommt die Antwort zurück
const t = await cd.open("terminal", "shell")   // Datenstrom, der offen bleibt
```

**Öffnen.**

1. Die App fragt die Shell. Eine App kann nur ihre eigenen Dienste erreichen.
2. Die Shell gibt die Anfrage an die API weiter und sagt dazu, welche App fragt.
3. Die API prüft das Recht, sucht den Controller, auf dem der Dienst liegt, und öffnet dort
   den Kanal. Dabei hängt sie an, wer fragt: Benutzer, App und Aktion. Diese Angabe kommt nur
   von der API, der Browser kann sie nicht fälschen.
4. Der Controller prüft selbst, dass am anderen Ende wirklich die Sitzung dieses Benutzers
   sitzt (4.5, Ende-zu-Ende-Verschlüsselung), und startet den Dienst.

Kanalnummern gelten immer nur für eine Verbindung. Der Browser kennt den Controller, auf dem die
Dienste einer App laufen, weil die Ende-zu-Ende-Verschlüsselung dessen Schlüssel braucht; die
Oberfläche zeigt ihn normalen Benutzern nicht an. Der Dienst bekommt die Sitzung des Browsers nie
zu sehen.

**Schnittstelle zum Dienst.** Für jeden Kanal startet der Controller das Programm des Dienstes
im Container der App.

- Daten aus dem Kanal kommen auf stdin an, was das Programm auf stdout schreibt, geht zurück,
  stderr landet im Log. Exit-Code 0 heißt Erfolg.
- Wer fragt, steht in den Umgebungsvariablen `CD_USER`, `CD_APP` und `CD_ACTION`.
- Das beherrscht jede Programmiersprache, auch ein Bash-Skript.
- Verlangt ein Update mehr Rechte, spielt der Controller es nicht ein; der Admin aktiviert dann
  die neue Version mit den neuen Rechten.
- Jeder Container läuft unter dem eigenen Systembenutzer seiner App. Root-Rechte, das Netz des
  Servers oder andere Sonderrechte bekommt ein Dienst nur, wenn die App das im Manifest angibt
  und der Admin es beim Aktivieren erlaubt. Er erlaubt immer alles, was das Manifest verlangt,
  oder aktiviert die App nicht.
- Was in den Daten steht, regeln App und Dienst unter sich, beim Terminal zum Beispiel
  Tastendrücke und Fenstergröße.

**Übertragung.** Zwischen den Stationen läuft ein WebSocket mit binären Nachrichten: ein kurzer
Kopf mit Art und Kanalnummer, dahinter die Daten ohne Umweg über Base64. Es gibt fünf Arten:
öffnen, Daten, Ende der Eingabe, schließen (mit Erfolg oder Fehler) und Freigabe. Die Freigabe
regelt die Menge: Ein Sender schickt pro Kanal nur so viel, wie der Empfänger freigegeben hat.
So kann eine große Datei die API nicht überlasten. Wie die Leitungen zusätzlich verschlüsselt
sind und wie Shell und Controller den Inhalt Ende zu Ende verschlüsseln, steht in 4.5.

**Container** (am 19.09.2026 abgestimmt). Jede App bekommt für ihre Dienste einen eigenen
Container, gestartet mit Podman.

- Podman startet dieselben Images wie Docker, braucht aber keinen Hintergrunddienst, der
  dauerhaft als root läuft. Jeder Container läuft unter dem eigenen Systembenutzer seiner App.
  Wer aus einem Container ausbricht, landet bei einem Benutzer ohne Rechte.
- Ein Container hat standardmäßig keinen Netzzugang. Netz oder weitere Rechte bekommt er nur
  über das Manifest und die Freigabe des Admins.
- Pro App gibt es Grenzen für CPU und Arbeitsspeicher.
- Der verschlüsselte Datenordner der App (4.6) wird in den Container eingebunden.
- Nach einem Neustart des Servers startet systemd die Container selbst, auch ohne API.
- Das Terminal arbeitet innerhalb des Containers seiner App. Ein Terminal direkt auf dem Server
  braucht eine ausdrückliche Freigabe.
- **LXC bleibt vorbehalten:** Der Controller spricht Container nur über eine eigene
  Schnittstelle an, hinter der heute Podman steckt. Dort lässt sich LXC jederzeit als zweite
  Laufzeit einbauen, etwa für Apps, die ein komplettes System brauchen wie der AD-Server. Das
  Manifest gibt an, welche Laufzeit ein Dienst braucht.

**Nicht im Kern:** Dienste, die dauerhaft laufen und über einen Socket angebunden sind. Die
braucht man erst, wenn es zu langsam wäre, für jeden Kanal ein Programm zu starten.

### 4.4 Apps und App-Store (Abschnitt 3, abgestimmt)

**App-Paket.**

```
org.sorglos.terminal/
├── manifest.json        Name, Version, Aktionen, Dienste
├── ui/                  nur HTML, CSS, JS und Bilder
└── services/terminal/   Container-Image des Dienstes für amd64 und arm64
```

Im Manifest meldet die App ihre **Aktionen** an, beim Terminal etwa `shell` für „Befehle auf
dem Server ausführen". Aus den Aktionen werden die Rechte, die ein Admin an Rollen vergibt.
Dazu hat jede App das Grundrecht **„benutzen"**; wer es nicht hat, sieht die App nicht. Das
Manifest sagt außerdem, welches Programm ein Dienst im Container startet, welche Laufzeit er
braucht (heute Podman) und ob er Netz, root-Rechte oder andere Sonderrechte braucht.

**Quellen.** Der App-Store verwaltet mehrere Quellen gleichzeitig:

- **Globaler Store:** unser Store, ab Werk eingetragen, abschaltbar für Netze ohne Internet.
  Dort stellen wir Apps bereit, gratis oder zum Kauf.
- **Weitere Stores:** per Adresse eingetragen, zum Beispiel ein firmeninterner Store oder der
  Store eines anderen Anbieters.
- **Eigene Apps:** Ein Administrator lädt ein App-Paket hoch, das nur in dieser Installation
  gilt.

**Was ein Store ist.** Ein Store besteht aus Dateien auf einem beliebigen Webserver: einem
Katalog mit Apps, Versionen und Preisen sowie den Paketen. Der Store signiert seinen Katalog,
und im Katalog steht zu jedem Paket eine Prüfsumme. So fällt jede Manipulation auf.

- Den Schlüssel des globalen Stores bringt CirroDesk mit. Bei jedem weiteren Store bestätigt der
  Admin dessen Schlüssel einmal beim Eintragen.
- Eigene Apps haben keine Signatur und lassen sich nur mit ausdrücklicher Bestätigung
  installieren.
- Mit `cd-store` kann jeder Apps packen und einen signierten Katalog erzeugen, also einen
  eigenen Store aufsetzen.
- Wer Apps verkaufen will, braucht zusätzlich einen Store-Server (Teilprojekt 6), der die
  Lizenzen ausstellt. Die Kauf-Apps selbst sind verschlüsselt und können wie Gratis-Apps als
  einfache Dateien bereitliegen (siehe „Verschlüsselte Kauf-Apps").

**Gratis und Kauf.** Im Katalog steht für jede App: gratis, Kauf oder Abo, jeweils pro Site
oder pro Benutzer. Bezahlt wird auf der Webseite des Stores, nie in CirroDesk, deshalb sieht CirroDesk keine
Zahlungsdaten. Danach stellt der Store eine signierte Lizenz für diese Installation aus. CirroDesk
prüft sie selbst, auch ohne Internet:

- **Pro Benutzer:** Nur so viele Benutzer bekommen das Recht „benutzen", wie die Lizenz
  erlaubt.
- **Abo:** Die Lizenz wird regelmäßig beim Store erneuert. Ist der Store nicht erreichbar,
  läuft die App noch eine Übergangsfrist weiter. Danach wird sie deaktiviert, aber nicht
  gelöscht.

**Verschlüsselte Kauf-Apps** (Idee von Thomas, 19.09.2026). Eine Kauf-App lässt sich nur in der
Installation öffnen, für die sie gekauft wurde:

1. Der Store verschlüsselt jede Kauf-App einmal mit einem zufälligen AES-256-Schlüssel. Die
   verschlüsselte Datei darf jeder herunterladen, ohne den Schlüssel ist sie wertlos.
2. Jede Installation bekommt bei der Einrichtung ein eigenes Schlüsselpaar. Beim Kauf
   verschlüsselt der Store den Schlüssel der App mit dem öffentlichen Schlüssel dieser
   Installation und legt ihn in die signierte Lizenz.
3. Nur die API dieser Installation kann ihn mit ihrem privaten Schlüssel entschlüsseln. Beim
   Aktivieren gibt sie ihn über den verschlüsselten Tunnel nur an die eigenen, gekoppelten
   Controller weiter. Erst dort werden die Container-Images der
   Dienste entschlüsselt und geladen. Die Oberfläche entschlüsselt die API für den Browser.
4. Läuft ein Abo aus, gibt die API den Schlüssel nicht mehr heraus. Nach der Übergangsfrist
   starten die Controller den Dienst nicht mehr. Erneuerte Lizenzen bringt die API den
   Controllern über `cd.store/controller/license`; Unterschrift, Installation und App prüfen die
   Controller selbst, den Schlüssel der Installation nur die API.

Grenzen:

- Die Oberfläche einer App läuft im Browser und muss dort unverschlüsselt ankommen. Jeder
  Benutzer der Installation kann sie im Browser ansehen. Geschützt ist sie nur auf dem
  Übertragungsweg und gegen die Weitergabe an andere Installationen.
- Wer auf einem Server der Installation root ist, kann das entschlüsselte Container-Image eines
  Dienstes kopieren.
- Wer die ganze Installation samt Schlüssel auf eine andere Maschine kopiert, nimmt die Apps
  mit. Später hilft dagegen, den privaten Schlüssel im TPM-Chip des Servers abzulegen (offene
  Frage 8).
- Wer CirroDesk selbst umbaut, kann Lizenzprüfung und Verschlüsselung umgehen. Einfaches Weitergeben
  und das Herunterladen ohne Kauf bringen aber nichts mehr.

Bis der Store-Server fertig ist, besteht der globale Store nur aus einem signierten Katalog mit
Gratis-Apps. Kauf-Apps testet der Kern mit einem Test-Store: `cd-store` verschlüsselt die
Test-Apps und stellt Test-Lizenzen aus.

**Aktivieren.** Die API prüft das Manifest und trägt die App in die Datenbank ein. Die
Container-Images der Dienste schickt sie über die Pipeline an den Controller, der für jede App
einen eigenen Systembenutzer und Container anlegt. Weil das root-Rechte braucht, ist das
Aktivieren eine Root-Aufgabe mit Unterschrift des Admins (4.5). Rechte an einer neuen App hat zuerst nur die
Rolle Administrator, alle anderen sehen die App erst nach der Freigabe.

**Deaktivieren.** Die App verschwindet aus allen Startmenüs, ihre offenen Kanäle werden
geschlossen. Gelöscht wird nichts, die App lässt sich jederzeit wieder aktivieren.

**Deinstallieren** (am 19.09.2026 von Thomas ergänzt). Wer eine App nicht mehr braucht, kann sie
deinstallieren und so Speicher freigeben. Container, Images und alle Versionen der App werden
entfernt. Dabei wählt der Admin, was mit den Daten der App passiert:

- **Daten löschen:** Auch der Datenordner und die Einstellungen der App werden gelöscht, der
  Speicher ist komplett frei.
- **Daten aufheben:** Der verschlüsselte Datenordner und die Einstellungen bleiben liegen.
  Installiert man die App später neu, ist alles wieder da. Der App-Store zeigt aufgehobene
  Daten mit ihrer Größe an, damit man sie auch später noch löschen kann.

Deinstallieren ist eine Root-Aufgabe mit Unterschrift des Admins. Eine gekaufte Lizenz bleibt
erhalten, auch wenn die App gelöscht wird.

**Im Browser.**

- Jede App-Oberfläche läuft in einem abgeschotteten iframe. Sie kommt weder an die Shell noch
  an andere Apps heran und darf keine eigenen Verbindungen aufbauen, das blockiert der Browser
  über die Sicherheitsrichtlinie (CSP).
- Mit der Außenwelt redet sie nur über `cd.call` und `cd.open`, und zwar nur mit ihren eigenen
  Diensten. Daten speichern kann sie deshalb nur über ihren Dienst.
- Die Bibliothek `cd.js` teilt der App mit, ob die Shell hell oder dunkel ist und welche
  Akzentfarbe gilt.
- Apps müssen in jeder Fenstergröße funktionieren, weil die Oberfläche für Handy und Tablet sie
  später im Vollbild zeigt.
- Die Shell führt eine Oberfläche nur aus, wenn ihr ui-tar zu einer signierten Prüfsumme passt:
  aus dem Katalog des Stores oder aus der Freigabe des Admins beim Aktivieren. Eine übernommene
  API kann keine Oberfläche unterschieben.

**Fest im Kern:** App-Store und Benutzer & Rechte. Beide sind immer aktiv und nur für
Administratoren sichtbar.

### 4.5 Sicherheit (Abschnitt 4, abgestimmt; am 19.09.2026 um die Anmeldung mit Passwort erweitert)

**Vorgaben von Thomas:** AES-256 symmetrisch beziehungsweise asymmetrisch, wo nötig. Root-Aufgaben
aus dem Webinterface müssen vom Benutzer signiert sein, mit einem eigenen Zertifikat pro
Benutzer, das nur für die Sitzungsdauer gilt. Passkeys sowie YubiKey 5 NFC und Nitrokey 3 NFC
mit PIN müssen funktionieren. Im Heimnetz ohne vertrauenswürdiges Zertifikat beginnt CirroDesk mit
Benutzer und Passwort, TOTP lässt sich dazuschalten, und man stellt auf Passkeys um, sobald es
geht.

**Ersteinrichtung.** Das ulh-Skript der API zeigt am Ende einen Einmal-Code an. Nur mit diesem
Code lässt sich das erste Admin-Konto anlegen. So kann niemand im Netz eine frisch
installierte Instanz übernehmen, der nur mithört oder sich zwischen Browser und API schaltet
(Grenze siehe unten). Der Code geht nie über die Leitung: Browser und API weisen sich mit ihm
gegenseitig aus (MAC über das Angebot der API und über Fassung 1).

**Anmeldung in zwei Stufen** (am 19.09.2026 abgestimmt).

1. **Benutzer und Passwort:** Das funktioniert immer, auch im Heimnetz ohne vertrauenswürdiges
   Zertifikat. Ein zweiter Faktor per Authenticator-App (TOTP) lässt sich zuschalten, und CirroDesk
   empfiehlt das.
2. **Passkey oder Stick:** sobald die Installation ein vertrauenswürdiges Zertifikat hat.
   Umgestellt wird pro Benutzer oder für ganze Rollen. Für die Umgestellten ist die Anmeldung
   per Passwort danach abgeschaltet. Pro Rolle kann zusätzlich zum Passkey das Passwort verlangt
   werden.

**Passwortschlüssel.** Damit das Sicherheitsmodell auch mit Passwort hält:

- Das Passwort verlässt den Browser nie. Der Browser berechnet daraus einen Schlüssel, mit
  einem absichtlich langsamen Verfahren, damit Raten teuer wird. Mit diesem Schlüssel meldet er
  sich an; gespeichert wird nur dessen öffentlicher Teil. Der steht mit Salz und Parametern in
  der Vertrauensliste, und die bekommt **jede Sitzung**, mit allen alten Fassungen und deren
  Unterschriften. Jeder dieser Werte ist ein Prüfwert: Wer angemeldet ist, kann damit das
  Passwort jedes Passwortkontos offline raten, ohne Sperre (gemessen am 06.12.2026: etwa 230 ms je
  Versuch und Kern). Deshalb verlangt das Webinterface beim Setzen eines Passworts mindestens
  12 Zeichen, und Admin-Konten gehören auf einen Passkey; TOTP schützt nur die Anmeldung, nicht
  gegen eine übernommene API (nächster Punkt; U19, `2026-12-06-u19-pruefwerte.md`).
- Der Passwortschlüssel übernimmt die Rolle des Passkeys: Er unterschreibt das
  Sitzungszertifikat, die Root-Aufgaben und die Vertrauensliste. Eine übernommene API kann also
  keine Root-Aufgaben fälschen und kein Passwort mitschneiden. Das gilt voll für Admins mit
  Passkey, für Admins mit Passwort nur, solange das Passwort nicht zu raten ist: Wer es errät,
  hat den Schlüssel und unterschreibt mit einer übernommenen API Root-Aufgaben und neue Fassungen
  der Vertrauensliste. TOTP hilft dagegen nicht, denn es prüft nur die API; die Controller sehen
  es nie. Die Admin-Doku empfiehlt deshalb für Admins einen Passkey (berichtigt am 06.12.2026,
  U19).
- TOTP prüft die API. Es schützt die Anmeldung, falls jemand das Passwort stiehlt. Das
  Geheimnis dafür liegt verschlüsselt in der Datenbank.
- Nach Fehlversuchen werden weitere Versuche verzögert und das Konto kurz gesperrt.
- Mit Passwort-Anmeldung zeigt CirroDesk dauerhaft den Hinweis, auf Passkeys umzustellen, sobald es
  geht.

**Passkeys und Sticks.** Passkeys vom Handy, aus Windows Hello und aus Passwortmanagern
funktionieren genauso wie Sicherheitsschlüssel. Jedes Konto sollte zwei haben, etwa einen Stick
und das Handy. Thomas wollte außerdem Sticks, auf die der Admin ein Zertifikat schreibt und die
mit PIN als Single Sign-on gelten. Solche Sticks gibt es schon, zum Beispiel den YubiKey 5 NFC
oder den Nitrokey 3 NFC (Open Source), per USB und per NFC am Handy.

- **FIDO2 (im Kern):** dasselbe Verfahren wie Passkeys. Der Admin richtet den Stick für einen
  Benutzer ein und gibt ihn aus, Name und Schlüssel liegen dann auf dem Stick. Der Benutzer
  steckt ihn ein oder hält ihn ans Handy, gibt seine PIN ein und ist angemeldet, für alle Apps
  und Server von CirroDesk. **Pflicht (Thomas, 19.09.2026):** YubiKey 5 NFC und Nitrokey 3 NFC
  funktionieren als Anmeldung mit PIN, per USB am Rechner und per NFC am Handy. CirroDesk verlangt
  dabei immer die PIN des Sticks, bloßes Antippen reicht nicht.
- **PIV (mit der Zertifizierungsstelle, Teilprojekt 2):** Der Stick arbeitet als Smartcard,
  der Admin schreibt ein Zertifikat unserer Zertifizierungsstelle darauf. Das ist der Weg zu
  Single Sign-on über CirroDesk hinaus, etwa für die Windows-Anmeldung mit der späteren
  LDAP/AD-App.

**Wiederherstellung.** Wer sein Passwort oder alle Schlüssel verliert, hat drei Wege zurück:
Wiederherstellungscodes, ein Admin setzt das Konto zurück, oder im Notfall ein Befehl direkt auf
dem Server.

**Sitzung und Sitzungszertifikate.**

1. Der Benutzer meldet sich an, mit Passwort oder mit Passkey beziehungsweise Stick.
2. Der Browser erzeugt sein Schlüsselpaar, die API erzeugt ihres. Beide gelten nur für die
   Dauer der Sitzung. Den privaten Schlüssel des Browsers kann niemand auslesen, auch die Shell
   nicht.
3. Die API stellt zwei Zertifikate aus, eines für den öffentlichen Schlüssel des Clients und
   eines für ihren eigenen. Ihren öffentlichen Schlüssel schickt sie an den Client. Das
   Client-Zertifikat unterschreibt zusätzlich der Passkey oder der Passwortschlüssel. So bleibt
   die Kette bis zum Benutzer erhalten, und der Controller kann sie bei Root-Aufgaben und beim
   Aufbau jedes Kanals prüfen.
4. Ab da wird jede Nachricht zwischen Webclient und API zusätzlich zu TLS verschlüsselt: Mit
   den beiden Schlüsselpaaren vereinbaren Client und API einen gemeinsamen AES-256-Schlüssel,
   der nie übertragen wird, und verschlüsseln damit jede Nachricht (AES-256-GCM). Jede
   Nachricht direkt asymmetrisch zu verschlüsseln wäre viel zu langsam. Der Vorteil: Auch der
   Webserver, der nur durchreicht, kann nichts mitlesen, wichtig, wenn er später in der DMZ
   steht.
5. Beim Abmelden werden beide Schlüsselpaare verworfen. Spätestens nach der maximalen
   Sitzungsdauer sind die Zertifikate ungültig.

Die Sitzung selbst steckt in einem Cookie, an das kein JavaScript herankommt. In der Datenbank
liegt nur ein Hash davon. Die Sitzung gilt bei jeder API und endet nach einer Zeit ohne
Aktivität oder beim Abmelden.

> **Abweichung vom ursprünglichen Wunsch, abgestimmt am 18.09.2026:** Thomas wollte, dass die
> API auch den privaten Schlüssel des Clients erzeugt und ihn schickt. Dann würde die API ihn
> kennen und könnte im Namen des Benutzers unterschreiben, und die Signatur bei Root-Aufgaben
> würde nichts mehr beweisen. Außerdem ginge der private Schlüssel über die Leitung. Deshalb
> erzeugt der Browser seinen privaten Schlüssel selbst. Thomas: „passt".

**Root-Aufgaben.**

- Alles, was auf einem Server als root läuft, unterschreibt die Shell mit dem
  Sitzungsschlüssel. Dazu gehört auch das Installieren und Deinstallieren von App-Diensten.
- Der Controller prüft die ganze Kette selbst, bis zurück zum Passkey oder Passwortschlüssel.
  Außerdem prüft er, ob der Benutzer auf diesem Server Root-Aufgaben erledigen darf.
- Diese Liste ist Teil der Vertrauensliste (siehe unten). Der Controller hält sie in seiner
  lokalen SQLite-Datei, nur ein Admin kann sie ändern, die API hält nur eine Kopie zur
  Anzeige.
- Ohne gültige Unterschrift läuft nichts als root. Die API allein kann Root-Aufgaben damit
  nicht fälschen.
- Für automatische Updates unterschreibt der Admin einmal eine Dauerfreigabe pro Teil oder
  App (4.8).
- Jede unterschriebene Aufgabe kommt ins Protokoll. So lässt sich nachweisen, wer sie
  angeordnet hat.

**Erneute Bestätigung** (am 19.09.2026 abgestimmt). Thomas: „einstellbar von überhaupt nicht
bis hardcore, inkl. eigener White- und Blacklist". Bestätigt wird per Passkey oder, mit
Passwort-Anmeldung, durch erneute Eingabe des Passworts. Die Stufe gilt pro Rolle; hat ein
Benutzer mehrere Rollen, gilt die strengste.

| Stufe | Erneute Bestätigung bei … |
|---|---|
| Aus | nie, die Anmeldung reicht |
| Kritisch (Standard) | Admins und Root-Berechtigungen ändern, Stores und ihre Schlüssel eintragen, eigene Apps hochladen, einem Dienst root-Rechte erlauben, Dauerfreigaben unterschreiben, eine App samt Daten löschen |
| Root | jeder Root-Aufgabe, also auch beim Aktivieren einer App und bei einem Update per Klick |
| Hardcore | jeder Aktion, die etwas ändert, und jedem Kanal zu einem Dienst |

- **Blacklist:** Was hier steht, braucht immer eine Bestätigung, auch wenn die Stufe niedriger
  ist.
- **Whitelist:** Was hier steht, braucht nie eine Bestätigung, auch wenn die Stufe höher ist.
- Ein Eintrag kann eine einzelne Aktion, eine ganze App oder ein ganzer Server sein. Steht
  etwas auf beiden Listen, gewinnt die Blacklist.
- Stufe und Listen zu ändern verlangt immer eine erneute Bestätigung, egal was eingestellt
  ist. Sonst könnte jemand mit einer gekaperten Sitzung zuerst die Stufe herunterdrehen.
- Bei Root-Aufgaben prüft der Controller die Einstellung selbst, wie seine Liste der
  Root-Berechtigungen, damit die API allein sie nicht aushebeln kann. Für alles andere prüft
  die API.
- In der Stufe Hardcore prüft der Controller die Bestätigung jeder Aufgabe selbst, nicht nur
  bei Root-Aufgaben (offene Frage 4, Variante B). Eine übernommene API kann dann gar nichts
  mehr auslösen.

**Vertrauensliste** (am 19.09.2026 abgestimmt). Eine Liste, die ein Admin mit seinem Passkey
oder Passwortschlüssel unterschreibt. Sie enthält:

- die Admins und die Schlüssel aller Benutzer, also Passkeys und Passwortschlüssel,
- die Schlüssel aller Controller und aller API-Server,
- die Root-Berechtigungen je Server,
- die Stufen der erneuten Bestätigung mit ihren Listen.

Browser und Controller prüfen die Unterschrift selbst. Die API verteilt die Liste nur und kann
sie nicht fälschen. Den Admin-Schlüssel bekommt der Browser vom Webserver, nicht von der API,
und merkt ihn sich beim ersten Besuch. Spätere Fassungen müssen sich über eine lückenlose Kette
von Admin-Unterschriften darauf zurückführen lassen, sonst schlägt der Browser Alarm.

- Jede neue Fassung trägt eine höhere Nummer. Ältere Fassungen
  werden abgelehnt, damit niemand eine überholte Liste zurückspielen kann.
- Neue Benutzer trägt ein Admin ein. Einen weiteren eigenen
  Schlüssel, etwa einen zweiten Stick, bestätigt ein Benutzer selbst mit einem seiner
  vorhandenen Schlüssel, ohne dafür einen Admin zu brauchen. Dasselbe gilt, wenn er sein
  Passwort ändert.

**Ende-zu-Ende-Verschlüsselung** (am 19.09.2026 abgestimmt). Thomas: „Verschlüsselung vom
Browser bis direkt zum Dienst muss rein. nicht später. jetzt."

- Jeder Kanal bekommt eine eigene Verschlüsselung zwischen der Shell im Browser und dem
  Controller auf dem Server des Dienstes: Schlüsselaustausch nach dem Noise-Protokoll, danach
  AES-256-GCM. Erst auf dem Server selbst übergibt der Controller die Daten an den Dienst in
  seinem Container.
- Den Schlüssel des Controllers nimmt die Shell nur aus der geprüften Vertrauensliste. Eine
  übernommene API kann also keinen falschen Controller unterschieben.
- Der Controller prüft beim Aufbau jedes Kanals, dass am anderen
  Ende wirklich die Sitzung dieses Benutzers sitzt, über die Kette bis zu dessen Passkey oder
  Passwortschlüssel. Eine übernommene API kann sich damit in keiner Stufe als Benutzer
  ausgeben.
- Die API sieht nur, wer welchen Dienst mit welcher Aktion aufruft, weil sie das für die
  Weiterleitung und die Rechteprüfung braucht. Den Inhalt sieht sie nicht, der Webserver auch
  nicht.

**Rechte.** Die Shell blendet nur aus, was jemand nicht darf. Entscheiden tut die API, bei
jedem Kanal neu, anhand von Benutzer, Rolle, App, Aktion und Lizenz.

**Controller.** API und Controller weisen sich gegenseitig mit Schlüsseln aus. Einen Controller
auf einem anderen Server koppelt man einmalig mit einem Kopplungscode, den die API ausgibt;
läuft alles auf einer Maschine, koppelt cd-all den Controller nach der Ersteinrichtung mit einem
Kopplungscode aus dem Browser. Der Controller startet nur
Container aktivierter Apps, jeweils unter dem eigenen Systembenutzer der App. Er selbst läuft
als root, weil er diese Benutzer anlegen muss. Deshalb bleibt sein Code so klein wie möglich.

**Verschlüsselung.**

| Strecke oder Ort | Verfahren |
|---|---|
| Browser ↔ Apache | TLS 1.3, ausschließlich AES-256-GCM |
| Browser ↔ API | zusätzlich Sitzungsschlüssel und AES-256-GCM (siehe Sitzung, Schritt 4) |
| Browser ↔ Dienst | Ende zu Ende pro Kanal zwischen Shell und Controller: Schlüsselaustausch nach Noise, AES-256-GCM; die API sieht nur verschlüsselte Daten |
| Apache ↔ API (getrennte Server) | TLS 1.3 mit AES-256-GCM; Apache bietet der API nur diese Verschlüsselung an und prüft das Zertifikat der API gegen deren Fingerabdruck (aus der Vertrauensliste, vorher aus ulh) |
| API ↔ Controller | Tunnel wie bei einem VPN nach dem Noise-Protokoll, auf dem auch WireGuard aufbaut: AES-256-GCM, beide Seiten prüfen gegenseitig ihre Schlüssel. Außen herum zusätzlich TLS, damit der Tunnel durch Firewalls und Proxys kommt, geprüft gegen den Fingerabdruck der API; die Echtheit sichert Noise. |
| API ↔ MariaDB | TLS; MariaDB nimmt nur verschlüsselte Verbindungen an; API und Controller prüfen das Zertifikat gegen die CA der Installation |
| Datenbankknoten untereinander | TLS für die Galera-Replikation |
| MariaDB | eingebaute Verschlüsselung von MariaDB, AES-256 |
| SQLite (API auf dem Pi, Controller) | ganze Datei mit AES-256 verschlüsselt (XTS) |
| Daten der Apps | verschlüsselter Datenordner pro App (4.6) |
| Kauf-Apps | pro App AES-256; der Schlüssel steckt in der Lizenz, verschlüsselt mit dem öffentlichen Schlüssel der Installation (4.4) |
| Geheimnisse in der Datenbank | zusätzlich von der API mit eigenem Schlüssel verschlüsselt, etwa TOTP-Geheimnisse und Zugangsschlüssel zu Stores. So bleiben sie auch in einer anderen Datenbank oder in einer Sicherung geschützt. |
| Asymmetrisch | Passkeys, Passwortschlüssel, Sitzungszertifikate, Signaturen von Katalogen, Lizenzen, Programmdateien und Updates, Dauerfreigaben, Vertrauensliste, Schlüssel der Kauf-Apps, Schlüsselaustausch im Tunnel und Ende zu Ende |

**Zertifikate für die Webseite.** Das ulh-Skript des Webinterface bietet drei Wege an:

- Let's Encrypt über `mod_md`, das in Apache schon eingebaut ist. Dafür braucht es einen
  öffentlichen Namen.
- Ein selbst signiertes Zertifikat. Damit warnt der Browser beim ersten Aufruf, und die
  Anmeldung läuft mit Passwort. Passkeys gehen erst, wenn das Zertifikat auf jedem Gerät als
  vertrauenswürdig eingetragen ist.
- Import eines Zertifikats von einer anderen Zertifizierungsstelle.

Die CirroDesk-Zertifizierungsstelle wird eine eigene App und direkt nach dem Kern gebaut
(Teilprojekt 2). Thomas: Sie ist ein Grund, CirroDesk überhaupt zu bauen. Mit ihr wird der Umstieg
vom Passwort auf Passkeys im Heimnetz zu ein paar Klicks.

**Folge für Passkeys:** Sie funktionieren nur, wenn CirroDesk über einen Namen statt einer IP-Adresse
aufgerufen wird und der Browser dem Zertifikat vertraut. Das ulh-Skript fragt deshalb nach dem
Namen. Fehlt eins von beiden, bleibt es bei der Anmeldung mit Passwort.

**Browser.** Das Webinterface läuft nur über HTTPS. Eine strenge Sicherheitsrichtlinie (CSP)
verbietet fremde Skripte und Code direkt in der HTML-Seite. Das eingebettete Skript aus dem
Prototyp kommt deshalb in eigene Dateien. Die Apps sind abgeschottet wie in 4.4.

**Protokoll.** Alle Anmeldungen und Fehlversuche, alle Änderungen an Benutzern, Rechten, Apps,
Stores und Lizenzen, jede Root-Aufgabe mit ihrer Unterschrift und jedes Öffnen eines Kanals
werden mit Zeit und Benutzer in der Datenbank festgehalten. Administratoren sehen das Protokoll
in der App Benutzer & Rechte.

**Grenzen.**

- Wer CirroDesk selbst umbaut, kann Lizenzprüfung und Verschlüsselung der Kauf-Apps umgehen (4.4).
- Die API entscheidet weiterhin über die Rechte bei Aufgaben ohne root. Eine übernommene API
  könnte einem echten Benutzer also etwas erlauben, was seine Rechte nicht hergeben, und sie
  sieht, wer wann welchen Dienst aufruft. Den Inhalt sieht sie nicht, und als Benutzer oder
  Controller ausgeben kann sie sich nicht. In der Stufe Hardcore kann sie gar nichts mehr
  auslösen (offene Frage 4, abgestimmt am 19.09.2026).
- Wer den Webserver übernimmt, der die Shell ausliefert, kann einem angemeldeten Benutzer
  veränderten Code unterschieben und dessen Sitzungsschlüssel benutzen, solange die Sitzung
  offen ist. Neuen Geräten könnte er außerdem einen falschen Admin-Schlüssel ausliefern. Dagegen
  helfen die strenge CSP, ein gehärteter Webserver, kurze Sitzungen und die erneute
  Bestätigung: Was bestätigt werden muss, geht ohne den Benutzer nicht.
- Die Oberfläche einer Store-App darf jeder Store der Vertrauensliste belegen, dessen Katalog die
  App in dieser Version mit dieser Prüfsumme führt. Eine übernommene API kann deshalb zusammen
  mit einem feindlichen Store, den der Admin selbst eingetragen hat, einer App eines anderen
  Stores eine fremde Oberfläche unterschieben. Stores trägt man also nur ein, wenn man ihnen so
  weit traut wie der Software, die man von dort installiert. Eine festere Bindung kommt mit dem
  Sicherheitsdurchgang (Plan 7).
- Welche Version einer App installiert ist, erfährt die Shell von der API. Eine übernommene API
  kann ihr daher eine ältere, aber signierte Oberfläche zeigen, nie eine, die niemand für diese
  App signiert hat. Eine Sperre gegen ältere Versionen in der Shell gibt es nicht, weil der
  Controller ein fehlgeschlagenes Update selbst auf die vorige Version zurücksetzt.
- Beim ersten Aufruf mit einem nicht vertrauenswürdigen Zertifikat kann ein Angreifer im selben
  Netz dem Browser eine eigene Shell ausliefern. Gegen sie helfen die MACs der Ersteinrichtung
  nicht, denn sie liest den Einmal-Code beim Tippen mit. Die Ersteinrichtung macht man deshalb in
  einem Netz, dem man traut, oder gleich mit einem vertrauenswürdigen Zertifikat.
- Mit Passwort-Anmeldung ohne vertrauenswürdiges Zertifikat warnt der Browser beim ersten
  Aufruf, und ein Angreifer im selben Netz könnte sich dazwischenschalten. Ein Passwort lässt
  sich außerdem leichter erraten oder abgreifen als ein Stick. Deshalb der dauerhafte Hinweis
  auf den Umstieg zu Passkeys.

### 4.6 Datenbank, Installation, Fehler, Tests (Abschnitt 5, abgestimmt)

**Datenbank.**

- **MariaDB ist der Standard**, als Galera-Cluster mit mindestens drei gleichberechtigten
  Knoten oder, bei kleinen Installationen, als einzelner Server. In der Konfiguration der API
  steht die Liste der Knoten. Die API verteilt die Last, weicht bei einem Ausfall auf einen
  anderen Knoten aus und wiederholt eine Transaktion, wenn Galera sie wegen eines
  gleichzeitigen Schreibzugriffs abweist. Mindestens drei Knoten braucht es, damit der Cluster
  bei einem Ausfall entscheiden kann, welcher Teil weiterarbeiten darf.
- Die Verbindungen laufen über TLS, die Daten liegen mit der eingebauten Verschlüsselung von
  MariaDB verschlüsselt (AES-256), Geheimnisse verschlüsselt die API zusätzlich selbst.
- Die API arbeitet mit einem Datenbankkonto, das nur Daten lesen und schreiben darf. Tabellen
  anlegen oder ändern darf nur ein eigenes Konto für Migrationen. Das benutzen nur die
  Installation über ulh und beim Update genau ein Controller mit der Rolle `db` (4.8); nur dort
  steht der Zugang in `controller.json`.
- **SQLite** gibt es an drei Stellen, jeweils mit AES-256 verschlüsselt:
  1. **Alles auf einem Pi:** Wer bei der Installation keinen Datenbankserver will, bekommt
     SQLite statt MariaDB und spart damit Ressourcen.
  2. **Beim Controller auf jedem Server:** Dort liegt alles, was der Server braucht, um ohne
     API weiterzulaufen: Kopplung, die Vertrauensliste, die installierten Apps
     und deren Einstellungen, zum Beispiel die Regeln einer Firewall.
  3. **Für Apps:** Die Dienste einer App dürfen ihre Daten in SQLite ablegen.
- **Portables SQL:** nur SQL, das alle fünf Systeme verstehen, damit Teilprojekt 4 nichts
  umbauen muss. IDs erzeugt die Anwendung, Zeitstempel sind Zahlen, SQLite-eigene Funktionen
  gibt es nicht. Änderungen am Aufbau laufen über nummerierte Migrationen.
- **Tabellen der API:** Benutzer, Rollen, Rechte, Schlüssel (Passkeys, Sticks und Passwortschlüssel), TOTP (verschlüsselt), Sitzungen,
  Apps, Dienste, Controller, Vertrauensliste (Kopie), Bestätigungsstufen und ihre Listen,
  Stores, Lizenzen, Einstellungen, Protokoll.
- **Verschlüsselte App-Daten:** Damit auch die SQLite-Dateien der Apps verschlüsselt sind, egal
  in welcher Sprache ein Dienst geschrieben ist, stellt der Controller jeder App einen eigenen
  Datenordner bereit, verschlüsselt ihn und bindet ihn in den Container der App ein.
  Vorschlag: fscrypt, die Ordnerverschlüsselung des Linux-Kernels (AES-256-XTS). Im Plan zu
  prüfen, ob das auf allen Zielsystemen geht; sonst ein verschlüsselter Container pro App.
- **Startaktion:** Eine App kann im Manifest eine Startaktion angeben. Der Controller ruft sie
  nach jedem Start selbst auf, auch ohne API. So setzt zum Beispiel eine Firewall ihre Regeln
  nach einem Neustart wieder.

**Regeln für sicheres Programmieren, verbindlich für alle vier Teile.**

- **SQL nur mit Platzhaltern.** Keine Abfrage wird aus Eingaben zusammengesetzt. Tabellen- und
  Spaltennamen stammen nur aus festen Listen.
- **Programme ohne Shell starten.** Der Controller ruft Dienste direkt mit einer Liste von
  Argumenten auf, nie über `sh -c`.
- **Jede Eingabe von außen wird geprüft,** bevor damit irgendetwas passiert: Typ, Länge,
  erlaubte Werte. Unbekannte Felder werden abgelehnt.
- **Nichts, was von außen kommt, wird als HTML eingefügt.** Genau diesen Fehler hat das
  Terminal im Prototyp, im Kern gibt es ihn nicht mehr.
- **Pakete werden sicher entpackt:** keine absoluten Pfade, kein `..`, keine symbolischen
  Links, feste Größengrenzen.
- **Überall gelten Obergrenzen:** für die Nachrichtengröße, die Zahl der Kanäle pro Sitzung und
  die Anmeldeversuche.
- **Kryptografie kommt nur aus der Standardbibliothek von Go und aus geprüften
  Fremdbibliotheken,** nichts ist selbst gebaut.
- **Geheimnisse landen nie im Log.**
- **So prüfen wir das:** Jeder Parser (Protokoll, Manifest, Katalog, Lizenz, Passkey-Daten)
  wird mit dem eingebauten Fuzzing von Go getestet, also mit Massen zufälliger und kaputter
  Eingaben. Den Fremdcode prüft `govulncheck`, ein Werkzeug des Go-Teams, auf bekannte
  Sicherheitslücken. Als Prüfliste für Reviews dient der OWASP ASVS.

**Installation über ulh.**

- Für jeden der vier Teile gibt es ulh-Skripte zum Installieren, Konfigurieren und
  Deinstallieren, dazu eines für „alles auf einem Pi". Dank `answer.yaml` laufen sie auch ohne
  Rückfragen.
- Die Skripte erledigen das Zertifikat (die drei Wege aus 4.5), den MariaDB-Galera-Cluster mit TLS
  und Verschlüsselung, die Lastverteilung in Apache, Podman auf den Servern mit Diensten, das
  Schlüsselpaar der Installation und die Kopplung von Controllern und weiteren API-Servern. Am Ende zeigen sie den Einmal-Code für den ersten Admin an.
- Programmdateien lädt ein Skript nur herunter, wenn ihre Signatur stimmt.
- Die Skripte liegen direkt im öffentlichen ulh-Repo (`scripts/cd-*.sh`, Einträge in dessen
  `config.yaml`), auch solange CirroDesk privat ist (Entscheidung vom 21.09.2026).
- Updates spielt danach der Controller ein (4.8). ulh bleibt der Notweg, falls CirroDesk selbst nicht
  mehr startet.

**Fehlerbehandlung.**

- Ein Fehler läuft Station für Station zurück: vom Exit-Code des Dienstes über Controller, API
  und Shell bis zur App. Die App bekommt eine klare Meldung, zum Beispiel „keine
  Berechtigung", „Dienst nicht erreichbar" oder „Dienst mit Code 2 beendet".
- Ist ein Controller nicht erreichbar, zeigt die Shell seine Apps gleich als „nicht
  erreichbar" an.
- Bricht eine Verbindung ab, bauen Shell und Controller sie selbst wieder auf, mit wachsenden
  Pausen zwischen den Versuchen. Offene Kanäle gehen dabei verloren, ein Terminal muss man neu
  öffnen.
- Jeder Auftrag hat ein Zeitlimit, standardmäßig 30 Sekunden, im Manifest änderbar. Für offene
  Datenströme wie ein Terminal gilt es nicht.
- Die API startet nur, wenn Datenbank und Schlüssel in Ordnung sind. Sonst bricht sie mit einer
  klaren Meldung ab, statt nur halb zu laufen.

**Tests.**

- Go-Tests für Protokoll, Rechteprüfung, Kryptografie (Sitzungszertifikate,
  Root-Unterschriften, Tunnel, Ende zu Ende, Vertrauensliste, Kauf-Apps) und Datenbank. Alle Datenbanktests laufen gegen
  MariaDB und gegen SQLite.
- Ein Gesamttest startet API, Controller und einen Test-Dienst und spielt das Erfolgskriterium
  durch (4.1). Er enthält auch Angriffe: eingeschleustes SQL, gefälschte Unterschriften, wieder
  eingespielte alte Nachrichten, eine gekaufte App, die eine fremde Installation öffnen will, eine
  untergeschobene Oberfläche, ein Mann in der Mitte zwischen Apache und API bei der
  Ersteinrichtung (fremdes Angebot, fremde Fassung 1) und ein Update, das mehr Rechte verlangt, als
  die App beim Aktivieren bekam.
- Der Gesamttest läuft einmal verteilt auf sieben Servern und einmal komplett auf einem Pi.
- Ausfall: Eine API und ein Datenbankknoten werden im laufenden Betrieb abgeschaltet.
- Deinstallieren: Mit „Daten aufheben" und späterer Neuinstallation sind die Daten wieder da,
  mit „Daten löschen" ist der Speicher frei.
- Updates: automatisches Update, Zurücknehmen eines kaputten Updates, Ablehnen einer älteren
  Version und die Reihenfolge über alle Server.
- Ende zu Ende und Container: Ein Mitschnitt auf dem API-Server zeigt nur verschlüsselte Daten,
  eine manipulierte oder ältere Vertrauensliste wird abgelehnt, und ein Container kommt weder
  ins Netz noch an Dateien außerhalb seines Ordners.
- Passkeys testen wir mit einem simulierten Passkey, dafür braucht es keinen echten Stick.
- Zusätzlich prüft der Gesamttest die Anmeldung mit echten Sticks: YubiKey 5 NFC und
  Nitrokey 3 NFC, jeweils mit PIN, per USB und per NFC.
- Passwort-Anmeldung: mit Passwort und TOTP anmelden, dann auf Passkey umstellen. Ein
  Mitschnitt zeigt, dass das Passwort den Browser nie verlässt.
- Das Webinterface prüfen wir automatisch mit Playwright in den Engines von Chrome, Firefox und
  Safari. Playwright kommt per npm, aber streng abgegrenzt: nur im Ordner `apps/web/tests/`, mit
  festgeschriebenen Versionen, nur auf Test-Servern und nie nötig, um CirroDesk zu bauen oder
  laufen zu lassen. Thomas: „zum Testen unserer Software darfst du bauen was du willst. solange
  der core davon nicht betroffen wird".

### 4.7 Arbeitsteilung (Abschnitt 6, abgestimmt)

**Rollen.** Ich (die Sitzung auf Thomas' Rechner) bin der **Koordinator**. Vier
Claude-Sitzungen, per Remote Control verbunden, arbeiten je an einem Teil. Jede sitzt auf einem
Server ihres Teils und betreut alle Server, die dazugehören:

| Server | Teil | Ordner | Was dort gebaut wird |
|---|---|---|---|
| Web | Webinterface | `apps/web/` | Desktop, Anmeldung mit Passwort, TOTP oder Passkey, Verschlüsselung im Browser bis zum Dienst, Prüfung der Vertrauensliste, App-Fenster und `cd.js`, die Oberflächen von App-Store, Benutzer & Rechte, Rechner und Terminal, Anzeige und Einstellung der Updates, dazu der PHP-Teil mit der Liste der API-Server |
| API 1 und 2 | API | `apps/server-api/`, `apps/cli/` | Anmeldung mit Passwortschlüssel, TOTP und Passkeys, Sitzungen und Zertifikate, Zusammenspiel mehrerer APIs mit gemeinsamen Schlüsseln, Rechte, Weiterleitung, Tunnel zu den Controllern, Apps, Stores, Lizenzen und Schlüssel der Kauf-Apps, Protokoll, Verteilung der Vertrauensliste und der Updates, das Werkzeug `cd-store` |
| Dienste | Controller | `apps/server-controller/` | Der Controller, der auf allen sieben Servern läuft: Tunnel zu jeder API, Lastverteilung in Apache auf dem Webserver einrichten, Kopplung, Dienste in Podman-Containern starten, Ende-zu-Ende-Verschlüsselung auf Serverseite, Vertrauensliste, Root-Unterschriften und Dauerfreigaben prüfen, Kauf-Apps entschlüsseln, lokaler Zustand in SQLite, verschlüsselte App-Datenordner, Startaktionen, Updates einspielen und zurücknehmen, dazu der Dienst „virtuelles Terminal" |
| DB 1 bis 3 | Datenbank | `apps/server-db/` | MariaDB-Galera-Cluster auf DB 1 bis 3 einrichten und absichern, Datenzugriff für API und Controller (MariaDB und SQLite), Migrationen, die auch mit der vorigen API-Version funktionieren, Verschlüsselung der Geheimnisse |

Jeder Teil schreibt auch sein eigenes ulh-Skript, im ulh-Repo unter `scripts/cd-<teil>.sh`.

**Zuerst die Verträge.** Bevor jemand baut, legt der Koordinator die Schnittstellen schriftlich
in `shared/` fest, und Thomas gibt sie frei:

1. Webinterface ↔ API
2. API ↔ Controller
3. Controller ↔ Dienst im Container
4. API und Controller ↔ Datenbank, als Go-Schnittstelle
5. App-Paket, Store-Katalog und Lizenz, samt Verschlüsselung der Kauf-Apps, dazu CirroDesk-Updates
   und Dauerfreigaben
6. ulh-Konventionen und Konfiguration: Pfade, Dienste, Ports, `answer.yaml`, die Listen der
   API-Server und Datenbankknoten
7. Vertrauensliste und Ende-zu-Ende-Verschlüsselung zwischen Browser und Controller

Zu jedem Vertrag gibt es Testdaten, zum Beispiel Beispielnachrichten und Beispielunterschriften.
Beide Seiten testen unabhängig dagegen, so muss niemand auf den anderen warten.

**Eigene Anweisungen.** Jeder Ordner bekommt eine eigene `CLAUDE.md`: die Aufgabe, welche Ordner
dem Teil gehören, welche Verträge gelten, die Sicherheitsregeln aus 4.6, wie getestet wird,
wann der Teil fertig ist und was tabu ist, also fremde Ordner und das Ändern von Verträgen.

**Abstimmung.**

- Die Sitzungen schicken sich gegenseitig Nachrichten. Fragen an einen Nachbarn gehen direkt
  an dessen Sitzung, Fragen zu einem Vertrag an den Koordinator.
- Einen Vertrag ändert nur der Koordinator, und alle vier erfahren es sofort.
- Was nicht im Repo steht, gilt nicht. Jede Entscheidung kommt ins Entscheidungsprotokoll.
- Jeder Teil arbeitet auf einem eigenen Branch und liefert per Pull Request. Der Koordinator
  prüft jeden Pull Request auf Vertrag und Sicherheit und führt ihn dann zusammen.

**Ablauf.**

1. Der Koordinator schreibt Verträge, Anweisungen und das Grundgerüst, Thomas gibt frei.
2. Die vier Teile werden parallel gebaut, jeder gegen die Testdaten.
3. Alle vier Teile laufen zusammen auf den sieben Servern, dann folgt der verteilte Gesamttest.
4. Alles läuft auf einem einzigen Pi mit SQLite, dort folgt der zweite Gesamttest.
5. Zum Schluss ein Sicherheitsdurchgang: Fuzzing, Angriffe und ein Review nach dem OWASP ASVS.

**Voraussetzungen von Thomas, wenn es losgeht:** sieben Server mit Debian oder Ubuntu, VMs
genügen, etwa auf Proxmox: Web, API 1, API 2, DB 1, DB 2, DB 3 und Dienste. Sie müssen sich
gegenseitig im Netz erreichen, und jeder braucht Zugriff auf das Repo. Die vier Sitzungen
laufen auf Web, API 1, DB 1 und Dienste und sind per Remote Control verbunden. Für Schritt 4
kommt ein Pi dazu, und für den Test je ein YubiKey 5 NFC und ein Nitrokey 3 NFC.

### 4.8 Updates (am 19.09.2026 abgestimmt)

**Vorgabe von Thomas:** Alle Teile unterstützen Autoupdate: Webinterface, API,
Server-Controller, Datenbank und Apps.

| Teil | Wer aktualisiert | Woher kommt das Update |
|---|---|---|
| Webinterface, API, Controller | der Controller auf dem jeweiligen Server | CirroDesk-Updates, signiert mit dem Release-Schlüssel von CirroDesk |
| Datenbank | Die Migrationen gehören zur jeweiligen API-Version. Der Controller spielt sie ein, bevor die neue API startet. | kommt mit dem API-Update |
| Apps (Oberfläche und Dienste) | API und Controller | aus dem jeweiligen Store, vom Store signiert |
| Apache, PHP, MariaDB und das übrige System | der Controller über apt | Paketquellen von Debian und Ubuntu, dort signiert |

Vorschlag, im Plan festzulegen: CirroDesk-Updates kommen über den globalen Store als eigener,
signierter Katalog.

**Drei Modi, pro Teil und pro App einstellbar:**

- **Automatisch (Standard):** Das Update wird heruntergeladen, geprüft und selbst installiert,
  nachts in einem festen Wartungsfenster.
- **Halbautomatisch:** Das Update wird vorab heruntergeladen und geprüft, installiert wird es
  per Klick.
- **Nur Benachrichtigung:** CirroDesk meldet nur, dass es ein Update gibt. Ein Klick lädt es
  herunter und installiert es.

**Dauerfreigabe.** Ein Update ist eine Root-Aufgabe, und nachts ist niemand da, der
unterschreiben könnte. Deshalb unterschreibt der Admin einmal eine Dauerfreigabe, wenn er
„automatisch" einstellt: „Updates für diesen Teil, die mit diesem Schlüssel signiert sind,
dürfen selbst installiert werden." Die Freigabe liegt beim Controller. Er installiert nur
Updates, die mit genau diesem Schlüssel signiert und neuer als die installierte Version sind.
Die API allein kann also weiterhin nichts unterschieben. Bei der Ersteinrichtung unterschreibt
der erste Admin diese Freigaben für CirroDesk selbst, deshalb ist „automatisch" von Anfang an aktiv.
Neue Rechte deckt die Freigabe nicht: Verlangt eine neue Version mehr (`needs`), spielt der
Controller sie weder automatisch noch per Klick ein; der Admin aktiviert sie neu.

**Sicher zurück.** Bei jedem Update bleibt die vorige Version erhalten. Startet der
aktualisierte Teil nicht sauber, stellt der Controller selbst die alte Version wieder her. Eine
ältere Version als die installierte wird sonst nie eingespielt, damit niemand eine Version mit
bekannter Sicherheitslücke zurückbringen kann.

**Reihenfolge.** Die API verteilt ein CirroDesk-Update Schritt für Schritt: erst die Datenbank, dann
die APIs, dann die Controller, zuletzt das Webinterface. Der nächste Schritt beginnt erst, wenn
der vorige läuft. APIs und Datenbankknoten kommen nacheinander dran, damit immer einer läuft;
so bleibt CirroDesk während des Updates erreichbar. Dafür versteht jeder Teil auch die vorige
Version der Verträge, und jede Migration lässt die vorige API-Version weiterlaufen.
Den Ablauf steuert immer nur eine API; welche, regelt eine
Sperre in der Datenbank.

**Folgen.**

- Auf jedem Server läuft ein Controller, im Kern also sieben.
- Der Release-Schlüssel, mit dem CirroDesk-Updates signiert werden, ist der wichtigste Schlüssel
  überhaupt: Wer ihn hat, kann Code auf alle Installationen mit Autoupdate bringen. Er liegt
  deshalb auf einem Hardware-Stick und nie auf einem Server.
- ulh bleibt für Installation, Konfiguration und Deinstallation zuständig und ist der Notweg,
  falls CirroDesk selbst nicht mehr startet.

## 5. Offene Fragen

**Für den Kern:** alle fünf entschieden.

1. **Lizenz von CirroDesk:** entschieden am 19.09.2026, siehe Kapitel 2.
2. **App-Updates:** entschieden am 19.09.2026, Autoupdate für alle Teile (4.8).
3. **Erneute Bestätigung:** entschieden am 19.09.2026, einstellbar in vier Stufen mit
   eigenen Listen (4.5).
4. **Die zwei Restrisiken:** entschieden am 19.09.2026, Variante B und
   Ende-zu-Ende-Verschlüsselung (4.5).
5. **Testwerkzeuge:** entschieden am 19.09.2026. Für Tests ist alles erlaubt, auch npm,
   solange CirroDesk selbst nicht davon abhängt (4.6).

**Für spätere Teilprojekte:**

6. **Mehrere APIs:** entschieden am 19.09.2026, Lastverteilung mit Ausfallsicherheit, schon im
   Kern (4.2).
7. Teilprojekt 5: Ist mit „Controller für Tablet und Handy" eine zweite Oberfläche gemeint? Das
   ist bisher nur angenommen.
8. Den privaten Schlüssel der Installation im TPM-Chip ablegen, wo einer vorhanden ist, damit
   er sich nicht kopieren lässt (4.4).
9. Teilprojekt 7: Thomas' Projekt `ulh` auch als Grundlage für Dienste nutzen, die Server
   einrichten (Skripte für alle Distributionen, `answer.yaml` für Läufe ohne Rückfragen)?
10. LXC als zweite Container-Laufzeit einbauen, sobald eine App ein komplettes System braucht,
    etwa der AD-Server (4.3).
11. Teilprojekt 2: Let's Encrypt über eine DNS-Prüfung für Installationen mit eigener Domain,
    die von außen nicht erreichbar sind, und ein eigener Namensdienst von CirroDesk wie `synology.me`
    bei Synology.

## 6. Entscheidungsprotokoll

| Datum | Entscheidung |
|---|---|
| 18.09.2026 | Repo `sorglos-it/nextgencloud`, privat. Prototyp `W:\ngc\index.html` unverändert als `prototype/index.html`. |
| 18.09.2026 | Zielbild (Kapitel 1) und Zerlegung in Teilprojekte (Kapitel 3) |
| 18.09.2026 | App-Modell: Die API führt nie App-Code aus. Grundsatz „wir bauen nur die Pipeline". |
| 18.09.2026 | Webinterface im Webserver, API und Controller als eigene, dauerhaft laufende Dienste |
| 18.09.2026 | Go für API und Controller |
| 18.09.2026 | PHP nur für das Webinterface selbst, App-Oberflächen nur HTML, CSS, JS |
| 18.09.2026 | Abschnitt 1 (Überblick) und Abschnitt 2 (Pipeline) abgestimmt |
| 18.09.2026 | App-Store als erste App mit mehreren Quellen und globalem Store. Die Serverseite wird Teilprojekt 5. Abschnitt 3 abgestimmt. |
| 18.09.2026 | Sicherheit: AES-256, Passkeys und YubiKey Pflicht, signierte Root-Aufgaben, Sitzungszertifikate. Der private Client-Schlüssel entsteht im Browser. Abschnitt 4 abgestimmt. |
| 18.09.2026 | NGC-Zertifizierungsstelle als eigene App (Teilprojekt 6). USB-/NFC-Sticks: FIDO2 im Kern, PIV mit der Zertifizierungsstelle. |
| 19.09.2026 | Vorgabe Thomas: nur Debian und Ubuntu, jeweils amd64 und arm64 (damit auch auf dem Pi). Windows höchstens vorsehen, auf keinen Fall umsetzen. |
| 19.09.2026 | Vorgabe Thomas: „sehr, sehr viel Sicherheit" — SQL-Injection und Ähnliches von Anfang an verhindern. |
| 19.09.2026 | Vorgabe Thomas: MariaDB ist die Standard-Datenbank (lokal oder auf einem anderen Server). SQLite steht Apps zur Verfügung, liegt beim Controller für alles, was ein Server ohne API zum Weiterlaufen braucht (Beispiel Firewall), und ersetzt MariaDB, wenn alles auf einem Pi laufen soll. |
| 19.09.2026 | Vorgabe Thomas: Webinterface, API, Server-Controller und Datenbank werden eigene Arbeitspakete mit eigenen Anweisungen. Vier Claude-Sitzungen bauen sie gleichzeitig auf vier Servern (Remote Control) und stimmen sich ab, damit die Teile wirklich getrennt funktionieren. |
| 19.09.2026 | Vorgabe Thomas: Installation, Konfiguration und Deinstallation laufen über ulh. |
| 19.09.2026 | Abschnitt 5 abgestimmt: Plattformen, Datenbank, Regeln für sicheres Programmieren, Installation über ulh (Skripte im NGC-Repo unter `ulh/`, solange es privat ist), Fehlerbehandlung, Tests |
| 19.09.2026 | Abschnitt 6 abgestimmt: Koordinator und vier Sitzungen, Verträge zuerst, eigene `CLAUDE.md` je Teil, Branch und Pull Request je Teil. Der Kern läuft damit von Anfang an verteilt, Teilprojekt 2 umfasst nur noch mehrere APIs, Datenbanken und Controller. |
| 19.09.2026 | Beim Ausformulieren ergänzt und von Thomas bestätigt: Erfolgskriterium 7 (Server läuft ohne API weiter), TLS mit AES-256 zwischen Apache und API, verschlüsselter Datenordner pro App, Startaktion im Manifest |
| 19.09.2026 | Idee Thomas, aufgenommen: Kauf-Apps werden für die kaufende Installation verschlüsselt. Nur deren API und Controller können sie öffnen (4.4). |
| 19.09.2026 | Lizenz: AGPL-3.0 für NGC, MIT für `ngc.js` und die Verträge (offene Frage 1) |
| 19.09.2026 | Vorgabe Thomas: Alle Teile unterstützen Autoupdate — Webinterface, API, Server-Controller, Datenbank und Apps. Modi: automatisch (Standard), halbautomatisch (per Klick) oder nur Benachrichtigung und dann Klick. |
| 19.09.2026 | Update-Konzept abgestimmt (4.8): Controller auf jedem Server spielt Updates ein, Dauerfreigabe des Admins für den Modus „automatisch", Rücknahme bei Fehlschlag, keine älteren Versionen, Reihenfolge Datenbank → API → Controller → Webinterface, Release-Schlüssel auf einem Hardware-Stick |
| 19.09.2026 | Erneute Passkey-Bestätigung einstellbar (offene Frage 3): Stufen Aus, Kritisch (Standard), Root und Hardcore pro Rolle, dazu eigene Black- und Whitelist; Änderungen daran verlangen immer den Passkey (4.5) |
| 19.09.2026 | Offene Frage 4, Variante B: In der Stufe Hardcore prüft der Controller jede Aufgabe selbst, nicht nur Root-Aufgaben. |
| 19.09.2026 | Vorgabe Thomas: Verschlüsselung vom Browser bis direkt zum Dienst kommt in den Kern, „nicht später. jetzt." Ausgearbeitet in 4.5. |
| 19.09.2026 | Vorgabe Thomas: Die Dienste der Apps laufen als einzelne Container („docker/lxc"). Ausgearbeitet in 4.3. |
| 19.09.2026 | Container mit Podman, jeder unter dem Systembenutzer seiner App. LXC bleibt vorbehalten und lässt sich jederzeit als zweite Laufzeit einbauen. Die Vertrauensliste, von einem Admin mit Passkey unterschrieben, ist der gemeinsame Anker für Browser und Controller. |
| 19.09.2026 | Offene Frage 5: Für Tests ist alles erlaubt, auch npm (Playwright in `tests/browser/`), solange NGC selbst nicht davon abhängt. |
| 19.09.2026 | Vorgabe Thomas zu 4.2: In der PHP-Konfiguration des Webinterface stehen mehrere Server (IP-Adressen), auf denen die API läuft, mit Lastverteilung über diese Server. Dasselbe für die Datenbank. Ausgearbeitet in 4.2 und 4.6. |
| 19.09.2026 | Lastverteilung für API und Datenbank schon im Kern (Variante A). Der verteilte Test läuft auf sieben Servern: Web, API 1 und 2, DB 1 bis 3 (MariaDB Galera) und Dienste. Es bleibt bei vier Claude-Sitzungen. |
| 19.09.2026 | Vorgabe Thomas zu 4.4: Apps lassen sich deinstallieren, um Speicher freizugeben. Dabei wählt man „Daten löschen" oder „Daten aufheben" für eine spätere Neuinstallation. |
| 19.09.2026 | Vorgabe Thomas zu 4.5: YubiKey 5 NFC und Nitrokey 3 NFC müssen als Anmeldung mit PIN funktionieren. Die PIN ist immer Pflicht, der Gesamttest prüft beide mit echten Sticks. |
| 19.09.2026 | Vorgabe Thomas: Im Heimnetz ohne vertrauenswürdiges Zertifikat beginnt NGC mit Benutzer und Passwort, TOTP lässt sich dazuschalten, und man stellt auf Passkeys um, sobald es geht. Eine Zertifizierungsstellen-App ist ein Grund, NGC überhaupt zu bauen. Ausgearbeitet in 4.5. |
| 19.09.2026 | Anmeldung in zwei Stufen abgestimmt: Benutzer und Passwort mit Passwortschlüssel im Browser und zuschaltbarem TOTP, Umstieg auf Passkeys pro Benutzer oder Rolle. Die Zertifizierungsstellen-App rückt direkt hinter den Kern (Teilprojekt 2, vorher 6), die übrigen Teilprojekte rücken eins nach. |
| 19.09.2026 | Entwurf von Thomas freigegeben, einschließlich der sechs beim Ausformulieren ergänzten Stellen: Fassungsnummern der Vertrauensliste, zweiter eigener Schlüssel ohne Admin, Prüfung der Benutzersitzung bei jedem Kanal, gemeinsame Schlüssel für neue API-Server nur mit Admin-Unterschrift, eine API steuert die Update-Reihenfolge über eine Sperre in der Datenbank, „App samt Daten löschen" in der Stufe Kritisch. |
| 19.09.2026 | Beim Schreiben von Plan 0 geklärt: Der Anker der Vertrauensliste ist Nummer und SHA-256 einer Fassung (damit auch der Admin-Schlüssel), nicht der Schlüssel allein. |
| 19.09.2026 | Beim Schreiben von Plan 0 geklärt: Ein Container je App, also ein Image je App und Architektur (`services/<arch>.tar`); die Dienste sind Programme darin. |
| 19.09.2026 | Beim Schreiben von Plan 0 geklärt: Kern-Apps (`ngc.desktop`, `ngc.users`, `ngc.store`) bedient die API selbst; ihre Kanäle haben keinen eigenen Ende-zu-Ende-Schlüsselaustausch, weil die Sitzung zur API schon so verschlüsselt ist. |
| 19.09.2026 | Beim Schreiben von Plan 0 geklärt: Update-Dateien kommen über Kanäle (`stage`, `install`) zum Controller, nicht über Steuernachrichten; über den Steuerkanal läuft nur der Fortschritt. |
| 19.09.2026 | Beim Schreiben von Plan 0 geklärt: Die Wiederherstellung (Codes, Zurücksetzen durch einen Admin, Notfallbefehl) ist noch kein Vertrag; sie kommt als Vertragsänderung vor Plan 1 des Webinterface. |
| 20.09.2026 | Beim Ausführen von Plan 0 geklärt: Bei der Anmeldung unterschreibt der Benutzer mit Passkey oder Passwortschlüssel das Client-Zertifikat, das der Browser gebaut hat (`sign.PurposeClientCert`); einen eigenen Zweck nur für die Anmeldung gibt es nicht. |
| 20.09.2026 | Beim Ausführen von Plan 0 geklärt: `session.VerifyClient` liefert eine geprüfte Sitzung (`session.Verified`), die nur durch diese Prüfung entsteht. Aufgaben (`task.Input`) nehmen nur eine solche Sitzung an, damit keine ungeprüfte bis zum Controller kommt. |
| 21.09.2026 | Vorgabe Thomas: Die ulh-Skripte für NGC kommen direkt ins öffentliche ulh (`scripts/ngc-*.sh`, Einträge in dessen `config.yaml`), auch solange NGC privat ist. Kein Unterordner in NGC, kein zweites Repo, ulh bleibt unverändert. Ersetzt die Regel „Skripte im NGC-Repo unter `ulh/`" aus Abschnitt 5. |
| 21.09.2026 | Nach der Abschlussprüfung von Plan 0: Ende zu Ende bindet der Prolog zusätzlich SHA-256 der Parameter und SHA-256 der Aufgabe, jeweils genau so, wie sie im OPEN stehen; so kann die API weder Parameter ändern noch eine andere gültige Aufgabe unterschieben. Noise-Nachricht 1 und 2 tragen in allen drei Verwendungen keine Nutzlast (je 48 Byte). |
| 21.09.2026 | Der Controller startet einen Dienst erst, wenn die erste Ende-zu-Ende-Nachricht der Shell entschlüsselt ist; die Shell schickt sie immer, notfalls leer. Ein wieder eingespieltes OPEN bewirkt so nichts. |
| 21.09.2026 | Ende-zu-Ende-Daten laufen in inneren Rahmen (Daten oder Ende); das Ende des Controllers trägt das Ergebnis. Fehlt das Ende, ist der Datenstrom abgeschnitten und das ist ein Fehler; EOF und CLOSE auf der Leitung sind nur Transport. |
| 21.09.2026 | Die API gibt das OPEN des Browsers Byte für Byte an den Controller weiter (`tunnel.Open`, Feld `open`). Ein eigenes Feld für den Benutzer gibt es nicht mehr; der Benutzer eines Kanals kommt nur aus dem geprüften Client-Zertifikat. |
| 21.09.2026 | Die Shell zeigt einen Kopplungscode (und einen Beitrittscode für weitere API-Server) erst, wenn er zu ihrer geprüften Vertrauensliste passt: Anker = ihre neueste Fassung, Schlüssel und Adresse = ein API-Server der Liste. ulh zeigt den Fingerabdruck des Ankers zum Vergleich. |
| 21.09.2026 | Ob eine Aufgabe root braucht oder kritisch ist, entscheidet der Prüfende nur aus geprüften Daten: Kernliste, Manifest und die Parameter der unterschriebenen Aufgabe, nie aus dem OPEN. Ein OPEN mit Aufgabe hat keine eigenen Parameter. |
| 21.09.2026 | Kanäle zu einer App sind Root-Aufgaben, wenn ihr Manifest `root` verlangt. Aktivieren gewährt immer alle `needs` des Manifests oder wird abgelehnt. |
| 21.09.2026 | Die API prüft eine Aufgabe, die sie an einen Controller weiterleitet, vorher selbst, mit dem Ziel-Controller als Node. |
| 21.09.2026 | Neue Fassungen der Vertrauensliste bekommt ein Controller über den Kanal `ngc.users/controller/trust` (ohne Benutzer), der Browser per HTTP und seitenweise; die Steuernachricht `trust` ist nur noch ein Hinweis. |
| 21.09.2026 | Der Browser kennt den Controller, auf dem die Dienste einer App laufen (`DesktopApp.node`), weil Ende zu Ende ihn braucht; die Oberfläche zeigt ihn normalen Benutzern nicht. Ersetzt in 4.3 „Der Browser erfährt nie, auf welchem Server ein Dienst läuft“. |
| 21.09.2026 | Freigabe je Strecke und Richtung, gezählt in Bytes der DATA-Nutzlast, additiv, höchstens 1 MiB offen. Höchstens 64 Kanalnummern je Sitzung und 1024 je Tunnel; eine Nummer zählt, bis sie wieder frei ist, auch beim Schließen. Wer darüber hinausgeht, beendet die Verbindung; ist nur der Tunnel hinter der API voll, antwortet sie dem Browser mit CLOSE E_LIMIT. |
| 21.09.2026 | Das Ergebnis eines Aufrufs sind alle Daten bis zum Ende, höchstens 8 MiB, für alle Apps; prüfen muss das der Empfänger, bei Ende-zu-Ende-Kanälen also die Shell; was der Öffner schicken darf, steht je Kern-Aktion fest. |
| 21.09.2026 | Ohne Benutzer öffnet die API nur drei Kern-Aktionen: `ngc.users/controller/trust`, `ngc.store/controller/stage` und `install`. `install` führt der Controller nur mit Dauerfreigabe aus und nur für eine neuere Version; Ausnahme sind Systempakete (Ziel `system`), die keine NGC-Version tragen. |
| 21.09.2026 | Der globale Store hat die ID `global`, `local` steht für hochgeladene Apps. Die API gibt den globalen Store bei der Ersteinrichtung mit, damit er in Fassung 1 der Vertrauensliste steht. |
| 21.09.2026 | Migrationen spielt beim Update genau ein Controller mit der Rolle `db` ein; nur dort steht der Zugang des Kontos `ngc_migrate` in `controller.json`. Ändert 4.6 („das benutzt nur die Installation über ulh“). |
| 21.09.2026 | Begriffe: Rollen eines Servers (`web`, `api`, `db`, `services`) und Softwareteile (`ngc-web`, `ngc-api`, `ngc-controller`). Release-Dateien und Update-Ziele benennen Softwareteile. |
| 21.09.2026 | JSON von außen ist strikt: keine doppelten oder anders geschriebenen Feldnamen (Go: `encoding/json/v2`, im Browser genauso). Jede Grenze aus den Go-Verträgen gilt auch im JavaScript. |
| 21.09.2026 | Verlangt eine Rolle zusätzlich das Passwort, unterschreibt ein Passwortschlüssel desselben Benutzers dieselben Zertifikat-Bytes (Zweck `clientcert/v1`). „Nur Passkey“ und „Passwort zusätzlich“ zusammen sind unzulässig. |
| 21.09.2026 | Weitere API-Server treten mit einem Beitrittscode `ngc-join:…` bei. Die gemeinsamen Schlüssel übergibt die API erst nach der Unterschrift eines Admins; wie, regelt die API selbst. |
| 21.09.2026 | ulh prüft Programmdateien mit `openssl` (Ed25519 über `ngc/release/v1`, Null-Byte, Nutzlast) und `sha256sum`; dafür installiert es `openssl` und `jq` aus den Paketquellen. |
| 21.09.2026 | Das Protokoll blättert mit Zeit und ID (Hex aus Kleinbuchstaben), damit bei gleicher Zeit kein Eintrag verloren geht. |
| 21.09.2026 | Aus der Prüfung von Plan 0, noch nicht im Protokoll: Der Passwortschlüssel entsteht nur mit Argon2id (kein PBKDF2-Ausweg). Die Grenzen für Passkey-Beweise (`MaxPublic`, `MaxSig`, `MaxRSABits`, `MaxAuthData`, `MaxClientData`) gelten auch im Browser. |
| 21.09.2026 | Kanalnummern: Ein CLOSE wird immer mit CLOSE beantwortet; eine Nummer ist erst wieder frei, wenn CLOSE gesendet und empfangen wurde. Was nach dem eigenen CLOSE für den Kanal noch ankommt, wird verworfen. |
| 21.09.2026 | „Passwort zusätzlich“ prüft die API bei der Anmeldung. Controller verlassen sich auf den Passkey-Beweis im Client-Zertifikat; ein Passwortbeweis geht nicht an die Controller. |
| 21.09.2026 | Vertragsnummern: Zwischen Browser und API steht die Nummer im Pfad (`/api/v1/…`). Neue oder geänderte Felder gibt es nur mit neuer Nummer; die API bedient die aktuelle und die vorige Nummer nebeneinander. Im Tunnel nennt `Hello.Contract` die Nummer, die neuere Seite spricht die Sprache der älteren. |
| 21.09.2026 | `ngc-store` packt und prüft Releases, signiert aber nur Test-Releases mit einer Schlüsseldatei. Der echte Release-Schlüssel bleibt auf dem Hardware-Stick; mit welchem Werkzeug der Stick signiert, wird vor dem ersten Release entschieden. |
| 22.09.2026 | Leere Listen als Ergebnis sendet die API als `[]`, nie als `null`. |
| 22.09.2026 | `hello`, `PairRequest`, `JoinRequest` und die Kopplungs- und Beitrittscodes bleiben über Vertragsnummern hinweg gleich; eine Änderung bekommt einen neuen Nachrichtentyp oder ein neues Präfix. |
| 22.09.2026 | Migrationen: Die API mit der Update-Sperre wählt unter den verbundenen Controllern mit Rolle `db` den mit der kleinsten Node-ID; fällt er aus, den nächsten. |
| 22.09.2026 | ulh installiert nie ein älteres Release als das installierte; dasselbe darf zur Reparatur erneut installiert werden. Das Prüfskript prüft genau die gelisteten Dateien seines Teils und installiert nur diese; eine leere Liste ist ein Fehler. |
| 22.09.2026 | Oberflächen-Pakete (`ui/`) liest die Shell nur in der kanonischen Form, die NGCs Packer schreibt: USTAR, nur Dateien und Ordner, PAX nur mit `path`, feste Tiefen- und Anzahlgrenzen. Alles andere wird abgelehnt, damit Browser und Go genau dasselbe sehen. |
| 22.09.2026 | Kataloge: Das Budget begrenzt auch die Summe der Versionen über alle Apps, damit ein signierter Katalog wenig Speicher kostet. |
| 22.09.2026 | Vorgabe Thomas: Das Repo folgt dem Projektstruktur-Standard. Die Teile liegen unter `apps/`: `web`, `server-api`, `server-controller`, `server-db` und `cli` (das Werkzeug `ngc-store`, gehört zur API). Die Verträge liegen in `shared/` (vorher `contracts/`, Importpfad `github.com/sorglos-it/nextgencloud/shared/…`), Skripte in `tools/` (vorher `scripts/`), der Prototyp in `docs/prototype.html`. Ein Go-Teil hat direkt nur `main.go`, `VERSION` und `CLAUDE.md`, die Logik liegt in `classes/`. Go bleibt ein Modul im Stamm, deshalb bleibt `vendor/` dort: Go verlangt es neben `go.mod` (einzige Ausnahme vom Standard). Webroot ist nur `apps/web/public/`, Fremdcode für den Browser liegt in `apps/web/public/assets/vendor/`, Browser-Tests in `apps/web/tests/`, der Gesamttest kommt als Skript nach `tools/`. Die mitgelieferten Apps haben keinen eigenen Ordner: ihre Oberflächen baut das Webinterface, den Terminal-Dienst der Controller. |
| 22.09.2026 | Nach der zweiten Abschlussprüfung von Plan 0: Kanäle zu `ngc.store/controller/*` mit Aufgabe öffnet die Shell (`core.ShellOpens`), `stage` und `ngc.users/controller/trust` nur die API ohne Benutzer. Auf einem weitergeleiteten `transfer`-Kanal (`activate`) schickt die Shell nur EOF; Kopf und Datei schreibt die API auf der Tunnel-Strecke, dort gilt `MaxIn`. Die API gibt ihre erste GRANT an die Shell erst nach der des Controllers. |
| 22.09.2026 | Jeder API-Server steht mit seiner Tunnel-Adresse in `api.json` (`url`, aus ulh `hostname`). Ein neuer API-Server meldet sich mit Adresse und TLS-Fingerabdruck (`tunnel.JoinRequest`, im MAC); die Shell zeigt wartende API-Server (`ngc.users/pending-api`) mit einem Fingerabdruck über alle Werte (`tunnel.JoinFingerprint`), den der Admin mit der Ausgabe von ulh vergleicht. |
| 22.09.2026 | Ersteinrichtung: Der Einmal-Code geht nie über die Leitung. Die API schickt ihr Angebot (`session.SetupOffer`) mit einem MAC über die genauen Bytes, die Shell Fassung 1 mit einem MAC über deren genaue Bytes, beide mit dem Code als Schlüssel. |
| 22.09.2026 | Jede interne TLS-Strecke prüft ihre Gegenseite, nirgends wird die Prüfung abgeschaltet. MariaDB: eine CA je Installation (ngc-db), als PEM in `db.ca` und `migrate.ca`; ihr privater Schlüssel kommt nie in answer.yaml, Konfiguration oder Repo. API-Server: SHA-256 ihres TLS-Schlüssels (`tls`) in Vertrauensliste, Kopplungs- und Beitrittscodes, `controller.json` und `web.json`; Controller und Apache vertrauen nur ihm (`tunnel.PinnedTLS`, `config.APITrustFile`). Bevor der Controller des Webservers gekoppelt ist, kommen die Fingerabdrücke aus ulh (`api_pins`). |
| 22.09.2026 | Tunnel und Sitzungs-WebSocket: Noise prüft beide Enden; TLS darum trägt nur durch Firewalls und Proxys und wird trotzdem geprüft. „Keine Prüfung abschalten“ heißt: keine Verbindung ohne Prüfung; Go pinnt nur mit `InsecureSkipVerify` zusammen mit `VerifyConnection`, beides setzt `tunnel.PinnedTLS`. |
| 22.09.2026 | Die API gibt bei der Ersteinrichtung den Release-Schlüssel mit (`SetupInfo.releaseKey`); Fassung 1 trägt Dauerfreigaben nur für `ngc-web`, `ngc-api`, `ngc-controller` mit diesem Schlüssel und für `system`. Controller prüfen Releases nur mit ihrem eigenen Release-Schlüssel. |
| 22.09.2026 | `ngc.store/updates` hat eine Zeile je Ziel und Controller, mit der Prüfsumme der dort bereitgelegten Datei (Update per Klick) und dem Schlüssel für Dauerfreigaben. |
| 22.09.2026 | Was die Shell unterschreibt oder vergleicht, rechnet sie selbst aus: Prüfsumme, Manifest und UI-Prüfsumme eines hochgeladenen Pakets, Fingerabdrücke wartender Controller und API-Server. Werte der API dienen nur Anzeige und Abgleich. Zwei Ausnahmen: Die Prüfsumme eines Updates per Klick darf aus der Zeile der API kommen, weil der Controller nur eine Datei installiert, die zur unterschriebenen Aufgabe und zum signierten Release oder Katalogeintrag passt; ein neuer API-Server wird mit den Werten aus `ngc.users/pending-api` eingetragen, weil der Admin den Fingerabdruck, den die Shell über genau diese Werte rechnet, mit der Ausgabe von ulh vergleicht. Schlüssel für Dauerfreigaben kommen nie von der API, sondern aus der geprüften Vertrauensliste. |
| 22.09.2026 | Jede Oberfläche hat eine signierte Prüfsumme über ihr kanonisches ui-tar (`store.PackageUI`): im Katalog je Version (Store) und in `activate` (Admin). Der Controller vergleicht sie beim Aktivieren und Installieren, die Shell prüft das ui-tar vor dem Ausführen gegen den Beweis aus `ngc.desktop/ui-proof` (bei Store-Apps der ganze Katalog, je Store und Fassung zwischengespeichert). So kann eine übernommene API keine Oberfläche unterschieben (4.5: „kann sich in keiner Stufe als Benutzer ausgeben“). Hochgeladene Apps brauchen nach dem Zurücksetzen oder Wechsel des freigebenden Admin-Schlüssels eine neue Aktivierung. |
| 22.09.2026 | HTTP vor dem WebSocket: Methoden und Statuscodes je Pfad, Fehler als CLOSE-JSON (`wire.Error`, `session.HTTPStatus`), neue Codes `E_LOGIN` und `E_LOCKED`; Cookie `ngc_session` mit `Path=/api/; Secure; HttpOnly; SameSite=Strict`, ohne Domain und Max-Age; `GET /api/v1/trust` nur mit Sitzung, 204, wenn nichts Neueres da ist. |
| 22.09.2026 | Signierte Dokumente, die bleiben: Release, Katalog und Lizenz bekommen ein neues Feld nur mit neuem Zweck (…/v2), in der Übergangszeit signiert der Herausgeber beide Fassungen, Leser nehmen die, die sie kennen. Manifeste: neue Felder nur mit `minNgc`. Vertrauensliste: neues Format nur mit neuer Vertragsnummer, wenn alle Controller sie sprechen. |
| 22.09.2026 | ngc-all koppelt seinen Controller nach der Ersteinrichtung mit einem Kopplungscode aus dem Browser (`configure`, `pair_code`). Ersetzt in 4.5 „koppelt das ulh-Skript automatisch“. |
| 22.09.2026 | Ein Ergebnis gilt nur, wenn sein Kanal mit Erfolg endet (CLOSE `ok`, bei Ende zu Ende das Ende des Controllers mit `ok`). |
| 22.09.2026 | Texte für Menschen prüft überall dieselbe Regel (`wire.ValidText`), auch die Meldung eines CLOSE. |
| 22.09.2026 | Einmalwerte in einer geteilten Datenbank räumt die API erst `MaxSkew` nach ihrem Ablauf weg. |
| 22.09.2026 | Die Wiederherstellung (Codes, Zurücksetzen durch einen Admin, Notfallbefehl) kommt wie entschieden nach der Freigabe der Verträge, aber vor den Plänen 1 bis 4. Sie braucht eine eigene Schlüsselart oder eine Ausnahme für Rollen nur mit Passkey, weil die Vertrauensliste dort Passwortschlüssel ablehnt. |
| 22.09.2026 | Kataloge dürfen zusammen höchstens 30.000 Versionen führen (`store.MaxCatalogVersions`, vorher 50.000): Mit der UI-Prüfsumme je Version kostet ein Katalog sonst beim Lesen über 32 MiB. Ein gültiger Katalog passt ohnehin nur mit rund 28.900 Versionen in `sign.MaxPayload`. |
| 22.09.2026 | Welche Zeichen in Texten für Menschen gelten, legen die Unicode-Tabellen von Go fest (Unicode 17.0 mit Go 1.27); die Shell prüft dieselbe Regel Codepunkt für Codepunkt, unbekannte Zeichen gelten als nicht druckbar. Ein Go-Update mit neuen Unicode-Tabellen ist eine Vertragsänderung; `TestValidText` hält es an, bis Doku und Testdaten nachgezogen sind. |
| 22.09.2026 | Die Oberfläche einer Store-App belegt jeder Store der Vertrauensliste, dessen Katalog App, Version und UI-Prüfsumme führt. Eine feste Bindung an den Store über die Aktivierung des Admins ist verworfen: Nach jedem Wechsel des Admin-Schlüssels (etwa ein neues Passwort) müssten sonst alle Apps neu aktiviert werden. Die Grenze steht in 4.5, eine bessere Bindung kommt mit Plan 7. |
| 22.09.2026 | Welche signierte Version einer Oberfläche die Shell ausführt, entscheidet die API; eine unsignierte kann sie nicht unterschieben. Eine Sperre gegen ältere Versionen in der Shell ist verworfen: Sie würde die Version aussperren, auf die der Controller nach einem fehlgeschlagenen Update zurücksetzt. |
| 22.09.2026 | Updates: Gespeichert wird je Ziel nur die Einstellung (`update.<ziel>`: Modus und Zeitfenster); den Stand je Server rechnet die API aus Releases, Katalogen und den Meldungen der Controller aus. |
| 22.09.2026 | Das TLS-Zertifikat einer API ist selbst signiert und 100 Jahre gültig; es trägt kein Vertrauen, das trägt der gepinnte Schlüssel. Erneuert wird es nur mit demselben Schlüssel, ein neuer Schlüssel kommt nur mit neuem Fingerabdruck in der Vertrauensliste. Der Controller mit Rolle `web` vergleicht bei jedem Tunnelaufbau und täglich das Zertifikat, das er über `tunnel.PinnedTLS` bekommt, mit dem in `config.APITrustFile`; weicht es ab (der Schlüssel passt, das prüft der Pin), schreibt er die Datei neu und lädt Apache neu. Für die Installation der API gibt es `store_key` neben `store_url`, beide vorbelegt mit dem offiziellen NGC-Store. |
| 22.09.2026 | Nach der Prüfung von Fixplan 2: Hosts und Adressen haben eine Grammatik und genau eine Schreibweise (`trust.ValidHost`, `trust.ValidHostPort`, `trust.ValidTunnelURL`, `trust.ValidWebURL`, `trust.ValidOrigin`, `trust.ValidStoreURL`): Tunnel `wss://<host>:<port>/tunnel`, hinter Apache `https://<host>:<port>` (abgeleitet mit `trust.WebURL`), Datenbankknoten `<host>:<port>`, Stores `https://<host>[:<port>][/<pfad>]`, Passkey-Herkunft `https://<host>[:<port>]` ohne den Standard-Port 443 (den schreibt kein Browser mit), dazu Paket-, Release- und Shop-URLs des Katalogs `https://<host>[:<port>][/<pfad>][?<abfrage>]` (signierte Download-Links brauchen die Abfrage). Host als DNS-Name in Kleinbuchstaben, IPv4 oder IPv6 nach RFC 5952; alles ASCII, höchstens 256 Byte, bei den Katalog-URLs 512; `trust.ValidHostPort` trägt keine eigene Grenze (bis 259 Byte), deshalb begrenzt `config.MaxField` einen Datenbankknoten. Sie gilt in Vertrauensliste, Codes, Beitrittsanfragen, allen Konfigurationen und den ulh-Skripten (`testdata/ulh/host.sh`, dort ohne IPv6: ein IPv6-Netz erreicht man über den Hostnamen). Grund: Die Werte landen in Konfigurationen anderer Programme. API-Knoten heißen wie ihre Knoten-ID, auch in den Testdaten. |
| 22.09.2026 | `core.DesktopApp.entry` nennt die Seite, mit der die Shell eine App-Oberfläche startet (aus `ui.entry` des Manifests). Sie ist nicht signiert und wählt nur unter den Dateien des geprüften ui-tar. |
| 22.09.2026 | Lizenzen prüfen die Controller selbst (`store.VerifyLicenseFor`: Unterschrift des Stores der App, Installation, App, Form); nur die API prüft den Schlüssel der Installation und die Zahl der Benutzer. Erneuerte Lizenzen bringt die API ohne Benutzer über `ngc.store/controller/license`; ohne Benutzer öffnet sie damit vier Kern-Aktionen (ersetzt „nur drei“ vom 21.09.2026). Nach Ablauf plus Übergangsfrist stoppt der Controller die Dienste, startet keine, lehnt Kanäle mit `E_LICENSE` ab und meldet `unlicensed`; mit einer gültigen Lizenz startet er sie wieder. |
| 22.09.2026 | Ein Update bekommt nie mehr Rechte als beim Aktivieren (`store.Granted` mit `dbapi.App.Grants`) und kommt nur aus dem Katalog des Stores, aus dem die App aktiviert wurde (`dbapi.App.Store`). Eine Zeile mit mehr Rechten steht auf `needsgrants` (`store.UpdateNeedsGrants`) und wird weder per Klick noch automatisch installiert; der Admin aktiviert die neue Version mit den neuen Rechten. Aktivieren einer installierten App ersetzt sie durch dieselbe oder eine neuere Version, nie eine ältere, und behält die Daten. |
| 22.09.2026 | `minNgc` vergleicht `store.SupportsMinNGC`; eine NGC-Version, die keine Release-Version ist (etwa `0.0.0-dev`), gilt als älter als jedes `minNgc`. |
| 22.09.2026 | `ngc.users/nodes` listet die Controller der Vertrauensliste mit Rollen, Online-Zustand, NGC-Version und Architektur aus ihrem `hello` (nicht signiert), damit der Admin das Ziel einer Aktivierung wählt; eine App mit Diensten aktiviert der Controller nur mit Rolle `services`. |
| 22.09.2026 | Apaches Lastverteilung steht in `config.BalancerFile` (`/etc/ngc/apache-apis.conf`); sie schreiben nur ngc-web bei der Installation und danach der Controller mit Rolle `web`, beide aus `web.json`. Die Form legt der Plan des Webinterface als Vorlage in `shared/ulh.md` fest. |
| 22.09.2026 | ngc-api zeigt beim Beitritt den Anker des Beitrittscodes wie ngc-controller beim Koppeln. Nach der Ersteinrichtung koppelt man zuerst den Controller des Webservers: Erst er schreibt `trust-anchor.json`. |
| 22.09.2026 | Vorgabe Thomas: Die Grenze der Ersteinrichtung (Angreifer im selben Netz beim ersten Aufruf ohne vertrauenswürdiges Zertifikat) wird dokumentiert, nicht technisch erzwungen. Empfehlung im Entwurf: in einem Netz einrichten, dem man traut, oder gleich mit einem vertrauenswürdigen Zertifikat (ngc-web bietet Let's Encrypt an). |
| 22.09.2026 | Die Module aus Kapitel 7 sind übernommen. Mit allem, was sie mitbringen, liegen 21 Module und rund 20 MB in `vendor/`; jede Lizenz ist mit der AGPL-3.0 vereinbar, `govulncheck` meldet keine erreichbare Lücke. |
| 23.09.2026 | Vorgabe Thomas: Der Recovery-Modus steht in `docs/recovery-modus.md` und ist verbindlich: Root-Sticks mit Quorum, TPM, verschlüsseltes Datenbank-Volume (LUKS2), signierte Admin-Datensätze, Stufen enterprise, home und test. Er ersetzt den geplanten Vertrag für die Wiederherstellung und die Entscheidung vom 22.09.2026 über einen Notfall-Code aus der Ersteinrichtung. |
| 23.09.2026 | Freigabe Thomas: Vertragsänderung V1.1 — `session.LoginChallenge` nennt je Passkey `credId` **und** `kid`. Ohne die Schlüsselkennung kann ein Browser, der die Vertrauensliste noch nie gesehen hat, den Nachweis nicht bauen; Rollen mit `passkeyOnly` wären ausgesperrt. Gefunden beim Schreiben von Plan 1. |
| 23.09.2026 | Nach einem Neustart startet **der Controller** die Container, nicht systemd. Entwurf 4.3 sagte das Gegenteil; die Verträge kennen keine systemd-Einheit je App, und `tunnel.Status` erwartet den Zustand vom Controller. Der Entwurfstext ist überholt. |
| 23.09.2026 | Entwurf 4.6 zählt Rollen, Rechte, Schlüssel, Vertrauensliste, Stores, Lizenzen und Einstellungen als eigene Tabellen auf; im Vertrag V4 sind das Dokumente (`BlobRights`, `BlobTrust`, `BlobCatalog`, `BlobLicense`, `BlobSetting`). Es gilt der Vertrag. |
| 23.09.2026 | Entwurf 4.8 „NGC-Updates als eigener signierter Katalog“ ist überholt: dafür gibt es `store.Release` mit eigenem Zweck. Es gilt der Vertrag. |
| 23.09.2026 | Offen bis zur nächsten Vertragsänderung: Entwurf 4.2 verspricht, ein neuer API-Server bekomme die gemeinsamen Schlüssel beim Koppeln von einer laufenden API; die Verträge geben dafür weder Prolog in `noisep` noch Zweck in `sign` noch ein `config.SaveAPI` her. Solange das offen ist, wird nur **ein** API-Server gebaut. |
| 23.09.2026 | Offen für den Sicherheitsdurchgang: App-Fenster laufen auf demselben Ursprung wie die Shell; der Plan des Webinterface bettet App-Dateien als `data:`-Adressen ein und muss dafür `script-src 'self' data:` erlauben. Ein zweiter Name (`apps.<hostname>`) wäre sauberer, berührt aber `ngc-web.sh` und `config.Web`. |
| 23.09.2026 | Offen aus Plan 4: Wer spielt bei der Installation die erste Migration ein, und wie startet der Controller die Migrationen eines Updates? Beides berührt `shared/ulh.md` und den Teil API und wird mit der nächsten Vertragsänderung entschieden. |
| 23.09.2026 | Vorgabe Thomas: Der Recovery-Modus läuft als eigener Strang parallel zu den vier Teilen — eigene Sitzung, Branch `recovery`, Start mit Arbeitspaket 0 in Stufe test (QEMU, swtpm, SoftHSM2, keine Hardware nötig). |
| 23.09.2026 | Offen an der Anbindung: NGC ist in Go, deshalb kommt `AdminVerify` nach Go und `server-recovery` als eigenes Teilprogramm in Rust; `lib/` als zentrale Bibliothek gibt es in NGC noch nicht. |
| 22.09.2026 | Solange kein Teil die neuen Module einbindet, hält `tools/modules.go` (Bau-Markierung `modules`) sie in `go.mod` und `vendor/`; `tools/check.sh` baut die Datei für beide Ziele mit. Jede Zeile wandert in den Teil, der das Modul zuerst benutzt, die Datei verschwindet mit der letzten Zeile. |
| 23.09.2026 | Die API baut die Anmelde-Antwort nie selbst, sondern mit `session.Challenge` aus der Vertrauensliste (ohne Datenbank; nur `totp` reicht sie hinein). Für einen Namen, den die Liste nicht kennt, erfindet dieselbe Funktion eine Antwort, die von einer echten nicht zu unterscheiden ist: Form, Zahl der Passkeys, Längen der Credential-IDs und `kdf`-Parameter zieht sie aus der Liste, `totp` aus dem Anteil, den der Aufrufer nennt. Sonst sagt schon `login/start`, welche Benutzer es gibt – ohne Anmeldung und beliebig oft abfragbar. Beide Wege tun dieselbe Arbeit, weil sonst Laufzeit und Speicher verraten, was die Antwort verschweigt. |
| 23.09.2026 | Dafür gibt es `config.API.ChallengeKey` (32 Byte, auf allen API-Knoten gleich) und nicht `SecretKey`. Nicht wegen der Kryptografie – das Label trennt sauber –, sondern wegen des Lebenszyklus: Ein Wechsel des Datenbankschlüssels würfelte jede erfundene Antwort neu, während echte gleich blieben; wer davor und danach fragt, hätte alle Namen sortiert. |
| 23.09.2026 | Die Regel „neue oder geänderte Felder nur mit einer neuen Vertragsnummer" gilt ab der ersten Veröffentlichung einer Nummer. Solange eine Fassung nirgends läuft, ändert eine Vertragsänderung sie an Ort und Stelle; deshalb bleibt V1.1 unter `/api/v1/…`. |
| 12.10.2026 | **Offen (4.5): „ausschließlich AES-256-GCM" ist auf dem Horcher der API nicht einstellbar.** Gemessen am 12.10.2026 an einem Horcher mit genau unserer Konfiguration: Go beachtet `CipherSuites` unter TLS 1.3 nicht (`crypto/tls`: „TLS 1.3 cipher suites are not configurable"), und je einzeln angebotene Chiffre verbinden AES-256-GCM, CHACHA20-POLY1305 **und** AES-128-GCM (openssl s_client 3.5.7); ein Go-Client mit Standardliste landet auf AES-128-GCM. Das Feld ist darum aus `server.TLSConfig` entfernt statt als Attrappe stehen zu bleiben. Die Zusage hält die **Gegenseite**: Apache bietet der API nur `TLS_AES_256_GCM_SHA384` an (`SSLProxyCipherSuite`, `shared/ulh.md`), und ein TLS-1.3-Server kann nichts wählen, was der Client nicht anbietet. **Offen bleibt alles andere, was den Port erreicht** — es ist nicht auf AES-256-GCM festgelegt. Haltbar ist auf dem Horcher nur TLS 1.3 allein und die Gruppenliste X25519/P-256 (beides gemessen, `TestTLSConfigTakesTLS13Only`, `TestTLSConfigNamesNoCipherSuite`). |
| 12.10.2026 | **Offen: wer eine Meldung eines Controllers sehen darf.** Der Meldeweg Controller → Shell ist jetzt verdrahtet (`ctl.OnNotice` in `server.Build`), und eine Meldung, die keine offene Shell erreicht, hinterlässt eine Zeile im Betriebsprotokoll statt still zu verschwinden. Sie geht dabei an **jede** offene Shell, auch an Benutzer ohne Recht an der genannten App; ein Filter nach Recht bräuchte die Rechte jeder Sitzung im Leser des Tunnels. Entscheidung dazu offen. |
| 23.10.2026 | **Einen zweiten Benutzer anzulegen ist keine Vertragslücke, sondern eine fehlende Oberfläche.** Gemessen am 23.10.2026, nachdem Thomas sagte, die Funktion gebe es nicht: Es gibt wirklich keinen Knopf und keinen Befehl dafür — aber `ngc.users/api/trust` nimmt jede Fassung an (`shared/core/core.go:142`), und `trust.Advance` erlaubt einem Admin als Unterzeichner **jede** Änderung, nicht nur die an Knoten (`shared/trust/trust.go:303`). `trust.List.Validate` lässt bis `MaxUsers` = 10 000 Benutzer zu. Im Webinterface ruft `buildNextVersion` (`apps/web/public/assets/js/apps/users.js:186`) nur `joinNode` (`:1260`) auf, und jeder `change`-Rumpf fasst allein `next.nodes` an; der Reiter „Benutzer" (`:506`) zeichnet eine Tabelle. Ein Benutzer braucht einen Schlüssel, und der ist bei einem Passwortkonto das Passwort selbst — also ist die ganze Frage, wie Schlüssel und Admin-Unterschrift zusammenkommen, nicht welche Zeile `shared/` fehlt. Entwurf: `docs/superpowers/specs/2026-10-23-zweiter-benutzer.md`. |
| 23.10.2026 | Offen, dem Koordinator vorgelegt: Der Grundfall braucht **keine** Zeile in `shared/` — der Admin setzt ein Erstpasswort, der Benutzer tauscht den Schlüssel später selbst über `trust.onlyOwnKeys` (`shared/trust/trust.go:327`, in JavaScript `contracts/trust.js:405`, von keiner Oberfläche benutzt). Der Preis ist benannt: bis zum Wechsel kennt der Admin den Schlüssel, und die Liste hat kein Feld, das einen Schlüssel als vorläufig markiert — ein solches Feld wird ausdrücklich **nicht** beantragt. Für den saubereren Einladungsablauf wären `invite-code` und `pending-user` in `shared/core` nötig; der Code selbst gehört dann nach `shared/session` und nicht nach `shared/tunnel`, weil `tunnel.PairCode` und `tunnel.JoinCode` Adresse, Noise-Schlüssel und TLS-Fingerabdruck tragen, die ein Mensch mit einem Browser nicht braucht. |
| 24.10.2026 | **Vorgabe Thomas zum Blatt `docs/thomas-entscheidet.md`:** „keine ahnung entscheide selbständig nach den grundsätzen stabilität vor sicherheit vor performance". Der Koordinator entscheidet die Fragen des Blatts nach der Rangfolge **Stabilität, dann Sicherheit, dann Leistung**; das Warum je Frage steht im Blatt. Bei Thomas bleiben die Fragen 2, 3 und 4 (Release- und Store-Schlüssel); Frage 30 bleibt offen, weil sie an Frage 2 hängt. Die folgenden 28 Zeilen sind am 20.11.2026 aus dem Blatt nachgetragen. |
| 24.10.2026 | **Updater (Frage 1):** Der Controller friert die Liste je Kanal ein, wie es der `Installer` schon tut. |
| 24.10.2026 | **`ngc-*`-Skripte nach ulh-`main` (Frage 5):** erst `/etc/ngc` nachtragen, dann pushen. Den Push macht Thomas, weil er sofort alle ulh-Nutzer erreicht. |
| 24.10.2026 | **Release-Schlüssel von außen setzen (Frage 6):** ein Unterbefehl `ngc-all.sh test-key <Datei>`. |
| 24.10.2026 | **P3, `ngc-web`-Release-Datei (Frage 7):** Das Release-Werkzeug packt unter `ui/`. |
| 24.10.2026 | **P2, Erst-Einbau ohne Aufsicht (Frage 8):** `Unattended` erfährt, dass es ein Erst-Einbau ist. |
| 24.10.2026 | **Vertrauensanker nach einem Totalverlust (Frage 9):** der dritte Weg („Mutant D"), der als einziger gemessen beides hält. Er wird der dokumentierte Weg zurück. |
| 24.10.2026 | **PR 71 oder der andere Weg (Frage 10):** der Weg aus PR 71 (`9753a8c`): ein Schreibkanal, vier Leser. `pool-schreibkanal` fällt weg. |
| 24.10.2026 | **P10, Verträge dürfen wachsen (Frage 11):** Ein unbekannter Code wird angenommen und als unbekannt behandelt. Als erster aller v1.3-Punkte. |
| 24.10.2026 | **P8, eigener Schließgrund für die Leerlaufgrenze (Frage 12):** ja, direkt nach P10. |
| 24.10.2026 | **P9, eigener Code `E_BUSY` für „besetzt" (Frage 13):** ja, nach P8. |
| 24.10.2026 | **P1, die Adressprüfung (Frage 14):** ein Satz im Vertrag und ein Name dafür, in einem Zug mit P11 und P12. |
| 24.10.2026 | **P11, `ValidPath` und die Schreibweise (Frage 15):** Der Vertrag ist POSIX; Windows ist nicht zugesagt. |
| 24.10.2026 | **P12, Rechte im Katalog gegen das Manifest (Frage 16):** ein Satz: Die Kopie im Katalog ist nie die Grundlage. |
| 24.10.2026 | **P5, Referenzfeld in `dbapi.App` (Frage 17):** ja, als letzter aller v1.3-Punkte. |
| 24.10.2026 | **P6, Lebensdauer eines Kopplungscodes (Frage 18):** eine Stunde, mit einem sichtbaren Weg, einen neuen Code auszugeben. |
| 24.10.2026 | **P7, `ngc-api migrate` ohne ganze `api.json` (Frage 19):** eine eigene, kleine Lesefunktion nur für `migrate`. |
| 24.10.2026 | **P13, Prozessdeckel je App (Frage 20):** keiner in v1.3. Die Messung M1 hat die Annahme hinter der Frage widerlegt. |
| 24.10.2026 | **P14, 16 MiB je Oberfläche und 4 GiB je Programm (Frage 21):** Die Grenzen bleiben, mit einem Satz, warum (Messung M2). |
| 24.10.2026 | **P15, Nachrichtengrenzen je App (Frage 22):** ja, aber nach dem v1.3-Schnitt. |
| 24.10.2026 | **Einmal-Code und MAC-Prüfung (Frage 23):** erst die MAC prüfen, dann verbrauchen; nach drei falschen MACs sperren (Messung M3). |
| 24.10.2026 | **Zweite Beitrittsanfrage für denselben Namen (Frage 24):** abweisen. |
| 24.10.2026 | **`noexec` auf `/data` (Frage 25):** einschalten, vor der Veröffentlichung. |
| 24.10.2026 | **Terminal-Abbild (Frage 26):** Digest festnageln, dazu eine Prüfung, die meldet, wenn er alt wird. |
| 24.10.2026 | **Terminal-Eingabe (Frage 27):** Rohtasten. |
| 24.10.2026 | **`ngc-controller image` (Frage 28):** bleibt leer; das Abbild kommt als Datei aus dem Release. |
| 24.10.2026 | **Knopf „Jetzt nachsehen" im Laden (Frage 29):** ja, nach der Veröffentlichung und nur mit Ratenbegrenzung. |
| 24.10.2026 | **D4, Fassung eines Releases (Frage 31):** eine eigene Release-Nummer über den fünf Programmen. |
| 24.10.2026 | **Messort (Frage 32):** einmal vor der Veröffentlichung der ganze Weg auf einer Maschine mit echtem Namen; `ngc.test` bleibt der Messort für alles andere. |
| 15.11.2026 | **S1 (Laden): Variante A.** Den globalen NGC-Store betreibt Thomas selbst, als statische Dateien auf eigenem Webspace; der Signierschlüssel liegt offline als Datei und zieht nur Thomas. Der Wechsel auf den Stick (S3/S4) geht später über die Vertrauensliste. Anleitung: `docs/ngc-store-betreiben.md`. Die Adresse (`storeUrl`) fehlt noch. |
| 15.11.2026 | **S7 (Update von ngc-web): Das Paket legt die Oberfläche unter `ui/`.** Vertrag und `store.WalkUI` bleiben, wie sie sind; geändert werden die Packwerkzeuge (`ngc-store web`, `tools/pack-release.sh`) und ulh `ngc-web.sh` (entpackt ohne `ui/`). Ein ngc-web-Paket trägt `ui/VERSION` in der Form von `apps/web/VERSION`. |
| 15.11.2026 | **S8 (Selbstaktualisierung): stehende Zustimmung in der Vertrauensliste, aber ohne bekannte Fassung entscheidet ein Mensch.** `core.Unattended` bleibt unverändert: eine leere eingesetzte Fassung gilt nie als älter. Sonst könnte nach einem Verlust der gespeicherten Fassung (etwa einem Datenbank-Reset) jede ältere, korrekt unterschriebene Fassung ohne Menschen eingesetzt werden. Ist keine Fassung gespeichert, fragt der Controller das eingesetzte Programm (`ngc-api`, `ngc-controller`) bzw. liest `ui/VERSION` (`ngc-web`). |
| 15.11.2026 | **A3/P9: eigener Code `E_NOT_SET_UP` (503)** für `login/start` und `login/finish` auf einer Anlage, die nie eingerichtet wurde; die Oberfläche schickt zur Einrichtung statt „Datenbank nicht erreichbar" zu melden. Die Antwort fällt vor jedem Namen und verrät keinen. |
| 15.11.2026 | **A13/P10: `dbapi.Store.OncePeek`.** Der Beitritt liest den Einmalwert erst, prüft die MAC und verbraucht ihn erst danach mit `OnceUse`; ein falscher Versuch verbrennt keinen gültigen Code mehr. `OnceUse` entscheidet weiter allein, wer den Wert bekommt. |
| 15.11.2026 | **A2: Fehlt die Datenbank des Controllers, startet der Dienst nicht** und sagt es im Journal, statt grün und leer zu laufen. |
| 15.11.2026 | **A24: Ein Vertragsbruch, der sich einem Kanal zuordnen lässt, schließt nur diesen Kanal** mit `E_PROTOCOL`, nicht den ganzen Tunnel; fremde Apps laufen weiter. Was sich keinem Kanal zuordnen lässt (kaputter Frame, Entschlüsselungsfehler, Kanalgrenze, verbotene Steuernachricht), beendet die Leitung wie bisher. Das README sagte das schon; abgewichen war nur die API, die bei zuordenbaren Kanalfehlern den Tunnel schloss. |
| 15.11.2026 | **A8c: eine Journalzeile je API-Anfrage** (Knoten, Methode, Pfad aus fester Liste, Status, ms; nie Query, Kopf oder Inhalt). Begrenzt wird über die Rotation von journald, nicht durch weniger Zeilen. |
| 15.11.2026 | **A25: Kern-Aktion `ngc.store/refresh`** (nur Admin, keine Parameter, Ergebnis wie `ngc.store/sources`). Die API ruft höchstens einmal je Minute ab. |
| 15.11.2026 | **Store-Apps:** jede App ist ein eigener Teil `apps/store-<name>/`. Die erste ist ein Taschenrechner mit Klammern (`org.sorglos.calc`); er ersetzt das Beispiel `apps/web/assets/apps/calculator/`. Texteditor und Bildbetrachter sind Teil des Dateimanagers (`org.sorglos.files`), weil jede App nur ihr eigenes `/data` sieht. Herunterladen läuft über die Shell (`ngc.save`): die App reicht die Datei per postMessage, der Rahmen bekommt kein `allow-downloads`. |
| 15.11.2026 | **Oberfläche:** zuerst der WhiteSur-Look (eigenes CSS im Stil, keine GPL-Dateien übernommen), danach die Übersetzungen S12. |
| 15.11.2026 | **Name: NGC (NextGenCloud) heißt jetzt CirroDesk, Kürzel cd**, auf allen Ebenen: Go-Modul `github.com/sorglos-it/cirrodesk`, Programme `cd-api`, `cd-controller`, `cd-store`, Pfade `/etc/cd` usw., Tabellen `cd_*`, Kern-Apps `cd.desktop` usw., Unterprotokoll `cd.v1`, alle Krypto-Bezeichner `cd/…/v1` (Versionen bleiben v1). Migrationen werden an Ort und Stelle geändert, weil jede Anlage neu aufgesetzt wird. Die Zeilen dieses Protokolls davor behalten die alten Namen. Dateiname dieses Entwurfs bleibt. |
| 19.11.2026 | **Vorgabe Thomas: auch das Labor heißt cd.** Zone `cd.mein.lan`, Proxmox-VMs und ssh-Einträge `cd-*`; das GitHub-Repo heißt `sorglos-it/cirrodesk`. Die laufenden Gäste behalten Hostnamen und Zertifikate unter `ngc.mein.lan`, bis die Anlage mit dem ersten cd-Release neu aufgesetzt wird, weil TLS und Passkeys an der Zone hängen. Datierte Berichte und historische Angaben behalten die alten Namen. |
| 20.11.2026 | **Vorgabe Thomas: Die Vorgabe vom 24.10. gilt auch für neue Entscheidungen** („Ja, gilt auch" auf die Frage des Koordinators). Der Koordinator entscheidet nach Stabilität, dann Sicherheit, dann Leistung und trägt jede Entscheidung hier ein. Bei Thomas bleiben Release-Schlüssel (S3), Laden (S1), das erste cd-Release mit dem Push nach ulh-`main`, das Neuaufsetzen der Anlage und ein öffentlicher Name für S10. Neun ältere Blätter nennen die Rangfolge andersherum („Sicherheit > Stabilität > Geschwindigkeit", etwa `docs/schema-pruefung-beim-start.md:207`); für Entscheidungen gilt diese Vorgabe. |
| 20.11.2026 | **A19: `wsrep_dirty_reads` bleibt aus.** Eingeschaltet übergeht MariaDB `wsrep_sync_wait` bei jeder Anweisung, die nichts ändert, auch im Normalbetrieb (gelesen im Quelltext 11.8, `wsrep_must_sync_wait`, und in der Doku; nicht gemessen). Die API setzt `wsrep_sync_wait=1` aber genau dafür, dass ein anderer Knoten eine eben geschriebene Sitzung findet (`apps/server-db/classes/mariadb/mariadb.go:211-218`) (Stabilität). Im Ausfall gewönne man fast nichts, weil jede angemeldete Anfrage `SessionTouch` schreibt und Schreiben verboten bleibt; gelesen würden dafür veraltete Sitzungen, Rechte, Sperren und Fassungen der Vertrauensliste (Sicherheit). Zu bauen: `wsrep_dirty_reads=OFF` mit diesem Grund in `apps/server-db/templates/galera.cnf`. |
| 20.11.2026 | **A8b: Bei abweichender Spalte startet CirroDesk weiter und meldet sie im Journal (Weg B); Weg A wird nicht gebaut.** Ein verweigerter Start legte alle API-Server und über `sqlite.Open` auch den Controller still, liefe unter `Restart=on-failure` endlos neu an und hätte keinen Rückweg außer einem `ALTER` von Hand oder einer Sicherung (Stabilität). Verbiegen kann eine Spalte nur ein Handeingriff oder eine fehlerhafte Migration, die seit Weg D ein Test fängt; ein Angreifer bräuchte DDL-Rechte, die die API nicht hat. Den schwersten Schaden hält schon Go auf: `OnceUse` und `OncePeek` prüfen den Ablauf selbst (A19a). Zu bauen bleibt der Fall für `OncePeek` mit verbogener Spalte. |
| 20.11.2026 | **A23, der Weg zurück** (`docs/sicherung-und-weg-zurueck.md:993-1005`): (1) Der dbKey darf bei einer Neuinstallation vorgegeben werden, auf dem Weg, den ulh schon hat: die alte `/etc/cd/controller.json` aus der Sicherung vor der Installation hinlegen, `kept_key` behält ihn. Ohne ihn sind `state.db` und alle App-Ordner der Sicherung unlesbar (Stabilität); die Sicherung trägt den Schlüssel ohnehin. Zu bauen: Anleitung und ein ulh-Fall, keine neue Eingabe. (2) Benutzer und Datenordner einer App legt ein eigener, ausdrücklicher Schritt an (heute `tools/sicherung-zurueck`), nicht `node.Restore`. Das läuft bei jedem Start des Controllers, und dort startete eine App, deren Ordner fehlt, leer, statt mit einer Warnung aus zu bleiben; das verdeckte einen Datenverlust (Stabilität). (3) Die beiden Hinweise auf `cd-db backup` bleiben: `cd-db` gibt es, und ulh liefert es mit S9 vor dem ersten cd-Release aus. (4) VM 310 gibt es nicht mehr (`qm list`, 20.11.2026). |
| 20.11.2026 | **U11: `/var/lib/cd` wird `0711`, `release.seq` `0640` (root:root).** App-Benutzer müssen durch `/var/lib/cd` zu ihrem Heim; `0750` legte jede App still, wie an `/var/lib/cd/apps` gemessen. `0711` lässt den Durchgang zu und verbirgt die Liste, wie schon bei `/var/lib/cd/apps` und `/run/cd`; `release.seq` lesen nur die ulh-Skripte als root. Nichts bricht (Stabilität), und eine App erfährt den Aufbau des Servers und die Release-Nummer nicht mehr (Sicherheit). Alle vier ulh-Skripte ändern sich gleich, weil `ensure_dir` bei jedem Lauf setzt und auf einer Maschine mit mehreren Rollen das zuletzt gelaufene gewinnt. |
| 20.11.2026 | **S11: Die Rolle `web` bekommt einen zweiten Knoten.** Fällt der einzige Web-Knoten, ist die ganze Anlage weg, auch wenn alles andere doppelt läuft (Stabilität). Der Web-Knoten hält keinen Zustand (keine Sitzungen, die Dateien werden nur gelesen), also reicht derselbe Aufbau ein zweites Mal: im Labor beim Neuaufsetzen zusätzlich auf VM 302, wie auf 301. Beide Knoten tragen denselben Namen und dasselbe Zertifikat, weil Passkeys am Hostnamen hängen (`RP_ID`) und die API die Origins aus der Vertrauensliste prüft. Den Weg zu beiden bilden zuerst zwei Adresseinträge im DNS; ob ein Browser damit im Ausfall den anderen Knoten erreicht, wird gemessen, und erst wenn nicht, kommt eine gemeinsame Adresse. Ob ein offenes Fenster danach neu anmelden muss, ist nicht gemessen; ein Wiederverbinden hat die Oberfläche nicht. |
| 20.11.2026 | **U18: Die Oberfläche schickt den Anmeldebeweis, bevor sie prüft, mit wem sie spricht; so ist es gewollt.** Vor der Anmeldung kennt der Browser nur den Anker der Liste, und die Kette gibt die API nur einer Sitzung, weil sie jeden Namen, jeden Schlüssel und jeden Knoten nennt (`apps/server-api/classes/login/trust.go`). Die Kette ohne Sitzung herauszugeben, gäbe jedem die Prüfwerte aller Passwörter (Sicherheit). Eine unterschriebene Herausforderung mit API-Schlüsseln aus `config.json` wäre ein neuer Ausfallpunkt vor jeder Anmeldung (Stabilität) für wenig Gewinn, denn Apache leitet nur an Knoten der geprüften Liste weiter. Eine ungeprüfte Gegenstelle bekommt beim Passwortweg einen Prüfwert zum Offline-Raten, nicht das Passwort, beim Passkey nichts; denselben Prüfwert mit den echten Parametern hat heute jede Sitzung (U19 in `docs/was-fehlt.md`, offen). |
| 20.11.2026 | **A29: Ein API-Server legt seinen Vertrauensanker selbst an, aber erst, wenn es einen Rückweg gibt.** Zuerst (E) ein ausdrücklicher Schritt nur für root, der den Anker auf die neueste Fassung der Datenbank setzt und das ins Journal schreibt; er gehört zum Recovery-Weg (`docs/recovery-modus.md` nennt den Anker heute nicht). Danach in einem Zug: anlegen bei der Einrichtung (B) und beim Beitritt aus dem Anker des Beitrittscodes (C), vorrücken auch beim Auffrischen (D). Bis dahin bleibt es, wie es ist (A). Grund: Ein Anker ohne Rückweg macht jede Rücksicherung einer älteren Datenbank zur Wand (`E_NOT_SET_UP`, die erste Fassung scheitert an der belegten Zeile), heute schon auf jedem Host mit Kopplung und API; und haben nur einzelne Server einen Anker, antwortet ein Lastverteiler abwechselnd `E_NOT_SET_UP` und die alte Liste (Stabilität). Erst danach schließen B bis D die Lücke, dass auf reinen API-Servern ein Zurückdrehen der Liste unbemerkt bliebe (Sicherheit; Labor 24.10.: api-1 und api-2 ohne Datei). |
| 20.11.2026 | **Systemrechte auf einem Server: Es gilt, was auf `main` gebaut ist.** Beim Aufnehmen eines Controllers ist nur das Häkchen der Person vorbelegt, die aufnimmt (nur `rootUsers`, abwählbar); Rollen werden angeboten und nie vorbelegt, weil eine Rolle jedem künftigen Mitglied Root gäbe; ändern geht später unter „Systemrechte ändern" (`rootPicker` in `apps/web/public/assets/js/apps/users.js`). Damit sind überholt: „eine Gruppe je Server" (Thomas, 18.10.2026, nur im nie zusammengeführten Zweig `ngc-rootrechte`) und „ein Benutzer, keine Rolle" (`docs/befunde-17-18-10-2026.md:136`, nur auf `web-alles`). Grund: Das Gebaute ist in drei Engines geprüft, und ein frisch aufgenommener Server kann sofort Apps einrichten (Stabilität); ohne Häkchen bekommt niemand Root (Sicherheit). Eine Gruppe je Server lässt sich als Rolle von Hand abbilden. Zu berichtigen: der Kommentar „nothing is ticked" in `users.js`, der dem Code widerspricht. |
| 20.11.2026 | **Sprachschicht: Es gilt die auf `main`** (`apps/web/public/assets/lang/<sprache>-<bereich>.json`), auf der die Übersetzungen S12 gebaut sind. Thomas' Entscheid vom 19.10.2026 für die neue Schicht (`apps/web/lang/*.json`, 350 Sätze in fünf Sprachen) steht nur im nie zusammengeführten Zweig `veroeffentlichungsliste` (Merge `70b894b2`) und ist damit überholt. Grund: Die Schicht auf `main` trägt jede Oberfläche und ist in drei Engines geprüft; ein Wechsel hieße, jede Textstelle neu zu verdrahten (Stabilität). Die Sätze des Zweigs helfen beim Übersetzen der Resttexte (S12). |
| 20.11.2026 | **Sitzungen bekommen ein eigenes Konto: Weg (b)** aus dem Blatt „Sollen Sitzungen einen eigenen Zugang bekommen?" (`c83da1d1`, Zweig `ngc-zweiter-mensch`): ein Benutzer für alle Sitzungen mit eigener Rolle, nicht `admin`. Im Prüfprotokoll steht dann „eine Sitzung" statt „Thomas", und was das Konto nicht darf, kann eine Sitzung auch versehentlich nicht tun (Sicherheit); keiner der Wege kostet Stabilität. Weg (c), ein Konto je Sitzung, kostet Thomas einen Klick je Sitzung und wird erst mit dem Einladungsweg (Punkt 73) tragbar. Umsetzen beim Neuaufsetzen der Anlage: Thomas geht einmal die Schritte aus `docs/zweiter-benutzer-schritte.md`. |
| 20.11.2026 | **Der Plan für Standard-Apps vom 25.09.2026 wird nicht übernommen** (Zweig `claude/elegant-thompson-6m2un0`, `cdc4063c`, nie zusammengeführt). Seine erste Protokollzeile (Store-Apps im privaten Repo `ngc-storeapps`) ist durch die Entscheidung vom 15.11. überholt (`apps/store-<name>/`). Seine zweite (kein zentraler Dateibereich) beschreibt, was auf `main` gilt: Jede App sieht nur ihr eigenes `/data`. Ob eine App über ihr Manifest Ordner auf dem Server bekommt, wird entschieden, wenn der Dateimanager oder der Fileserver (Teilprojekt 7) gebaut wird. Grund: Bis zum ersten Release zählt der Weg dorthin, nicht die Reihenfolge späterer Apps. |
| 06.12.2026 | **A17: Das Terminal bekommt einen eigenen kleinen Emulator, kein xterm.js.** Fremdcode brächte eine Abhängigkeit und einen Build-Schritt, die das Webinterface bewusst nicht hat (Stabilität, Sicherheit). Auflagen: feste Grenzen im Parser; nur die Rückfragen `6n` und `c` werden beantwortet; `OSC 52` und `OSC 8` werden verschluckt; eingefügter Text ohne `ESC`; Strg+C kopiert, wenn etwas ausgewählt ist; Touch-Grundbedienung; Kontrast der 16 Farben; ein Fuzz-Fall. PR #296, zusammengeführt (`apps/web/assets/apps/terminal/`), dazu #288 (der Fokus kommt nach dem Cursor nicht zurück). Offen ist nur, dass das Terminal `E_IDLE` durchreicht (PR #309). |
| 06.12.2026 | **A8a: `NodeInfo` bekommt `kind` (`controller`, `api`, `db`) und `since`.** Die Oberfläche nimmt an, dass beide fehlen können (ältere Knoten). Der API-Herzschlag hängt nicht von der Uhr ab: der Leser misst die Änderung mit seiner eigenen Uhr (Stabilität). **Keine nackte TCP-Probe gegen MariaDB**, weil `max_connect_errors` sonst den API-Host sperrt (Stabilität). `cd.users` und `cd.nodes` sieht nur ein Verwalter (Sicherheit). Der Teil-PR #279 (zusammengeführt) deckt nur Controller- und API-Knoten; `kind` kennt `db` schon, aber es gibt keine Naht `RegisterProbe` ohne Nutzer. Die DB-Zeilen sind PR #307 (angemeldete TLS-Verbindung je Knoten mit kurzer Frist, `wsrep_local_state` = 4, `wsrep_cluster_size`; `cd-db` darf dafür `dbopen` und `api/server/` ändern): freigegeben, noch nicht zusammengeführt. |
| 06.12.2026 | **A22: Die Sicherung wird eine eigene Kern-App `cd.backup`** (nur Verwalter; `restore-app` ist immer kritisch). AES-256-CTR mit HMAC-SHA256 (erst Prüfsumme, dann entschlüsseln; Schlüssel per HKDF aus dem `dbKey`), festes Ziel `/var/backups/cd/…`, sieben Läufe. Auflagen, alle Stabilität oder Sicherheit: das Format ist ein Vertrag in einem neuen `shared/backup` mit Vektoren (`shared/testdata/backup.json`) und README-Eintrag; zwei Durchgänge (erst die Marke prüfen, dann entschlüsseln und im zweiten erneut prüfen); der Kopf unter der Marke bindet Knoten, Teil (`app:<id>`), Lauf und App-Fassung; ein Lauf gilt erst mit markierter Inhaltsliste als vollständig; gelöscht wird nur, was älter als sieben Tage **und** durch sieben neuere ersetzt ist (kein Durchrotieren ohne Nachbestätigung); Platzprüfung mit Reserve; `os.Root` im Zielordner; `restore-app` stellt nur App-Daten zurück, nie podmans Container-Objekte (gemessen: die Uhr kam nicht zurück), sperrt die App, tauscht absturzfest und nimmt keine neuere Sicherung in eine ältere App; uid, gid und subuid je App stehen in der Inhaltsliste, weil `useradd` sie selbst wählt, und werden beim Zurücklegen erzwungen oder umgeschrieben. Die Grenze „laufender Betrieb" wird ehrlich genannt; ein App-Haken ist Folgepunkt. **Freigegeben, in Arbeit:** kommt nach A8a und U4, weil es `shared/core` braucht. |
| 06.12.2026 | **S9: `cd-db` kommt im `cd-api`-Archiv (Weg B).** Das Archiv trägt genau drei Dateien: `cd-api`, `cd-store`, `cd-db` (ersetzt „genau zwei", `docs/vertraege-v1.2.md` Zeile 2481; das Buch bleibt unverändert). Ein eigener Release-Teil (Weg A) wäre eine Einbahnstraße: `store.Release.Validate` verwirft jedes Release mit unbekanntem Teil, und das tut jede schon installierte API und jeder Controller (Stabilität). Die alte Form mit zwei Dateien gilt als unvollständig (`misses cd-db`), ein vierter Eintrag bleibt verboten. `-version` steht in `dbcli`, kein Sonderfall im Skript. PR #273, zusammengeführt (`apps/cli/classes/contents.go`, `apps/server-db/classes/dbcli/`, `shared/store/catalog.go` nur Kommentar, `tools/build-release.sh`). Die Auspackstufe im Controller ist PR #283 (D3), dazu #289, beide zusammengeführt (eigene Zeile unten). **Entschieden, nicht gebaut:** die ulh-Seite (`cd-api.sh` nimmt `cd-db` an und ignoriert es, `cd-db.sh` lädt und prüft das Release wie `cd-api.sh`); sie liegt bei Thomas. |
| 06.12.2026 | **U4/P7: Datenbankumzüge laufen über die Aktion `migrate`.** `ParseMigrate` in `shared/config`, die Aktion in `shared/core`; der Controller führt die geprüfte `cd-api` mit dem Schema-Konto auf stdin aus, und jeder Rollout migriert vor jeder API-Installation. SQLite bleibt unverändert. Das Schema-Konto wird nie auf einem API-Knoten gespeichert (Sicherheit). PR #280, zusammengeführt, dazu #286 (`cd-api join` liest den Beitrittscode von der Standardeingabe). |
| 06.12.2026 | **U19: Passwortregel nur beim Anlegen und Ändern (Wege B und A).** Mindestens 12 Zeichen nach NFC, nicht der Name, nicht nur Groß- oder nur Kleinschreibung; eine Prüffunktion für `setup.js` und `users.js`. Entwurf 4.5 und der README-Satz sind berichtigt: jede Sitzung sieht Salz und Kostenwert (`pub`/`kdf`) aller Passwortkonten und die Unterschriften, das sind Prüfwerte; offline sind etwa 42 Versuche je Sekunde auf 32 Kernen gemessen. Die Verwalter-Anleitung rät zu Passkey oder TOTP. Wege C bis G sind abgelehnt (Gründe im Blatt von `cd-u19`). **Offen, nicht geprüft:** ob ein geknacktes Verwalter-Passwort **mit** TOTP allein eine neue Fassung der Vertrauensliste unterschreiben kann. **Nachtrag:** der TOTP-Hinweis in der Oberfläche entfällt, solange es keine TOTP-Oberfläche gibt (die Aktionen `totp-begin`, `totp-confirm`, `totp-off` stehen nur im Vertrag); Folge: TOTP-Oberfläche ohne QR-Code (Schlüssel und `otpauth`-Adresse), PR #295, dazu die TOTP-API #285, beide zusammengeführt. Passwortregel und Doku: PR #282, zusammengeführt. **Entschieden, nicht gebaut:** der QR-Code (steht in `docs/was-fehlt.md`). |
| 06.12.2026 | **Datenbank (PR #264): Die Probe gegen eine Galera-Minderheit ist `DO 1`.** Eine Minderheit lehnt es ab (nach Quelle MariaDB 11.8 und Dokumentation, **nicht am Cluster gemessen**), und eine lesende Anfrage täuschte Gesundheit vor (Stabilität). Folge, **entschieden, nicht gebaut:** bereits offene Pool-Verbindungen werden nicht neu geprüft; ein Folge-PR meldet Fehler 1047 als `driver.ErrBadConn`. PR #264, zusammengeführt (`apps/server-db/classes/mariadb/nodes.go`, `apps/server-db/templates/galera.cnf` u. a.). |
| 06.12.2026 | **A11/U13/A15 (PR #265): Podmans eigener Fehlertext kommt ins Journal, als Ausnahme von „kein fremder Text im Journal"** (`apps/server-controller/classes/install/reason.go`). Nur die stderr eines gescheiterten `create` oder `start`, unter dem Schlüssel `podman`, nur druckbares ASCII, höchstens 512 Byte. Ohne sie bliebe jeder Fehlschlag ein „something else" (Stabilität). Bedingung: die Oberfläche zeigt den Text nur als Text (`textContent`). PR #265, zusammengeführt. |
| 06.12.2026 | **A8c/A28a (PR #270): Für `/assets/` setzt die Vorlage `Cache-Control: no-cache`, bewusst kein `max-age`.** Die Dateinamen tragen keine Fassung; ein `max-age` würde nach einem Update alte Dateien zu neuen Seiten liefern (Stabilität). `no-cache` lässt den Browser bei jedem Laden nachfragen. Dazu trägt das Zugriffsprotokoll den Namen des Balancer-Mitglieds (`BALANCER_WORKER_NAME`). PR #270, zusammengeführt (`apps/web/templates/apache-vhost.conf`, `apps/web/README.md`, `apps/web/tests/shell/csp.spec.js`). |
| 06.12.2026 | **S11, Umsetzung im Labor (PR #272): api-2 bleibt api-2 und bekommt die Rolle `web` dazu;** `cert_mode=import` in ulh genügt für das gleiche Zertifikat; der Schlüssel läuft nur im ssh-Strom (Sicherheit). Setzt die Entscheidung vom 20.11. um (`tools/proxmox-sechs*.sh`, `docs/proxmox-sechs.md`). PR #272, zusammengeführt, dazu #281 (die Ausfall-Skripte kennen den zweiten Web-Knoten). |
| 06.12.2026 | **Docs-Reste (PR #269): Die Anleitung beschreibt das veröffentlichte Release und die `ui/`-Form des Web-Pakets.** Abschnitt 1 von `docs/installation-kleines-system.md` verlangt keinen eigenen Schlüssel mehr; offen bleibt nur der Store (S1). Neu: das gemeinsame Netz der WSL-Instanzen (A27), der alte `dbKey` bei einer Neuinstallation (A23, Entscheidung vom 20.11.), Nachträge A8 und U14 im Buch, S1-Zeilenangaben, PR 118 in `docs/zweiter-benutzer-schritte.md`. Grund: eine Anleitung, die einen Fremden an eine Sperre führt, die es nicht mehr gibt, kostet mehr als sie nützt (Stabilität). |
| 06.12.2026 | **A26/U8/U9 (PR #267): Kopplungs- und Beitrittscodes gelten höchstens eine Stunde** (`tunnel.PairLifetime` = 3600, vorher 24 Stunden); beide sind dieselbe Tür und tragen dieselbe Konstante. „Kopplungscode zeigen" gibt weiter bei jedem Klick einen neuen Code aus und nimmt ältere nicht zurück, weil ein Verwalter, der mehrere Server zugleich aufsetzt, je Server einen Code braucht (Stabilität vor Sicherheit; die Frist begrenzt den Wert eines vergessenen Codes). `store.ValidDownloadURL` ist Teil des Vertrags, die API prüft jede Download-Adresse ganz damit; die schwächere eigene Grammatik in `fetch.go` entfällt (Sicherheit). Sätze im Vertrag zu P11 (`ValidPath` ist POSIX), P12 (`needs` im Katalog sind Anzeige, geprüft wird gegen das Manifest) und P14 (16 MiB je Datei, 64 MiB je UI-tar sind Absicht). PR #267, zusammengeführt (`shared/tunnel/tunnel.go`, `shared/store/catalog.go`, `shared/README.md`, `apps/server-api/classes/appstore/fetch.go`, `apps/server-api/classes/controllers/pair.go`, `docs/vertragsdeckung.md`). Die ulh-Texte („24 Stunden") ändert `cd-ulh`. |
| 06.12.2026 | **Frage 31: Die Release-Nummer und die fünf Programmnummern kommen jetzt in `store.Release`, vor dem ersten cd-Release.** Eine Formänderung ist dann ohne Fassungswechsel möglich; danach wiese striktes Lesen die neuen Felder ab (Stabilität). **Stufe 1 ist PR #287, zusammengeführt:** ein Release trägt neben der Release-Nummer (`version`) das Pflichtfeld `programs` mit genau einer Nummer je Programm (`cd-web`, `cd-api`, `cd-store`, `cd-db`, `cd-controller`), streng gelesen; `release/v1` wird dafür an Ort und Stelle geändert, weil `cd-v1` nirgends läuft. Am Update-Weg ändert sich nichts: `tools/build-release.sh` stempelt weiter die Release-Nummer in jedes Programm. **Entschieden, nicht gebaut:** Stufe 2, Teile mit gleicher Programmnummer zu überspringen. |
| 06.12.2026 | **A29 (PR #274): Ein API-Server legt seinen Vertrauensanker selbst an, mit dem Rückweg `cd-api anchor`** (nur root; setzt den Anker auf die neueste Fassung der Datenbank und schreibt eine Zeile ins Journal). Setzt die Entscheidung vom 20.11. um: Einrichtung und Beitritt legen an, Auffrischen rückt nur vor und legt nie an, sonst hätten hinter einem Lastverteiler nur manche APIs einen Anker. Der Beitritt scheitert nicht, wenn der Anker sich nicht schreiben lässt (der Server ist dann schon aufgenommen, ein zweiter Antrag unter demselben Namen würde abgewiesen; Stabilität); eine ältere oder kaputte Datei wird ersetzt, eine neuere nie. PR #274, zusammengeführt (`apps/server-api/classes/state/trust.go`, `join/run.go`, `journal/`, `apps/server-api/main.go`, `docs/vertrauensanker.md`). **Nicht aufgenommen:** der Abschnitt in `docs/recovery-modus.md` (Thomas' OK steht aus, bis dahin keine Änderung). **Offen, nicht entschieden:** die Controller-Kopplung (`node/main.go:287`) schreibt den Anker aus dem Code ohne Vergleich und kann ihn auf derselben Maschine zurücksetzen; Vorschlag: nur vorwärts schreiben. |
| 06.12.2026 | **S2/S12/A25 (PR #266): Das Rechner-Beispiel fliegt aus dem Web-Teil;** der Rechner kommt aus `apps/store-calculator`. „Jetzt nachsehen" im Laden ruft `cd.store/refresh` (höchstens einmal je Minute auf der API-Seite). Schlägt der Aufruf fehl, wird trotzdem neu gelesen: der Knopf soll nie tot sein, der Schirm sagt selbst, was fehlt (Stabilität). Preis-Zeitraum und Reiterzeile des Ladens in fünf Sprachen. PR #266, zusammengeführt (`apps/web/public/assets/js/apps/store.js`, `lang/*-store2.json`, `tools/release/entrypoints-web.txt`). |
| 06.12.2026 | **A16/U3 (PR #271): Rot ist das Alter des festgenagelten Basis-Digests (90 Tage), nicht „das Tag hat sich bewegt".** Eine Prüfung, die bei jeder Debian-Veröffentlichung rot wird, wäre rot auf jedem PR ohne dessen Schuld und würde abgeschaltet (Stabilität); das Alter braucht kein Netz. Alter = Alter des Commits, der den Digest schrieb (`git log -S`), nicht die Dateizeit. `release-gate.sh` bekommt `CD_GATE_STEPS` für Teilläufe; ein Teillauf druckt nie `release-gate: ok`. Schritt 6 war falsch (ein Argument statt drei) und ist behoben. Schritt 4 (shellcheck) bleibt aus dem Job: 74 Befunde in fremden Skripten. Der Job `basis-alter` wird etwa am 13.01.2027 rot, bis `tools/pin-base.sh --write` committet ist. PR #271, zusammengeführt (`tools/pin-base-alter.sh`, `tools/release-gate.sh`, `.github/workflows/linux.yml`). |
| 06.12.2026 | **P8: Der Leerlauf-Abbruch läuft über einen reservierten Exit-Code (Weg A).** `service.ExitIdle` = 123 wird zu `service.Result` und zum Schlusscode `E_IDLE`; das Terminal bildet den eigenen Shell-Exit 123 auf `exitFail` ab. Nicht Weg B (ein Leerlaufwächter im Controller würde jede Stream-App ändern; Stabilität). Auflagen: 123 ist im Service-Vertrag für jede App reserviert; ein Fall dafür; der Browser zeigt `E_IDLE` nur als Text; neue Codes werden erst gesendet, wenn alle Teile P10 haben (das erste cd-Release erfüllt das). Der Vertrag ist PR #294, zusammengeführt. **Offen:** die Web-Seite, PR #309 (Schließcode an die App, das Terminal erkennt `E_IDLE`). |
| 06.12.2026 | **A8a (PR #279): `kind` und `since` kommen an Ort und Stelle in `cd-v1`, nicht in `cd-v2`.** `cd-v1` läuft nirgends: die Fassungen 0.2.x sprechen noch `ngc`, und jede Anlage wird mit dem ersten cd-Release neu aufgesetzt (Protokoll vom 15. und 19.11.). Es gibt keine eigene Aktion `cd.users/parts`; die Store-Rechnerwahl im Mischfenster bleibt in v1 (Abweichung angenommen). Der Grund wird in `docs/vertraege-v1-3-vorschlag.md`, Abschnitt A8a, nachgetragen. PR #279, zusammengeführt. |
| 06.12.2026 | **Controller-Update: Eine Auspackstufe, die je Rolle nur das Nötige auspackt.** Heute legt `installPart` das Release-tar als Programm ab (`TestATarIsNotAProgram`, `docs/release-weg.md`; der Klick-Update endet mit 126 und legt den Controller lahm). Per Klick wird nur `cd-api` mit `cd-store` (Rolle api) und `cd-controller` ausgepackt; `cd-db` bleibt beim ulh-Weg (S9); ein DB-Controller packt nur für `migrate` aus; `tunnel.Components` bleibt unverändert (Stabilität, kein Vertrag). Ein Leser für geschlossene Release-Archive in `shared/store` (`store.WalkRelease`) nimmt die Regeln aus `apps/cli/classes/contents.go`; atomar mit `.prev`, alles oder nichts. PR #283 (D3), dazu #289 (ein kurzes Archiv ist `ErrVerify`, ein leeres Programm wird abgewiesen, alle Programme werden zurückgenommen), beide zusammengeführt. |
| 06.12.2026 | **Startprüfung statt „Wand" für die Migrationen (MariaDB).** `cd-api` startet nur, wenn das Hauptbuch `cd_schema` jede eingebaute Migration als fertig führt. Sonst startet es nicht, `healthy()` scheitert, und der Controller nimmt das Update zurück (Stabilität: eine API auf altem Schema richtet Schaden an). Mehr Zeilen im Hauptbuch, etwa nach einem Rückbau, stören nicht. Die „Wand" in der API entfällt: Ein Merkposten wäre nur ein Stellvertreter, sähe Migrationen von ulh oder von Hand nicht und sperrte echte Updates. Anders als A8b Weg A vergleicht die Prüfung nur Nummern, keine Spaltentypen. Bei Galera lässt `wsrep_sync_wait=1` das Lesen auf den aktuellen Stand warten. Dass das API-Konto `cd_schema` schreiben darf, ist kein Fund: Wer dieses Konto hat, kann ohnehin alle Daten ändern (Sicherheit). Gehört zum Umzugsweg vom selben Tag (U4/P7). **Entschieden, nicht gebaut** (`cd-db`, nach #307 und #308). |
| 06.12.2026 | **App entfernen (Aufgabe 17): `DropUser` beendet vor `userdel` alle übrigen Prozesse genau dieser UID.** Über einen `pidfd`; es liest die UID danach erneut, schickt `SIGKILL` und wartet eine begrenzte Zeit. Läuft danach noch einer, gibt es einen Fehler und **kein** `userdel`. Grund: Der Pausenprozess von rootless podman überlebt Stop, Remove und das Ende der cgroup, und solange ein Prozess des Benutzers läuft, lehnt `userdel` ab: jeder Versuch scheiterte, und das Entfernen kam nie an (Stabilität). Kein `userdel -f`: Ein weiterlaufender Prozess unter einer frei gewordenen UID gehörte später der nächsten App mit derselben UID (Sicherheit). Nie UID 0, nie eine fremde UID. Kein `podman system migrate`, weil bei `DropData` das HOME zu diesem Zeitpunkt schon gelöscht ist. |
| 06.12.2026 | **App-HOME (PR #302): Als `/data` wird nur `DataDirOf(app)/data` eingehängt.** Auch Sicherung, Rücksicherung und Größe nehmen nur diesen Ordner, nicht das podman-Lager im HOME. Grund (Sicherheit): Vorher war das ganze HOME als `/data` eingehängt, und eine App konnte aus dem Container ihre eigene podman-Konfiguration und ihr Lager ändern (`.config/containers`). Gemessen mit echtem podman 5.4.2 unter WSL, in der GitHub-CI nicht gemessen. Sicherung, Rücksicherung und Größe nehmen nur `data/`, weil eine Rücksicherung sonst ein altes podman-Lager und eine alte libpod-Datenbank zurückspielte (Fund von `cd-ctl`; Stabilität). Nebenbeleg aus A22: Podmans Container-Objekte lassen sich nicht zurücklegen, die Uhr kam nicht zurück. |
| 06.12.2026 | **MariaDB in der CI: ein Knoten aus dem Herstellerabbild 11.8, per Digest festgenagelt, mit TLS wie in `cd-db.sh`.** Kein Galera und nicht das Debian-Paket. Die Kontenrechte stehen fest im Skript, mit Quelle `cd-db.sh`; zur Laufzeit wird nichts mit ulh abgeglichen. Grund: Ein festgenagelter Knoten macht den Lauf wiederholbar (Stabilität) und prüft dieselbe Hauptversion wie die Anlage; ein Abgleich mit ulh zur Laufzeit wäre ein Netzzugriff mehr in der Prüfung. **Nicht abgedeckt:** das Verhalten im Verbund (Galera). |
| 06.12.2026 | **ulh: `execute.sh` übergibt die Antworten als `$1` an die Skripte; das bleibt vorerst.** Dadurch stehen Beitrittscode und `migrate_password` in `ps`, solange das Skript läuft. Es wird jetzt nicht geändert, weil es der ulh-Kern ist und die Schnittstelle aller Skripte betrifft. **Entscheidung steht bei Thomas** (Sicherheit gegen Stabilität der Schnittstelle); bis dahin gilt die Lücke als bekannt. |
| 06.12.2026 | **Vertrauensanker nur vorwärts, auch beim Koppeln (PR #284, #293).** Liegt `/etc/cd/api.json` da (eine API auf demselben Server schreibt die Datei mit), schreibt `cd-controller pair` den Anker über `config.AdvanceAnchor`: Eine neuere Datei bleibt, und stderr nennt den Rückweg (Datei als root löschen, neu koppeln); ohne API überschreibt es wie bisher, sonst bliebe nach einem Neuaufsetzen mit alter `/etc/cd` (A23) der Anker der alten Anlage stehen und kein Browser käme hinein (Stabilität). Die API schreibt über dieselbe Hilfe, beim Auffrischen strenger (bei gleicher Nummer mit anderem Hash schreibt sie nicht); nur die Einrichtung und `cd-api anchor` dürfen zurücksetzen und bleiben bei `SaveAnchor`. Damit ist der offene Punkt der Zeile A29 (PR #274) entschieden; `cd-ctl` auf Vorschlag von `cd-anker` (#284), `cd-anker` (#293), beide zusammengeführt. |
| 06.12.2026 | **TOTP-API vor der Oberfläche (PR #285).** `totp-begin` lehnt ab, solange TOTP an ist, und `totp-confirm` prüft das beim Schreiben noch einmal, weil sonst eine fremde Sitzung den Authenticator tauschen und den Besitzer aussperren konnte; `totp-off` zählt Fehlversuche mit demselben Zähler je Name wie die Anmeldung. Gewollt: Drei falsche Codes bei `totp-off` sperren auch die eigene Anmeldung (ein Eimer je Name). `cd-u19`, geprüft von `cd-zaehler`; zusammengeführt. |
| 06.12.2026 | **TOTP schützt nicht gegen eine übernommene API: Weg (a).** Antwort auf die offene Frage der Zeile U19: Mit einer übernommenen API reicht ein geratenes Verwalter-Passwort für Root-Aufgaben und neue Fassungen der Vertrauensliste, auch mit TOTP, denn die Controller sehen TOTP nie. Weg (a): Entwurf 4.5 ist berichtigt, und `docs/installation-kleines-system.md` empfiehlt Verwaltern einen Passkey (#285); Weg (b), eine Passkey-Pflicht für Root am Controller, wäre eine Vertragsänderung und sperrte Verwalter mit Passwort aus, er ist Kandidat für `docs/was-fehlt.md` und Thomas genannt. `cd-u19`. |
| 06.12.2026 | **TOTP aus, aber schon anderswo aus: Variante A (PR #320).** Verliert `totp-off` den Wettlauf gegen eine andere Sitzung (`E_FORBIDDEN`, Grund `FactorMoved`), liest das Fenster `me` neu und sagt nur bei frischem „aus", dass der zweite Faktor anderswo ausgeschaltet wurde; nur im Web, kein neuer Code im Vertrag. `cd-u19`, geprüft von `cd-zaehler`; zusammengeführt. |
| 06.12.2026 | **U4 in ulh: keine Mindestfassung, kein Schema-Zugang auf einem API-Knoten.** ulh prüft keine Mindestfassung von `cd-api`, darum kommt das erste cd-Release erst, wenn `cd-api migrate -node` (#280) und die Auspackstufe (#283) in `main` sind (beide zusammengeführt); scheitert `migrate`, bricht `cd-api.sh` ab, und `migrate_password` in der answer.yaml führt zum Abbruch, weil der Schema-Zugang nie auf einem API-Knoten liegt. Sofort und unabhängig vom Rahmen (Zeile „ulh: `execute.sh` …"): Die cd-Skripte nehmen ihre Geheimnisse aus dem Export (`export -n`), und `jq` liest das migrate-Passwort mit `--rawfile` statt `--arg`. `cd-ulh`, U4 geprüft von `cd-tools`; liegt im lokalen ulh-Zweig `cd-umbenennung`, Push und PR nach ulh-`main` macht Thomas. |
| 06.12.2026 | **A22, Umsetzung (PR #290): Abweichungen angenommen.** `restore-app` hält die App selbst an und startet sie wieder, statt eine deaktivierte App zu verlangen, weil der Controller keinen Weg zum Deaktivieren hatte (angenommen, weil die Sperre die App während des absturzfesten Tauschs festhält); Container entstehen nicht aus der Sicherung, nach dem Rückweg des ganzen Rechners wird jede App neu aktiviert (steht in `LIESMICH.txt` jedes Laufs), und inaktive Apps werden nicht gesichert, weil ihre fscrypt-Daten gesperrt sind (Lücke, für `docs/was-fehlt.md`). Eine SQLite-Datenbank (Controller und API) wird über `backup.PutDB` nur zurückgelegt, wenn kein `-wal` oder `-shm` daneben liegt, mit Sync von Datei und Ordner; ein liegengebliebenes Journal wird abgelehnt, nicht gelöscht, weil SQLite es sonst auf die zurückgelegte Datenbank anwendete und es die letzten Schreibvorgänge der anderen tragen kann. `cd-sicherung`, geprüft von `cd-zaehler` und `cd-ctl`; zusammengeführt, das Fenster kam mit #329 (ersetzt #322). |
| 06.12.2026 | **App entfernen: dieselbe Sperre wie die Sicherung (PR #305).** Deaktivieren, Deinstallieren und `delete-data` halten im Controller den Guard aus #290 (`backup.Locks.Try`) statt einer eigenen Sperre, sonst schlössen sich Rücksicherung und Deinstallieren nicht aus; ist er belegt, kommt `E_LIMIT` ohne Warten, und ein App-Kanal, der vor dem Schreiben der Zeile durch die Zugangsprüfung kam, liest sie unter dem Guard noch einmal. Deinstallieren und `delete-data` ohne Zeile antworten `ok` und nehmen Reste unter `DataDirOf` und den Benutzer trotzdem mit (unterschriebene Root-Aufgabe, nur Pfade unter `DataDirOf`). `cd-zaehler`, geprüft von `cd-ctl`; zusammengeführt. |
| 06.12.2026 | **App entfernen: erst die cgroup, dann der Benutzer (PR #305).** Jeder Weg zu `DropUser` (Deinstallieren, `delete-data`, Rücknahme einer gescheiterten Erstaktivierung) beendet vorher die cgroup der App; scheitert das bei `delete-data`, wird nichts gelöscht. `DropUser` lehnt mit `ErrUserBusy` ab, solange die cgroup noch einen Prozess hält, auch wenn der Benutzer schon fehlt: kein `userdel`, die Sub-UID-Bereiche bleiben. Grund: Die Prozesse unter den Sub-UIDs (der Container) enden mit der cgroup, die unter der UID der App beendet `DropUser` selbst (Zeile „App entfernen (Aufgabe 17)"). `cd-zaehler`, geprüft von `cd-ctl`; zusammengeführt. |
| 06.12.2026 | **Abbild und aufgehobene Daten (PR #326, #304).** Deinstallieren nimmt das Abbild weg, das die Zeile in `App.Image` nennt (P5), nie mit `rmi --all`; scheitert das, gibt es eine Warnzeile, und das Deinstallieren läuft weiter. Die API bedient `delete-data` selbst, statt es ans Relay durchzureichen, weil ihre Zeile der aufgehobenen Daten sonst für immer stehen bliebe; eine installierte App bekommt `E_FORBIDDEN`, und die Zeile verschwindet erst nach dem Ja des Controllers. `cd-zaehler` (#326, geprüft von `cd-ctl`), `cd-saetze` (#304), beide zusammengeführt. |
| 06.12.2026 | **MariaDB, Fehler 1020 (PR #313): Wer eine Zeile liest und dann schreibt, sperrt sie beim Lesen; 1020 wird nicht wiederholt.** Der erste echte Lauf gegen MariaDB 11.8 brach `concurrent_totp` mit 1020 ab, weil `UserSetTOTP` ohne `FOR UPDATE` las (ab 11.6 gilt `innodb_snapshot_isolation=ON`); `UserSetTOTP` und `userWrite` lesen jetzt wie `LockTake` mit Zeilensperre, jede andere Transaktion in `sqlstore` ist im PR bewertet. 1020 kommt nicht in `Retry`, weil eine Wiederholung eine fehlende Zeilensperre vor der MariaDB-Prüfung versteckte; die Klausel `AND totp = ?` aus #298 bleibt, obwohl heute kein Fall sie sieht, weil sie als einziger Schutz nicht davon abhängt, dass das Lesen die Zeile hält. `cd-db`, geprüft von `cd-tools` mit echtem MariaDB; zusammengeführt. |
| 06.12.2026 | **Controller-Update: gesund heißt `active` im selben Start (PR #317).** `healthy()` liest die `InvocationID` der Unit direkt nach dem Neustart und noch einmal nach `Alive` (`systemctl show`, Argumentliste); gesund ist nur `active` mit derselben ID, eine unlesbare, leere oder falsch geformte ID führt zur Rücknahme. Grund: Mit `Restart=on-failure` ist ein Programm, das immer wieder abstürzt, nach jedem Neustart kurz `active`, und die eine Probe von vorher hielt es dann für gesund (systemd 257: 12 von 150 Proben `active`); auf diese Rücknahme setzt auch die Startprüfung (Zeile „Startprüfung …", gebaut in #310). `cd-ctl`, geprüft von `cd-zaehler`; zusammengeführt, `Systemd.Invocation` lief noch nie gegen ein echtes systemd. |
| 06.12.2026 | **A31 (PR #324): Die Attrappe `shell/fake-link.js` kommt nicht ins Release.** `pack-release.sh` und `webSkip` schließen sie aus, und nur der `standIn()`-Zweig lädt sie dynamisch; ihr Name steht bewusst in einer Konstanten (Variante A), damit `TestRealArchiveIsClosed` diese Kante, die kein Release lädt, nicht sieht, denn Variante B hätte die Prüfung für alle ausgeschlossenen Ziele geöffnet, auch für statische Importe. Für den Rest von A31 (Tests von der Attrappe auf den echten Weg, Plan freigegeben) bekommt der Store des Mocks einen Schlüssel aus einer neuen Testsaat, keinen Schlüssel einer anderen Rolle. Fund von `cd-zaehler`, gebaut von `cd-u19`, geprüft von `cd-tools`; zusammengeführt. |
| 06.12.2026 | **Zusammenführen in Zügen (Koordinator).** Freigegebene PRs kommen gemeinsam auf einen Prüfzweig `zug-<k>` aus `origin/main` (ein PR, dessen letzter eigener Lauf rot war, nicht abgebrochen und nicht durch die Infrastruktur, bleibt draußen); ist dessen CI grün, werden sie der Reihe nach mit `gh pr merge --merge` zusammengeführt, bei gestapelten Zügen erst, wenn der Baum von `main` gleich dem Basisbaum des Zuges ist. Vor dem Push laufen `go build ./...` und `go vet ./...` mit `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`, weil `vet` unter Windows die `*_linux_test.go` nicht sieht und eine doppelte Hilfsfunktion zweier PRs sonst erst in der CI auffiele. Grund: `main` ist nicht geschützt, die CI braucht je Lauf etwa 15 Minuten, und einzeln grüne PRs können zusammen rot sein (Zug 23: #303 und #306 brachten zusammen 66 Schlüssel in `*-store2.json`, der Lader verwirft mehr als 64). |
| 06.12.2026 | **Flatterfälle (save.spec.js:26, PR #334): Behoben wird nur ein nachgewiesener Mechanismus.** Er muss deterministisch nachgestellt sein (vorher rot oder hängend, nachher grün), die Rate wird mit `--repeat-each` vorher und nachher gemessen, und Wiederholungen, längere Fristen oder `skip` gelten nicht als Lösung. Findet sich nach etwa einer Stunde kein Mechanismus, kommt der Fall als bekannter Flatterer nach `docs/was-fehlt.md`, so save.spec.js:26 (WebKit; die Antwort ging zwischen `php -S` und Browser verloren, unbelegt); #334 behebt zwei dabei gefundene, nachgestellte Fehler im Mock-Proxy und sagt, dass es den Flatterer nicht heilt. Entscheidung des Koordinators; `cd-web-teilfehlt`, zusammengeführt. |
| 06.12.2026 | **Tests als root: Signale, Löschen von Benutzern und fremde Dateien nur gegen selbst angelegte Testbenutzer.** Die UID kommt aus Name oder HOME des Testbenutzers und wird nie errechnet, vor jedem Signal oder Löschen bestätigt `id -nu` den Namen; nie UID 0, nie eine UID ab 1000. Grund: Am 06.12. um 21:53 traf ein Mutant mit errechneter UID (`uid+1`) in WSL den Benutzer von Thomas (uid 1000) und beendete dessen Prozesse. Regel des Koordinators für alle Sitzungen mit root-Läufen (`cd-zaehler`, `cd-ctl`, `cd-tools`). |
| 07.12.2026 | **Ein grüner PR-Lauf ersetzt den Zug, wenn er denselben Baum prüft (Koordinator).** Enthält der Kopf eines freigegebenen PR schon das aktuelle `main` und bewegt sich `main` bis zum Merge nicht, hat `main` nach `gh pr merge --merge` den Baum, den der PR-Lauf geprüft hat; dessen grüner Lauf ersetzt dann den Zug (zuerst #330). Der erwartete Baum wird vorher mit `git merge-tree --write-tree origin/main <Kopf>` berechnet und nach dem Merge mit dem Baum von `main` verglichen. Ein PR, der nur Dokumente ändert, die kein Fall liest, braucht ebenfalls keinen Zug (#335). Grund: Ein Zug kostet einen ganzen CI-Lauf, und derselbe Baum wird durch einen zweiten Lauf nicht sicherer. Die Grenze: Die Fuzz-Teile laufen weder im Zug noch im PR-Lauf, nur auf `main`; ein Fund dort zeigt sich darum erst nach dem Merge (A33 in `docs/was-fehlt.md`). |
| 07.12.2026 | **A22 (1)–(4): Was der Sicherung noch fehlte (Koordinator, Pläne von `cd-ulh` und `cd-sicherung`).** (1) ulh legt `/var/backups/cd` (0755, root) mit `controller/` (0700, root) und, wo die API ihre SQLite selbst hält, `api/` (0700, Benutzer der API, heute root) nur bei der Installation an und nur, wenn `/var/backups/cd` noch fehlt; `configure` und Updates legen nichts an und ändern keinen Besitz, sonst schriebe ein Update auf die Systemplatte statt auf das eingehängte Ziel. Der nächtliche Lauf läuft als Benutzer seines Dienstes, um 02:30 mit bis zu 30 Minuten Streuung, mit `Persistent=true` und `RequiresMountsFor=/var/backups/cd`. (2) Inaktive Apps werden mitgesichert: Der Controller entsperrt ihre Daten vor dem Packen und vor `restore-app` mit derselben Funktion wie beim Start, startet sie aber nicht; der Schlüssel bleibt bis zum nächsten Neustart im Kernel, wie bei jeder inaktiven App ohne Neustart. Scheitert das Entsperren, wird die App übersprungen und die Meldung des Laufs nennt sie, denn jeder Fehler einer App bricht den ganzen Lauf ab, und eine gesperrte App kostete sonst jede Nacht die ganze Sicherung. (3) `Prune` entfernt auch einen Ordner mit dem Namen eines Laufs, der gar keine Indexdatei hat und dessen jüngste Änderung (Ordner und Einträge) älter als 24 Stunden ist; ein Ordner mit einem Index, der unter den eigenen Schlüsseln nicht hält, gehört einer anderen Anlage oder einem älteren Schlüssel und bleibt. (4) Schreibrecht für Gruppe oder andere wird gemeldet (Logzeile und ein Satz in jeder Laufmeldung), nicht abgelehnt: Scheitert `OpenStore`, bietet der Controller `cd.backup` gar nicht an, und eine Ablehnung hätte bestehende Einhängungen mit `0777` nach einem Update still ohne Sicherung gelassen. Den Besitzer prüft CirroDesk nicht, weil NFS mit `root_squash` und SMB mit `uid=` ihn einem Benutzer des NAS geben. Grund für (2) bis (4): Stabilität vor Sicherheit. |
| 07.12.2026 | **A32: Lizenzen im laufenden Betrieb (Koordinator; Controller #340 von `cd-ctl`, API nach Plan von `cd-migrate`).** Der Controller sieht alle 15 Minuten nach, mit derselben Entscheidung wie beim Start; eine Lizenz, die er nicht lesen kann, stoppt nichts (eine Warnzeile je App und Runde). Ist eine Lizenz über die Übergangsfrist hinaus abgelaufen, beendet er unter dem Guard der App deren Kanäle mit `E_LICENSE` und stoppt den Container; die App bleibt aktiv, ihre Daten bleiben, wie sie sind. Bringt eine neue Lizenz eine App von „darf nicht laufen“ auf „darf laufen“, wird sie zum Start vorgemerkt; die Vormerkung geht erst nach einem gelungenen Start weg, sodass ein belegter Guard oder ein gescheiterter Start in der nächsten Runde wiederholt wird. Die API schickt eine erfolgreich genommene Lizenz sofort an den Knoten der App, entkoppelt von der Antwort an den Admin: höchstens ein Schicken je Knoten, weitere Auslöser merken genau eine weitere Runde vor, die Lizenz wird beim Schicken frisch gelesen, ein Fehler steht nur im Log, und `hello` bleibt der Rückweg. Ausgelöst wird auch, wenn die eingereichte Lizenz nicht neuer war, denn der Controller behält nur Neueres. Grund: Die Antwort an den Admin darf nicht auf einen Controller warten, und kein Wunsch darf verloren gehen. |
| 07.12.2026 | **U32: Eine Audit-Zeile je weitergereichtem Kanal, geschrieben vom Relay (Koordinator, Plan von `cd-zaehler`).** Schließt der Controller mit einem Fehler, steht dessen Code mit dem Grund `reason.NodeRefused` („Der Rechner hat die Aufgabe abgelehnt.“) im Audit; schließt er mit `ok`, steht „ok“ da; beendet die API den Kanal selbst, ihr Code mit `reason.ForCode`; schließt die Shell, „ok“. Ein Code der Shell kommt nie ins Audit: Er ist Text des Browsers, und ein Benutzer könnte damit seine eigenen Zeilen etwa als `E_FORBIDDEN` erscheinen lassen. Es zählt der erste Code, den das Relay sieht, nicht der, den die Shell zuerst sandte. `coreapp` schreibt für weitergereichte Kanäle keine eigene Zeile. |
| 07.12.2026 | **P9: „Belegt“ ist, was `Retry` wiederholt, auch 1047.** Ein Galera-Knoten, der noch nicht bereit ist, kommt meist von selbst wieder, und der Lastverteiler nimmt ihn heraus; dafür ist `E_BUSY` die richtige Antwort, nicht `E_UNREACHABLE`. Entscheidung des Koordinators auf die Prüfung von `cd-db` (#337). |
| 07.12.2026 | **U10 Stufe 2 zurückgestellt (Koordinator).** Jedes Update installiert weiter alle Teile. Grund: Stabilität. Wer nach Programmnummer überspringt, verlässt sich darauf, dass jede Änderung die `VERSION` ihres Teils erhöht, und das prüft nichts. Wieder aufnehmen, wenn eine Prüfung im Bau das sicherstellt. |
| 07.12.2026 | **A22 (2), Nachtrag: `restore-app` einer inaktiven App wird abgelehnt („erst aktivieren“) (Koordinator).** Das Aktivieren ruft kein `Recover` (`apps/server-controller/classes/install/activate.go`), und ein Tausch im Ordner einer inaktiven App ließe nach einem Absturz einen halben Tausch liegen. Gesichert werden inaktive Apps weiter; zurück kommen sie nach dem Aktivieren oder mit der ganzen Maschine. |
| 07.12.2026 | **Meldungen der Sicherung enthalten nur Anzahl und IDs (Koordinator, Prüfungen von #346 und #348).** Den Grund schreibt die Warnzeile. Ein Wächter hält jede Meldung bei `wire.MaxMessageText` und gültigem Text, weil die Shell eine ungültige Meldung ganz verwirft. Der Satz zu den Rechten des Ordners wird nie abgeschnitten. Ein Fehler beim Aufräumen macht einen Lauf nicht zum Fehler. |
| 07.12.2026 | **`TimeoutStartSec=20h` für die Oneshot-Units der nächtlichen Sicherung (ulh) (Koordinator).** Der `flock` wird mit dem Prozess frei. 20 Stunden beenden keinen echten Lauf, und die nächste Nacht startet sicher. |
| 07.12.2026 | **U37: Benutzer und Daten nimmt eine gescheiterte Aktivierung nur zurück, wenn es vorher gar keine Zeile gab (Koordinator).** Behaltene Daten (`remove` mit KeepData: Zeile ohne Version) bleiben. Heute hält `activate.go` eine solche Zeile für „nicht installiert“ und löscht beim Zurücknehmen Benutzer und Daten (`docs/was-fehlt.md`, U37). |
| 07.12.2026 | **U39: Jedes CLOSE der Shell auf einem weitergereichten Kanal beantwortet die API mit CLOSE (Koordinator).** So verlangt es `shared/README.md`, „Öffnen, Schließen, Freigabe“. Wartende auf Freigabe brechen ab, die Antwort ist ok ohne Fehler-Log. Heute bekommt die Shell keine Antwort (`docs/was-fehlt.md`, U39). |
| 07.12.2026 | **U42: Ein Fehler von `link.Write` heißt immer, dass die Leitung zu ist (Koordinator).** Ein abgebrochener ctx verzögert das Schreiben höchstens um `WriteWait`, und `WriteWait` ist nie kürzer als die Lebendprüfung der Leitung. Heute versiegelt `link.Write` vor dem Schreiben, und ein abgebrochener ctx verbraucht die Nonce (`docs/was-fehlt.md`, U42). |
| 07.12.2026 | **HTML-Verbot statt Fälle (Koordinator).** Mutanten, die unter der Grammatik gleichwertig sind, bekommen keinen künstlichen Fall. Sie werden statisch verboten: ein Check auf HTML-Senken in `apps/web` außer `tests/`, mit festen Ausnahmen (`docs/was-fehlt.md`, Bau-Liste, tools). |
| 07.12.2026 | **U36: Die Grenze eines Lizenz-Durchgangs ist die Stille, nicht die Summe (Koordinator, Befund P356-1).** Ein Lizenz-Durchgang (`hello` und die Runde nach `licenceTaken`) hat keine Gesamtfrist. Er bricht erst ab, wenn ein Aufruf seine eigene `CallTimeout` verbraucht (die Uhr der API, nie ein Antwortcode) oder der Knoten weg ist (was die API selbst weiß). Beantwortete Aufrufe laufen weiter, bis alle Lizenzen draußen sind; ein stummer Knoten kostet höchstens eine Aufruffrist plus 30 s Lesen. Das ersetzt die Vorgabe „Wartezeit insgesamt ≤ eine Aufruffrist“, weil die Gesamtfrist die hinteren Lizenzen eines langsamen, aber antwortenden Knotens dauerhaft verhungern ließ (`docs/was-fehlt.md`, U36). |
| 07.12.2026 | **U23: Die Größe aufgehobener Daten ist der ganze Datenordner der App (Koordinator).** (a) Gemessen wird `DataDirOf(app)`, also das, was `delete-data` freigibt. (b) `keptData` kommt an Ort und Stelle in die Antwort von `cd.store/controller/uninstall` (`core.UninstallResult`), ohne neue Nummer und ohne neuen Regelsatz: Die Regel „Solange eine Fassung noch nirgends läuft …“ in `shared/README.md` gilt schon, und `cd-v1` läuft nirgends (Zeile A8a vom 06.12.). (c) Ein liegengebliebenes Abbild bekommt keine eigene Zahl. Ein Messfehler lässt das Deinstallieren nie scheitern; 0 heißt „nicht gemessen“ (`docs/was-fehlt.md`, U23). |
| 07.12.2026 | **U47: Ein `halt`, das podman nicht anhalten kann, gibt den Prozessen der App zuerst ihre Gnadenfrist (Koordinator, Weg A).** `kill` bekommt eine eigene Frist (5 s auf `WithoutCancel`, nicht gemessen). Hat podman die App nicht angehalten (`Running` ohne Antwort oder `Stop` mit Fehler), bekommen die Prozesse der cgroup zuerst SIGTERM, nur solche, die nachweislich in der cgroup sind (pidfd, dann `/proc/<pid>/cgroup`); dann wartet `halt` höchstens `StopGrace`, und erst danach kommt `EndCgroup`, mit einer Warn-Zeile. `TestAStopThatFailsIsTheAnswer` wird umgeschrieben, nicht gelöscht. Grund: Stabilität (Gnadenfrist, keine verlorenen Daten) vor Sicherheit (die Prozesse enden). Kommt vor U46. |
| 07.12.2026 | **U48: Eine App, deren Sperre ein anderer Kanal hält, antwortet `E_BUSY`, nicht `E_LIMIT` (Koordinator).** Ohne Weiche nach P10, wie im Beschluss P8 vom 06.12.: Neue Codes gehen erst hinaus, wenn alle Teile P10 haben. Ein Pull Request für alles: Controller (drei Stellen), der Vertragskommentar an `CodeBusy`, das Web (`backup.busy` in zwei Schlüssel getrennt, fünf Sprachen) und die API (`coreapp/backup.go`), damit zwischen zwei Zügen kein falscher Satz erscheint. |
| 07.12.2026 | **U49: die API wartet auf das Ende eines Entfernens, statt nach 50 s aufzugeben; keine Wiederholung einer Aufgabe (Schutz gegen ein wieder eingespieltes OPEN) (Koordinator).** Auf dem Call-Kanal gibt es kein Lebenszeichen; die Stille der Sitzungen behebt U50 unter dem Vertrag. Die Kanalzeile des Audits wird mit eigener Frist geschrieben und überlebt die Sitzung. Weg 3′: Bei deactivate, uninstall und delete-data wartet die API auf `WithoutCancel` bis `core.RemoveWait` plus einen Rand; danach schreibt sie Zeile und Audit mit eigener Frist, nicht mit dem Rest der Wartezeit. Weg 1 als Netz: Wird ein Entfernen erst nach dem Ende seines Kanals fertig, schickt der Controller eine Notiz. Nicht Weg 3: Eine Aufgabe gilt für genau einen Kanal (`access.go:218-222`), lebt höchstens 300 s (`task.go:24`), und nur die Shell kann sie unterschreiben. Weg 2 (eine Meldung „entfernt“ im Vertrag) erst, wenn 3′ und 1 nicht reichen. Die Konstante und die Notiz kommen mit U46 (cd-ctl), den API-Teil baut cd-dbknoten nach U46. |
| 07.12.2026 | **Notizen eines Controllers, die eine App nennen, gehen nur an Verwalter (Koordinator, bestätigt am 10.12.).** Eine Notiz mit `App` erreicht nur Sitzungen, deren Benutzer laut der Vertrauensliste der Anmeldung Verwalter ist (Rolle `admin`); Notizen ohne App gehen weiter an alle. Grund: `rights` behandelt eine nicht installierte App wie ein fehlendes Recht, damit ein Benutzer ohne Recht nichts über die Installation erfährt (`reason.AppUnknown`); eine Notiz an alle Shells hob das auf. Rechte je App bräuchten die Datenbank im einzigen Leser des Tunnels, darum entscheidet die Rolle. Bisher offen, genannt in `server/server.go:890-897`; bis U46 schickte kein Controller eine Notiz. Bekannte Grenze: Wer seit der Anmeldung die Rolle verloren hat, sieht solche Notizen bis zur nächsten Anmeldung; die neueste Liste fiele ohne Zwischenspeicher auf die Datenbank zurück, und das ist im Leser des Tunnels nicht erlaubt. Gebaut in #380 (cd-dbknoten), in `main` seit Zug 52 (10.12.), vor der ersten Notiz aus U46. |
| 10.12.2026 | **`E_TIMEOUT` bekommt einen Grund ohne Schuldigen (Koordinator).** „Es kam nicht rechtzeitig eine Antwort.“ statt `NodeAway`. Nicht jede Quelle liegt am Rechner: `api/browser/input.go:113` endet so, wenn der Browser nicht rechtzeitig schickt. Der Abschnitt in `docs/vertraege-v1.2.md:5979` bleibt als Bericht stehen. Bau cd-zaehler nach U34, Prüfer cd-migrate (U51). |
| 10.12.2026 | **Eine Aufgabe, deren Verbrauch offen ist, bleibt abgelehnt (Koordinator).** Scheitert `OnceCreate` (`api/rights/check.go:155`), antwortet `rights.Check` heute bei jedem Fehler `E_VERIFY` mit `TaskSpent`, auch bei belegter Datenbank. Was sich daran ändert, ist zu prüfen; fail-closed bleibt, solange offen ist, ob die Aufgabe verbraucht wurde (U54). |
| 10.12.2026 | **`rights.Check` antwortet bei belegter Datenbank `E_BUSY` (Koordinator).** Mit `reason.DB` (`api/rights/check.go:84`), als Teil des Rests von U7 in #385 (cd-migrate). Prüfer ist cd-dbknoten statt cd-wire. |
| 10.12.2026 | **Der Vertrag nennt den dritten Ausgang eines App-Kanals (Koordinator).** Kommt keine erste GRANT binnen einer festen Frist, endet der Kanal mit `E_TIMEOUT`; der Vertrag nennt keine Zahl (P386-1, U34, #386). |
| 10.12.2026 | **Jede Sitzungsleitung bekommt alle 20 s einen Ping (Koordinator).** Gemessen: Apache 2.4.52 gibt eine stille Leitung nach 65 s auf, 2.4.58 nach 300 s. Dazu eine Sperre am Anfang von `tools/apache-stille.sh` (P387-1). U50, #387. |
| 10.12.2026 | **Plan für U52 frei (Koordinator).** Mit einem eigenen Zweig im Terminal für `E_BUSY` und `ReasonHeld`; Bau cd-wire nach U48. |
| 10.12.2026 | **A31 Schritt 4 ist frei, mit Auflagen (Koordinator).** cd-u19; die zwei hardcore-Fälle bleiben bis Schritt 5 auf `STAND_IN`. |
| 10.12.2026 | **Ein neuer Satz für „belegt“ im Fenster „Sicherung“ (Koordinator).** In fünf Sprachen (P381-2, U48, #381). |
| 10.12.2026 | **Der Ping geht nur über eine stille Leitung (Koordinator).** Fund Z1 von cd-zaehler in #387: Die WebSocket-Bibliothek gibt jedem Ping eine feste Schreibfrist von 5 s. Nahm der Browser langsam ab, endete die Sitzung darum nach 5,11 s statt erst nach `link.WriteWait`. Jetzt schickt die API einen Ping nur, wenn sie 20 s lang nichts geschrieben hat und gerade nichts schreibt. Ein Ping, der sich nicht schreiben lässt, ist kein Grund, die Leitung zu beenden; das tut nur ein ausbleibendes Pong. Der Vertrag sagt das statt „alle 20 Sekunden“ und nennt den Rest: Nimmt der Browser seit mindestens 20 s nichts ab, lässt sich der Ping nicht schreiben, und die Bibliothek schließt nach 5 s. Das ersetzt den Wortlaut „alle 20 s“ der Zeile vom selben Tag oben. Z2 (`halt()` mitten im Schreiben eines Pings) bleibt ohne Auflage und steht als bekanntes Fenster im PR. U50, #387. |
| 10.12.2026 | **Ein Entfernen läuft zu Ende, höchstens `core.RemoveWait` = 20 min (Koordinator).** Vertrag in `shared/README.md`, „Entfernen läuft zu Ende“: Hält der Controller die App, laufen `deactivate`, `uninstall` und `delete-data` zu Ende, auch wenn ihr Kanal vorher endet. Wird eines erst danach fertig oder bleibt es an einem Schritt stehen, sagt der Controller das den Verwaltern mit einer Notiz; dieselbe Aktion noch einmal auszulösen setzt fort. Die 20 min sind nicht gemessen. Sie sind die Summe der Fristen des Controllers, 14 min 25 s (sieben Schritte zu je 2 min, `runtime.StopGrace` und rund 15 s für die übrigen Grenzen in `runtime`), plus einem Rand für die Datenbank des Controllers, deren Aufrufe keine eigene Frist haben, und für den Tunnel. Ein Test hält die Summe darunter. Der Kommentar „the API waits this long (U49)“ an `RemoveWait` wird erst mit dem API-Teil von U49 (cd-dbknoten) wahr; dessen eigener Rand bleibt klein, weil der Rand schon in `RemoveWait` steckt. U46, #388 (cd-ctl), Prüfer cd-sicherung. |
| 10.12.2026 | **Hat das Beenden der cgroup Prozesse gefunden, folgt ein `podman stop` (Koordinator).** U53: Fand `TermCgroup` Prozesse, folgt nach `EndCgroup` ein `podman stop` mit eigener Frist, dessen Fehler verworfen wird. Sonst bleibt podmans Eintrag auf `running`, und der nächste Stop scheitert. Die Bedingung ist „es gab Prozesse“, nicht „die cgroup war nach der Frist nicht leer“ (K1 aus der Prüfung): Auch wenn das SIGTERM allein reicht, hat podman die Prozesse nicht selbst beendet, und sein Eintrag kann genauso stehen bleiben. Hängt podman, kostet dieser Stop bis zu 2 min und 5 s; das ist in `RemoveWait` eingerechnet. Ob das Beenden töten musste, wüsste nur eine Änderung an `System`, und die lohnt sich hier nicht. Dazu P382-2: eine Warnung im Journal, wenn der Stop scheiterte, auch über einer leeren cgroup. #388. |
| 10.12.2026 | **U54 geht an cd-migrate, zuerst lesen und planen (Koordinator).** Gebaut wird nach #385, weil beide `api/rights/check.go` ändern. `E_BUSY` wird nur, was sicher „nicht verbraucht, nur belegt“ heißt; ein zweiter Versuch darf die Aktion nie zweimal auslösen. |
| 10.12.2026 | **U14 ist geschlossen, ohne Messung auf dem Runner (Koordinator).** Gelesen von cd-tools: Gestückelt werden die Lesegrenzen des Pseudoterminals in `pumpOut` (`apps/server-controller/classes/terminal/terminal.go:350`). `TestAFaultEndsTheTerminalAtOnce` hängt seit `7a946603` nicht mehr daran, weil sein `brokenChannel` jeden Schreibvorgang scheitern lässt, und seit dem 06.12. geht kein roter Lauf auf ihn zurück. Ein Benutzer merkt das Stückeln nicht, denn der Browser dekodiert mit einem `TextDecoder` und `{ stream: true }`. Eine Messung wäre nur Neugier, darum wird dafür nichts gebaut. Die Abschnitte zur Geschichte in `docs/was-fehlt.md` und `docs/vertraege-v1.2.md` bleiben, wie sie sind. |
| 10.12.2026 | **Ein Galera-1047 beim COMMIT wird weiter wiederholt (Koordinator, nach cd-db).** Der Fehler entsteht nur vor der Ausführung (`sql_parse.cc`, `wsrep_mysqld.cc`); ein abgewiesenes COMMIT hat nichts repliziert, darum ist der zweite Versuch richtig. Aus den Quellen von MariaDB gelesen, nicht gemessen. |
| 10.12.2026 | **Ein Galera-1213 nach `CONN_FAIL` wird weiter wiederholt (Koordinator, nach cd-db).** Ein Restfall bleibt: Fallen ein BF-Abbruch nach dem Senden und der Verlust der Primärkomponente zusammen, kann ein Erfolg als `dbapi.ErrUsed` gemeldet werden, bei `LogAdd`, `OnceCreate`, `OnceUse` und `UserSetTOTP`. Nichts wird dabei doppelt wirksam, und jede dieser Antworten lehnt ab (fail-closed). Darum kommen nur Kommentare in `sqlstore` (#391, cd-db, seit Zug 55 in `main`), keine Änderung am Code und keine Nonce für `OnceUse`. Aus den Quellen gelesen, nicht gemessen. |
| 10.12.2026 | **#385 prüft cd-db statt cd-dbknoten (Koordinator).** Es geht um `ErrBusy` von der Seite der Datenbank. cd-dbknoten prüft weiter #384 und baut danach den API-Teil von U49. Das ersetzt den Prüfer in der Zeile zu `rights.Check` oben. |
| 10.12.2026 | **Ein App-Kanal wartet begrenzt auf eine gehaltene App (U55, Koordinator).** Ein App-Kanal hält `appGuard` vom Prüfen bis zum Start des Containers, darum bekommt ein zweites Fenster derselben App seit U52 kurz `E_BUSY`. Gemessen dauerte `podman ps` unter der Sperre 1153 bis 1347 ms (WSL). Entschieden: Nur App-Kanäle warten, und zwar begrenzt, etwa 12 s. Nicht 15 s, weil `relay.FirstGrantWait` und `keptTimeout` schon diese Länge haben. Dazu bekommen `podman ps` und der Start in `ensure` eigene Fristen. Bau cd-ctl. |
| 10.12.2026 | **Die Linux-Prüfung nimmt Go 1.27.5, `go.mod` bleibt bei `toolchain go1.27.2` (Koordinator).** Ab etwa 22:30 UTC fand `govulncheck` im Job release-gate vier erreichbare Lücken der Standardbibliothek in Go 1.27.4, das `setup-go` aus der Zeile `go 1.27` ableitete (GO-2026-7038, -7049, -7051, -7052, behoben in 1.27.5). #402 legt die Fassung einmal oben im Workflow fest (`GO_VERSION`), alle `setup-go`-Schritte lesen sie dort. Die Zeile `toolchain` anzuheben ließe jede Maschine, die hier baut, go1.27.5 selbst herunterladen; das entscheidet Thomas. Bis #402 in `main` war, zählte ein Lauf als grün, wenn nur release-gate rot war und nur mit genau diesen vier Lücken; seitdem muss jeder Lauf ganz grün sein. |
| 11.12.2026 | **U28: zwei Diagnosezeilen im Mock statt der Spur eines CI-Jobs (Koordinator).** Die Zeilen sollen trennen, ob die Antwort hinausging und WebKit sie nicht verarbeitete (c) oder die Anfrage nie beim Mock ankam (d). Bau cd-web-terminal nach #403 (#405), Prüfer cd-tools und der Koordinator. |
| 11.12.2026 | **#401 braucht kein eigenes FREI von cd-dbknoten für den Schritt von 4 s auf 6 s (Koordinator).** Er setzt dessen eigenen Kleinpunkt (K401-1) mit dessen eigener Messung um, ändert nur einen Testwert, und der Lauf war ganz grün. |
| 11.12.2026 | **Ein Merge nach `main` bricht den laufenden main-Lauf ab (Concurrency, `cancel-in-progress`, `.github/workflows/linux.yml:46-48`). Der Koordinator führt darum nichts zusammen, solange der main-Lauf eines Commits läuft, der Code ändert. Der main-Lauf eines Commits, der nur `docs/` ändert, darf abbrechen, weil der nächste Lauf denselben Code prüft (Koordinator).** Angewandt bei #406 (gewartet auf 48777588604 mit den Fuzz-Teilen) und bei #405 (Abbruch von 48784546474 auf `eb723c31`). |
| 11.12.2026 | **Ein Fehler der Shell, der Menschen trifft, bekommt einen eigenen PR mit eigenem Fall, auch wenn ein Test-PR ihn aufgedeckt hat (Koordinator).** Angewandt bei P403-1: #408 vor #403 statt einer Wartezeile in #403. |
| 11.12.2026 | **Innerhalb eines Zugs werden die PRs direkt nacheinander zusammengeführt; der main-Lauf des letzten Merges prüft den ganzen Zug. Die Regel „kein Merge, solange der main-Lauf eines Code-Commits läuft“ gilt zwischen Zügen, nicht innerhalb eines Zugs (Koordinator).** Angewandt bei Zug 59 (#401, #397) und Zug 61 (#408, #403). Sie ergänzt die Zeile vom 11.12. zu den main-Läufen. |
| 11.12.2026 | **Ein Notbehelf, der einen Test an einem bekannten Fehler vorbeiführt, kommt als eigener kleiner PR vor allen anderen, damit kein Lauf mehr daran scheitert; der Fix des Fehlers nimmt ihn wieder heraus (Koordinator).** Angewandt bei #410 (Wartezeile in `desktop-keyboard.spec.js:53` für U56). |
| 11.12.2026 | **Eine Karte, die auf Thomas wartet, kann der Koordinator einem freien Partner geben; die Karte wird dann zurückgezogen (Koordinator).** Angewandt bei U56: cd-web-klein statt der Karte cd-terminal-fokus. |

## 7. Fremdcode-Kandidaten

Vor der Übernahme prüfen: Lizenz, Pflege, Größe. Jede Lizenz muss mit der AGPL-3.0 vereinbar
sein. Übernahme per `go mod vendor`, Herkunft in `THIRD-PARTY.md`.

| Zweck | Kandidat | Stand |
|---|---|---|
| SQLite ohne cgo, Verschlüsselung AES-256-XTS | `github.com/ncruces/go-sqlite3` mit `vfs/xts` | Übernommen am 22.09.2026: v0.35.5, MIT, reines Go, AES-256 bei 64-Byte-Schlüssel. Bringt SQLite selbst als WebAssembly (MIT-0) und julianday (MIT) mit. |
| MariaDB | `github.com/go-sql-driver/mysql` | Übernommen am 22.09.2026: v1.10.1, MPL-2.0. Keine seiner Dateien trägt den Vermerk „Incompatible With Secondary Licenses“, deshalb mit der AGPL-3.0 vereinbar. |
| WebSocket | `github.com/coder/websocket` | Übernommen am 22.09.2026: v1.8.15, ISC, ohne weitere Module. |
| Argon2id | `golang.org/x/crypto/argon2` | Übernommen in Plan 0: v0.57.0, BSD-3-Clause, in `shared/proof` |
| Passwortschlüssel im Browser | Argon2id aus einer kopierten, geprüften JavaScript-Umsetzung (Kandidat: `@noble/hashes`); kein PBKDF2-Ausweg (21.09.2026) | zu prüfen |
| TOTP | `github.com/pquerna/otp` | Übernommen am 22.09.2026: v1.5.0, Apache-2.0; bringt barcode (MIT) für den QR-Code der Einrichtung mit, zusammen 0,15 MB. Eigene Umsetzung nach RFC 6238 damit nicht nötig. |
| WebAuthn (Passkeys, FIDO2) | `github.com/go-webauthn/webauthn` | Übernommen am 22.09.2026: v0.18.2, BSD-3-Clause; bringt acht weitere Module mit (CBOR, TPM, JWT, Metadaten), alle vereinbar. Siehe `THIRD-PARTY.md`. |
| Noise-Tunnel | `github.com/flynn/noise` | Übernommen in Plan 0: v1.1.0, BSD-3-Clause, in `shared/noisep` |
| Browser-Tests (nur Tests, nicht Teil von CirroDesk) | Playwright per npm in `apps/web/tests/` | erlaubt seit 19.09.2026 |
| Noise im Browser (Ende zu Ende) | JavaScript-Umsetzung ohne npm | zu prüfen; findet sich keine geprüfte, dann eigene Umsetzung des Ablaufs nach der Spezifikation, getestet mit den offiziellen Testvektoren. Die Kryptografie selbst kommt aus der Web Crypto API des Browsers. |
