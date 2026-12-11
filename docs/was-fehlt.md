# Was fehlt, bis das jemand anderes benutzen kann

**Geschrieben am 30.10.2026.** Diese Datei baut nichts und entscheidet nichts. Sie ist eine
Landkarte.

## Stand am 06.12.2026 (Koordinator)

Die Liste vom 20.11.2026 gilt für `d359b96a` (#252). Seitdem kamen 81 Pull Requests nach
`main`: #253 bis #262 noch am 20.11. (darunter die Liste selbst, #254), #263 am 02.12., dann #264 bis
#335 außer #308 und #314 (beide offen) vom 06.12. bis 01:01 am 07.12.; #322 ging in #329 auf.
Gemessen ist an `main` `c5b39efb` (Merge von #335, 2035 Commits), an ulh und auf GitHub; jede
Zeilenangabe unten gilt für diesen Stand. Die Nummern vom 20.11. bleiben, neue Zeilen zählen weiter
(A31–A34, U20–U54). Die Abschnitte ab „Stand am 20.11.2026" bleiben als Geschichte stehen.

**Das Wichtigste**

- **Die Liste vom 20.11. ist fast abgearbeitet.** Von ihren 69 Zeilen sind 54 zu (am 20.11.: 22),
  eine ohne Code geschlossen (U14, am 10.12.), 8 teilweise und 6 offen; „zu" heißt wie dort: im Code. Offen sind die vier Zeilen, die nur Thomas
  schließen kann (S1, S3, S4, S10), A18 (nur an der Anlage) und U18 (gewollt); P9 (U7) ist seit Zug 55 zu (#337, #385, #384). Neu sind 40
  Zeilen: sechs halten auf (A31–A34, U37, U39), 34 stören (U20–U36, U38, U40–U55). U19, am 20.11. nur eine Notiz, steht
  jetzt in der Tabelle.
- **Beim Nutzer ist davon nichts.** Das letzte Release ist 0.2.2 vom 23.10.2026 (`gh release list`),
  und unter `apps/cli-ulh/` ist ulh-`main` seit dem 07.11. unverändert. Alles liegt in `main` und auf
  dem lokalen ulh-Zweig `cd-umbenennung`. Release und Push gehen nur zusammen, beides macht Thomas.
  Was der Code dafür braucht, ist in `main`: `cd-api migrate -node` (#280) und die Auspackstufe des
  Controllers (#283).
- **`main` ist in einem Fuzz-Teil rot.** Der Lauf auf `c5b39efb` (47719700785) ist in 13 von 14
  Jobs grün; rot ist `FuzzUnpack`, zum zweiten Mal nach dem Lauf 47710329221, und wieder ist die
  Eingabe verloren (A33). Ganz grün war zuletzt der Lauf 47713109842 auf `992265c8`.
- **Am selben Tag gefunden und behoben**, unter anderem: Eine App konnte ihre eigene
  podman-Konfiguration ändern (#302); der Controller bediente vier Aktionen des Vertrags nicht
  (#300, #301, #305); ein Klick-Update legte das Release-Archiv als Programm ab (#283); TOTP verlor
  Schreibvorgänge an der Benutzerzeile (#298, #313). Die ganze Liste steht unten.

**Abkürzungen in den Belegen** wie am 20.11.: `api/`, `ctl/`, `db/` = `apps/server-api/classes/`,
`apps/server-controller/classes/`, `apps/server-db/classes/`; `web/` = `apps/web/public/assets/js/`;
`tests/` = `apps/web/tests/`. `Entwurf` = `docs/superpowers/specs/2026-09-19-ngc-kern-design.md`,
`TE` = `docs/thomas-entscheidet.md`, `Buch` = `docs/vertraege-v1.2.md`.
ulh-Pfade liegen unter `apps/cli-ulh/`; `cdu:` = ulh-Zweig `cd-umbenennung` `0af9c33`.

### ulh

- **ulh-`main`** ist `b6bbd5b` (Merge von ulh-PR #3). Die drei ulh-PRs seit dem 20.11. betreffen nur
  uwh: Von 59 geänderten Dateien liegt keine unter `apps/cli-ulh/` (`git diff --stat 2181c9b
  b6bbd5b`). Die Skripte heißen dort weiter `ngc-*.sh`. Offene ulh-PRs: keine.
- **`cd-umbenennung`** (`0af9c33`) liegt nur lokal in `Z:\GitHub\unknown-helper`: 15 Commits vor
  ulh-`main`, 3 dahinter (`git rev-list --left-right --count`). Am 06.12. kamen sechs dazu: `0d4f5a6`
  (S3a, S5, A8, A21, A23, A26, U11, S11), `a0d5e3b` (S9: `cd-db` aus dem cd-api-Archiv), `5e56875`
  (Flattern in `cd-db.test.sh`), `571439c` (Geheimnisse mit `export -n` aus der Umgebung der
  gestarteten Programme), `1dad27e` (U4: `cd-api migrate -node` vor dem Start; Beitritt über stdin
  mit `cd-api join`) und `0af9c33` (Reihenfolge migrate vor Start, argv-Grenze in den Texten).
- **Prüfsatz:** nicht selbst gemessen. Die ulh-Sitzung meldet für `0af9c33` 966 bestanden, 0 rot.
- `ulh-s3a-kommentar` (`2094cac`) liegt weiter auf GitHub; die Berichtigung S3a steckt jetzt in
  `0d4f5a6`.
- **Offen in ulh:** der Teil von A22 („backups/cd" und „sicherung": 0 Treffer auf `cdu`) und A34.

### Seit dem 20.11. erledigt

| # | Erledigt | Beleg |
|---|---|---|
| S3a | Der Satz über den Release-Schlüssel stimmt, auf `cdu`. | `0d4f5a6` |
| S5 | `cd-all test-key <Datei>`, auf `cdu`; eine private Schlüsseldatei wird abgewiesen. | `0d4f5a6`; `cdu:assets/scripts/cd-all.sh:172,194,1623` |
| S6 | Der Fall dazu: ein Passkey, im Browser angelegt, unterschreibt die Anmeldung. | #276; `tests/shell/login.spec.js:423` |
| S9 | Zu im Code: `cd-db` fährt im cd-api-Archiv mit, ulh installiert es auf den Datenbankknoten, auf `cdu` (`a0d5e3b`), noch nicht auf ulh-`main`. Ein Lauf gegen eine echte MariaDB fehlt (Anlage). | #273; `tools/build-release.sh:205`; `TestThereIsNoDatabasePart` (`tools/release/release_test.go:59`); `a0d5e3b` |
| A1 | Zu im Code: Die API schreibt beim Abweisen eine eigene Zeile. Die Ursache aus R5: Anlage. | #268 |
| A7 | Zu im Code: Die Liste wird nach „Aufnehmen" neu abgefragt. Nachmessung: Anlage. | #276 |
| A8 | Die HSTS-Zeile zählt einmal, auf `cdu`. | `0d4f5a6` |
| A8a | Die Oberfläche meldet fehlende Controller, API-Server und MariaDB-Knoten. | #279, #307; `shared/core/results.go:160` (`PartDB`) |
| A8b | Wie am 20.11. entschieden; der Fall für `OncePeek` ist da. | #264 |
| A8c | Zu im Code: Apache nennt den Arbeiter des Lastverteilers. Ob die Variable beim Protokollieren gesetzt ist: Anlage. | #270; `apps/web/templates/apache-vhost.conf:353` |
| A11 | Rest erledigt: podmans stderr beim `create` bleibt. | #265 |
| A13 | MAC vor dem Verbrauch, drei Fehlversuche sperren den Code, bei Kopplung und Beitritt. | #268; `TestPairChecksTheMACBeforeItSpendsTheSecret` (`api/controllers/pair_test.go:127`), `TestThreeWrongMACsLockAPairingCode` (`:161`), `TestThreeWrongMACsLockAJoinCode` (`api/join/join_test.go:541`) |
| A14 | Rest erledigt: der Text. | #268 |
| A15 | `noexec` auf `/data`, an einem echten podman geprüft; der Fall muss im Root-Job laufen. | #265, #328, #332; `ctl/runtime/podman.go:322`; `TestAttackAppRunsAProgramOutOfData`; `tools/ci-must-run-root.txt` |
| A16 | Die Linux-Prüfung meldet, wenn der Digest alt wird. | #271 |
| A17 | Zu im Code: Rohtasten; das Terminal erkennt das Ende wegen Leerlauf. Ein echtes pty (vi, sudo, less): Anlage. | #296, #309 |
| A19 | `wsrep_dirty_reads=OFF` mit Grund. | #264; `apps/server-db/templates/galera.cnf:36` |
| A21 | `/var/lib/cd/staged` (root, `0700`), auf `cdu`. | `0d4f5a6` |
| A23 | Anleitung für den dbKey aus der alten `controller.json`, ulh-Fall. | #269 (`docs/installation-kleines-system.md:836-859`); `0d4f5a6` |
| A25 | „Jetzt nachsehen" ruft `cd.store/refresh`. | #266 |
| A26 | Kopplungs- und Beitrittscode gelten eine Stunde; die ulh-Texte sagen es. | #267; `shared/tunnel/tunnel.go:35` (`PairLifetime = 3600`); `0d4f5a6` |
| A27, A28 | WSL-Netz; Anleitung Abschnitt 1. | #269 |
| A28a | Zu im Code: `Cache-Control "no-cache"` für `/assets/`. Ob Apache `304` gibt: Anlage. | #270; `apache-vhost.conf:701` |
| A29 | API-Server legen ihren Anker selbst an, mit Rückweg `cd-api anchor`; der Anker geht nur vorwärts, auch beim Koppeln. | #274, #284, #293 |
| A30 | Am 20.11. zusammengeführt. | #257 |
| U1 | Der Fall gegen eine ungeprüfte Liste. | #267 |
| U4 | Zu im Code, P7 (a): `cd-api migrate` liest nur den Datenbankzugang, die API startet es vor jeder neuen API, auch beim Klick-Update; eine neue cd-api startet nicht auf einem älteren Schema. | #280, #283, #289, #306, #310; `ctl/update/migrate.go:119`; `1dad27e`, `0af9c33` |
| U5 | P10: Ein unbekannter Code im CLOSE wird angenommen. | #275 |
| U6 | P8: `E_IDLE` und `service.ExitIdle` (123); das Terminal erkennt es. | #294, #309; `shared/wire/wire.go:484-488`; `shared/service/service.go:38-42` |
| U8 | `store.ValidDownloadURL` prüft Pfad und Query. | #267; `shared/store/catalog.go:238`; `api/appstore/fetch.go:438,477,486` |
| U11 | `/var/lib/cd` `0711`, `release.seq` `0640`, auf `cdu`. | `0d4f5a6` |
| U13 | podmans eigene Zeilen zählen nicht mehr als stderr der App. | #265 |
| U15 | Diese Fassung. | — |

### Am selben Tag gefunden und behoben

| Fund | Behoben | Beleg |
|---|---|---|
| **Sicherheit:** Als `/data` war das ganze HOME der App eingehängt; eine App konnte aus dem Container ihre eigene podman-Konfiguration und ihr Lager ändern. Jetzt nur `DataDirOf(app)/data`. Testanlagen werden deshalb neu aufgesetzt. | #302 | Entwurf :1146; `TestAttackAppWritesThePodmanConfigurationOfItsUser` (Pflicht im Root-Job); #302, „Alte Stände" |
| Der Controller bediente `deactivate`, `uninstall`, `delete-data` und `license` nicht, obwohl die API sie rief. | #300 (Fall: jede Aktion wird bedient), #301, #303, #304, #305, #326, #327 | — |
| Ein Update per Klick legte das Release-tar als Programm ab (Code 126). Jetzt packt `installPart` aus. `TestATarIsNotAProgram` gibt es nicht mehr: Er heißt `TestWhatTheControllerStartsIsTheProgramInsideTheTar`; der Controller-Fall ist `TestInstallUnpacksTheProgramsOfTheReleaseArchive`. | #283, #289 | `tools/release/release_test.go:87`; `ctl/update/install_test.go:1772`; `docs/release-weg.md:305-316` |
| Eine neue cd-api startete auf einem älteren Schema; Fehler kamen erst zur Laufzeit. | #310 | `TestOpenRefusesASchemaBehindTheProgram` |
| `healthy()` hielt eine Absturzschleife unter `Restart=on-failure` für gesund; es gab keine Rücknahme. | #317 | Entwurf :1159 |
| `totp-confirm` und `totp-off` schrieben die ganze Benutzerzeile aus einem früheren Lesen zurück, ohne Transaktion; gleichzeitige Änderungen gingen verloren. | #298 (bedingtes `UserSetTOTP`, `UserLogin` ohne TOTP), #313 | `api/coreapp/desktop.go:379,432`; `db/sqlstore/user.go:271` |
| Ein TOTP-Code galt in seinem Zeitfenster mehrfach. | #298 (`dbapi.OnceTOTP`) | `TestATOTPCodeCountsOnce` (`api/coreapp/desktop_test.go:451`) |
| `totp-begin` und `-confirm` ersetzten einen eingeschalteten Faktor ohne dessen Code; `totp-off` hatte keine Grenze für Fehlversuche. | #285 | Entwurf :1150 |
| Die neue MariaDB-Prüfung fand im ersten Lauf Error 1020: `UserSetTOTP` las ohne `FOR UPDATE`. | #313; Prüfung #315, #316, #319 | `db/sqlstore/user.go:16-26` |
| Beim Entfernen einer App konnten Prozesse ihres Benutzers weiterlaufen; ein gescheitertes `userdel` hieß „kein Benutzer". | #305, #323, #327 | `TestDropUserOnRealPodman` (Pflicht im Root-Job) |
| Zwei PRs brachten zusammen 66 Schlüssel in `*-store2.json`; der Lader verwirft mehr als 64, und die Oberfläche fiel still auf Englisch zurück. Zug 23 und 24 liefen in die Zeitgrenze. | #306 (Schlüssel nach `*-store3.json`, mit Wächter) | `tests/shell/lang-limits.spec.js:17`; Läufe 47696212527, 47697189873 |
| Die Kopplung eines Controllers konnte den Vertrauensanker zurücksetzen. | #284 | Entwurf :1149 |
| Die Attrappe `shell/fake-link.js` ging mit ins Release. | #324 | A31 |
| Ein Klick-Update von cd-api migrierte nicht vorher. | #306 | — |
| Flatterfälle: Fokus im Terminal unter WebKit, späte Rahmen nach dem CLOSE, ein Kanal vor seinem Start beendet, der Link vor dem Schließen des Sockets, eine abgebrochene PHP-Antwort im Mock. | #288, #312, #318, #321, #334 | U28 |

### 1. Sperrt — heute

| # | Stand am 06.12.2026 | Beleg | Wer |
|---|---|---|---|
| S1 | **offen, unverändert.** Kein Store-Schlüssel, keine Adresse, kein Katalog; ulh trägt einen Platzhalter. | `cdu:assets/scripts/cd-api.sh:116` | Thomas |
| S2 | **teilweise.** Das Beispiel `calculator` ist aus dem Web-Teil. Veröffentlicht ist keine App, weil es keinen Laden gibt. | #266; `calculator` 0 Treffer in `tools/release/entrypoints-web.txt` und `apps/web/public/` | Thomas (über S1) |
| S3 | **offen, unverändert.** Die Skripte tragen den Dateischlüssel. | `cdu:assets/scripts/cd-api.sh:101` | Thomas |
| S4 | **offen, unverändert.** `Sign` unterschreibt die rohe Nachricht. | `shared/sign/sign.go:120` | Thomas (folgt aus S3) |
| S10 | **offen, unverändert.** | TE :384 | Thomas |
| S11 | **teilweise.** Zweiter Web-Knoten im Labor (api-2, gleicher Name, gleiches Zertifikat), die Ausfall-Skripte gehen davon aus; ulh warnt bei einem Zertifikat für einen anderen Namen und nimmt es trotzdem. Ungemessen: was ein Browser mit zwei DNS-Adressen beim Ausfall erlebt. Let's Encrypt mit zwei Knoten ist weder gebaut noch gemessen. | #272, #281; `0d4f5a6` | Messung: Anlage. Let's Encrypt: offen |
| S12 | **zu (#354).** Preise und Terminal-App sind in den Sprachdateien. Die PHP-Fehlerseiten wählen ihre Sprache seit #354 nach `Accept-Language` (de, en, es, fr, it, sonst Englisch), `<html lang>` folgt; der Satz „nicht eingerichtet“ wird gegen `boot.notsetup` der Sprachdateien geprüft. Bekannte Grenze: Der Text einer `ConfigError` nennt ein Feld der Konfiguration und bleibt deutsch. | #266, #296; `apps/web/public/assets/lang/de-store2.json:25,27`; `apps/web/public/index.php:62,97`, `apps/web/classes/Page.php:94`; #276; seit #354 `apps/web/classes/Page.php:116,186` | erledigt (Zug 43) |

### 2. Hält auf — heute

| # | Stand am 06.12.2026 | Beleg | Wer |
|---|---|---|---|
| A4 | **teilweise, unverändert.** Die Balancer-Zeilen stehen in ulh nur auf `cdu`; warum api-2 sechs `500` gab, ist offen. | `5146658`; Buch :6972 | Push, Release, Anlage (Thomas) |
| A18 | **offen, nur an der Anlage.** | `apps/server-db/templates/galera.cnf:71` | Neuaufsetzen (Thomas) |
| A22 | **teilweise; (2), (3) und (4) sind in `main`, offen sind (1) und (5).** Die Kern-App `cd.backup` sichert und spielt zurück, das Fenster „Sicherung" und die Anleitung für NAS oder USB-Platte sind da. Offen: (1) in ulh der nächtliche Timer und `/var/backups/cd`; (2) inaktive Apps wurden nicht gesichert, ihre Daten sind mit fscrypt gesperrt; (3) `Prune` nimmt nur vollständige Läufe weg, ein abgebrochener Lauf ohne Index bleibt liegen; (4) `OpenStore` prüft Besitzer und Modus des Ordners nicht, Schreibrecht für andere wird weder abgelehnt noch gemeldet; (5) Container entstehen nicht aus der Sicherung, nach dem Rückweg eines ganzen Rechners wird jede App neu aktiviert (so angenommen). Entschieden am 07.12. (Protokoll des Entwurfs): (2) inaktive Apps werden mitgesichert, der Controller entsperrt sie dafür, und scheitert das, wird die App übersprungen und die Meldung nennt sie; (3) abgeräumt wird nur ein Ordner ganz ohne Index, der seit 24 h unverändert ist; (4) Schreibrecht für Gruppe oder andere wird gemeldet, nicht abgelehnt. (1) ist im ulh-Zweig gebaut (`a2096a1`), die Prüfung läuft. **(2) ist erledigt (#346, `4a1fdfe4`):** Inaktive Apps werden mitgesichert, der Controller entsperrt ihre Daten vorher; scheitert das, wird die App übersprungen und die Meldung des Laufs nennt sie. `restore-app` einer inaktiven App lehnt er ab („Die App ist deaktiviert. Ihre Daten lassen sich erst zurückholen, wenn sie wieder aktiviert ist.“). **(3) und (4) sind erledigt (#348, Zug 43):** `Prune` räumt einen Ordner ganz ohne Index ab, der seit 24 h unverändert ist; was sich nicht entfernen lässt, zählt die Meldung, und der Lauf bleibt ok. Ist der Ordner für Gruppe oder andere beschreibbar, endet die Meldung mit einer Warnung (`OpenText`). | #290, #292, #322/#329; (1) `docs/sicherungsziel-einhaengen.md:166-167`; (2) #346, `ctl/backup/node.go:54,210-219,428-429`; (3) und (4) seit #348 `shared/backup/store.go:79,348,372,429`, `docs/sicherungsziel-einhaengen.md:90-98`; (5) `:163-164` | (1) ulh-Zweig, Push Thomas. (3) und (4) erledigt (#348) |
| A24 | **teilweise, unverändert.** | `api/controllers/tunnel.go` (PR 224) | Nachmessung: Anlage (Thomas) |
| A31 | **neu, in Arbeit.** Die Attrappe `shell/fake-link.js` geht nicht mehr ins Release; nur der `standIn`-Zweig lädt sie. Die meisten Web-Fälle melden sich aber weiter über sie an (`signIn` mit der Vorgabe `standIn = true`). Auf dem echten Weg laufen bisher die sechs Desktop-Dateien (`desktop`, `-look`, `-windows`, `-keyboard`, `-narrow`, `-icons`), vier davon mit einer Liste `STAND_IN` der Fälle, die noch warten, seit Schritt 5a `appframe` (ein Fall auf `STAND_IN`), `save` und `totp`, dazu einzelne Fälle in `world.spec.js`. Plan in neun Schritten: Schritt 1 entfällt (die Prüfsätze nehmen ein anderes Passwort als die Attrappe), 2a ist #330, 2b ist #360, in `main` seit Zug 45: `desktop-windows`, `-keyboard`, `-narrow` und `-icons` melden sich über den gemeinsamen Einstieg `enterDesktop` an, und der Kopfkommentar `desktop.spec.js:6-11` passt wieder. Schritt 3 ist seit Zug 52 in `main` (#379): Die Anmelde- und Randfälle in `login`, `logout`, `boot`, `busy`, `config`, `krypto-tafel`, `shell-lang` und `users-lang` laufen auf der echten Sitzung. Schritt 4 ist seit Zug 54 in `main` (#390): `totp.spec.js` läuft auf der echten Sitzung, bis auf die zwei hardcore-Fälle, die bis Schritt 5 auf `STAND_IN` blieben. Schritt 5a ist seit Zug 61 in `main` (#403): signierte App-Oberflächen aus dem Mock, `appframe`, `save` und `totp` auf der echten Sitzung. Im Zug 60 (Lauf 48781550549) flatterte unter Firefox `shell/desktop-keyboard.spec.js:53`: Im ersten Versuch öffnete die Leertaste den App-Store nicht (`:58`, 5 s), der zweite Versuch war grün. Kein Hänger wie bei U28, das Log hat keine lange Stille. Gelesen als derselbe Wettlauf mit dem Terminal wie in `shell/desktop-look.spec.js:292` (cd-web-klein: Terminal-Kanal auf dem alten Kopf von #403 um 90 bis 200 ms verzögert, `:53` wurde in Firefox rot); die Pflicht P403-1 verlangte darum eine Wartezeile in `:53`. **P403-1 hatte zwei Ursachen.** Die erste ist behoben (#408, Zug 61): Bekommt das Fenster den Fokus, lädt `load()` die Liste neu (`web/shell/desktop.js:1234`), `renderMenu` baute das offene Menü neu, und die Kachel mit dem Fokus verschwand. #408 behält Fokus und Suche (`web/shell/desktop.js:808`, Fälle `shell/desktop-keyboard.spec.js:100,109`), als eigener PR statt einer Wartezeile in #403 (Protokoll des Entwurfs, 11.12.). Die zweite ist U56, der Wettlauf mit dem Terminal; die erste Lesart war also nicht falsch, nur nicht die einzige. Mit #408 flatterte `:53` am 11.12. noch einmal: Firefox, Lauf 48829173973 von #409, in der Runde mit Leertaste und App-Store bei offenem Terminal (`:54`). Gemessen von cd-u19 an `aaa77f71` in Firefox, je 20 Läufe, die Antwort des Terminals auf `cd.desktop/ui` um 50, 100, 150 und 200 ms verzögert: unverändert 1, 1, 4 und 4 rot, immer an `:58`; mit Warten auf den Cursor des Terminals und ebenso ohne `putCursor` (`apps/web/assets/apps/terminal/app.js:814`) bei allen vier 20 von 20 grün. Die Läufe teilten sich die CPU mit einer anderen Probe; das macht das Fenster größer, ändert aber nicht die Ursache. Bis U56 behoben ist, wartet `:53` seit Zug 62 auf den Cursor des Terminals (#410, `shell/desktop-keyboard.spec.js:67-69`); gemessen an `aaa77f71` mit 50 bis 200 ms Verzögerung: ohne die Zeile 10 von 80 rot, mit ihr 0 von 80. Als Nächstes kommt 5b, mit den Kleinpunkten aus #405 und #408. | #324, #330, #360, #403, #408, #410; `web/shell/main.js:23,388`; `tests/fixtures/page.js:56,80`; `tests/fixtures/logins.js:15`; `tests/shell/totp.spec.js:254`, `world.spec.js:1275,1301` | cd-u19; Schritt 5a ist #403, in `main` seit Zug 61 (Anker, Store und Signatur frei vom Koordinator; Web-FREI von cd-web-klein ohne Pflichtpunkte, mit vier Hinweisen). Hinweis 1 ist ein echter Fehler im Mock: `totp()` prüft die Bestätigung einer Aufgabe, bevor es nachsieht, ob es eine TOTP-Aktion ist; das trifft ab Schritt 7 einen Fall, der Fix wird der erste Commit von 5b, mit einem Mutanten. Für Schritt 9 vorgemerkt: kein Fall misst die Verweigerung einer falschen Bestätigung; `entry=` ist ein Muster, keine feste Liste; das 100-ms-Fenster in `appframe` (`tests/shell/appframe.spec.js:148`) kann nur falsch grün sein. Der Plan für 5b ist frei (Protokoll des Entwurfs, 10.12.), 5b ist in Arbeit · Web-Tests |
| A32 | **erledigt (#340, #314, #350).** Lizenz im Betrieb. Der Controller sieht seit #340 alle 15 Minuten nach, mit derselben Entscheidung wie beim Start: Ist eine Lizenz über die Übergangsfrist hinaus abgelaufen, beendet er die Kanäle der App mit `E_LICENSE` und stoppt sie; eine Verlängerung merkt sie zum Start vor, bis ein Start gelingt; eine Lizenz, die er nicht lesen kann, stoppt nichts. `hello` schickt seit #314 nur die Lizenzen des ankommenden Knotens. Seit #350 geht eine neue Lizenz sofort an den Controller ihrer App: Nach jeder genommenen Lizenz stößt die API für den Knoten der App eine Runde `PushLicenses` an, höchstens eine je Knoten und nie im Aufruf des Verwalters. Scheitert sie, steht es im Log, und die Lizenz kommt mit dem nächsten `hello`. Seit #356 (Zug 46) begrenzt einen Durchgang nicht mehr eine Frist je Lizenz, sondern die Stille eines Aufrufs (P356-1, U36). | #301, #314, #340, #350, #356; `ctl/node/license.go:27`; `api/server/server.go:867`; `api/appstore/license.go:398-400`; `api/coreapp/store.go:171`; `api/server/licencepush.go:93` | erledigt |
| A33 | **erledigt (#339, #338).** Der Lauf 47732072200 auf `01a43354` war mit allen vier Fuzz-Teilen grün, und seit #338 zeigt `ci-fuzz.sh` die Meldung eines roten Ziels und lädt die neue Eingabe als Artefakt hoch (Probe 47728702854). Vorher: Im Job „fuzz (fallback, shard 1/4)" war `FuzzUnpack` zweimal nach höchstens zwei Sekunden rot: im Lauf 47710329221 (`7884cba0`) und im Lauf 47719700785 (`c5b39efb`, der Stand dieser Liste). Der Fall schlägt an, wenn `Unpack` neben den App-Ordner schreibt oder abstürzt. Das Log zeigt je nur `go test -run=FuzzUnpack/9f61345675d49468` und `…/9a8f218791c06f63`, keine Meldung: `ci-fuzz.sh` gibt je Ziel nur die letzten fünf Zeilen aus und sucht die Eingabe unter `testdata/corpus`, Go legt sie aber unter `testdata/fuzz/` ab. Ein Artefakt gibt es nicht, beide Eingaben sind verloren. Dazwischen waren in 47713109842 und 47718202123 alle vier Fuzz-Teile grün, ebenso auf `264c6c20` (47728506509). Die Ursache hat cd-sicherung nachgestellt und auf 2048 Byte USTAR verkleinert; es ist nur das Aufräumen des Falls: Ein Ordner mit Modus `07000` verliert beim Entpacken die Sonderbits und behält `0000`, so gewollt, und `Unpack` setzt die Rechte der Ordner zuletzt. Als Nicht-root kann `t.TempDir` den gefüllten Ordner dann nicht löschen (`openfdat … permission denied`). Kein Ausbruch, keine Panik; als root und unter Windows tritt es nicht auf. | `ctl/backup/archive.go:187-192`; `ctl/backup/archive_test.go:206`; `tools/ci-fuzz.sh:60-63` (vor #338); `gh run view 47710329221 --log`, `gh run view 47719700785 --log-failed` | erledigt: Fall #339, `ci-fuzz.sh` #338 |
| A34 | **neu.** ulh gibt einem Skript alle Antworten als ein Argument und exportiert jede: Datenbankpasswort, `migrate_password`, Kopplungs- und Beitrittscode stehen während des Laufs in `ps` und in der Umgebung jedes Kindes. Auf `cdu` nimmt `571439c` die Geheimnisse aus dem Export der cd-Skripte; das Argument bleibt. Den ulh-Rahmen zu ändern betrifft alle Skripte; entschieden ist „bleibt vorerst". | ulh `0af9c33`: `classes/execute.sh:241,243,371,373`, `classes/bootstrap.sh:29`; `571439c`; Entwurf :1148 | Thomas (Umbau und Push) |
| U37 | **erledigt (#349).** Eine gescheiterte Aktivierung löschte aufgehobene Daten. Nach dem Deinstallieren mit `KeepData` bleiben Benutzer, Datenordner und die Zeile der App, ohne Version. `activate` hielt eine Zeile ohne Version für „nicht installiert“ und merkte darum zum Zurücknehmen auch das Löschen von Benutzer und Daten vor; scheiterte ein späterer Schritt, etwa das Abbild, waren die Daten weg, die der Verwalter behalten wollte. Entschieden am 07.12. (Protokoll des Entwurfs): zurückgenommen wird nur, wenn es vorher gar keine Zeile gab. So baut es #349; `TestActivateTakesEveryStepBackWhenOneFails` hat für jeden der fünf Schritte einen Unterfall „fails over kept data“. **Warum unter 2, obwohl der Name ein U ist:** Ein Fremder sah es, denn er verlor Daten, die nur eine Sicherung zurückbringt; unter 3 steht nur, was er nie sieht. Den Namen U37 hat der Koordinator vergeben, er bleibt. | vor #349 (`3af9db58`): `ctl/install/activate.go:275,397-411,416-419`, `ctl/install/remove.go:79-83`; seit #349: `ctl/install/activate_test.go:779,847` | erledigt |
| U39 | **erledigt (#359).** Die API beantwortete das CLOSE der Shell auf einem weitergereichten Kanal nie. `ForwardRaw` reicht es an den Controller weiter (`openAndPump`, `toController`) und schreibt keines zurück, im Glauben, die Shell brauche keine Antwort; `shared/README.md`, „Öffnen, Schließen, Freigabe“, verlangt sie. Die Shell gibt eine Nummer erst mit dem CLOSE der Gegenseite frei und zählt sie bis dahin gegen ihre Grenze von 64 Kanälen (U27). Daraus folgt, gelesen; gemessen in #359: Jeder weitergereichte Kanal, den die Shell selbst schließt, behält seine Nummer bis zum Ende der Sitzung; nach 64 davon öffnet die Sitzung keinen mehr (`E_LIMIT`), etwa wenn man das Terminal 64-mal öffnet und schließt. Der Fall dazu in #359 dreht 2×64 Runden; auf `main` ist er rot, mit #359 grün (Lauf 47757069013). **Warum unter 2, obwohl der Name ein U ist:** Das sieht jeder Benutzer; den Abschnitt hat der Koordinator am 07.12. bestimmt. Dazu in `closeChannel` die Reihenfolge: erst schreiben, dann `SentClose`; und ein `ErrLimit` auf einem Kanal beendet die ganze Sitzung. Entschieden am 07.12. (Protokoll des Entwurfs): Jedes solche CLOSE bekommt ein CLOSE zurück. So baut es #359. | `api/relay/relay.go:355,413-416,604-611`; `api/browser/browser.go:216-218,231-232,449-456`; `web/net/link.js:306-318`, `web/net/channel.js:329-332,534`; #359 | erledigt (Zug 44) |
| U56 | **neu, in Arbeit.** Das Terminal nimmt Menüs der Shell die Tastatur: `putCursor` sieht nur das `activeElement` im eigenen Rahmen und fragt so lange nach, bis sein Eingabefeld es ist. Es trifft `shell/desktop-keyboard.spec.js:53` (die zweite Ursache von P403-1, gemessen von cd-u19, siehe A31) und `shell/desktop-look.spec.js:292` (cd-u19, verzögerte Antwort auf `cd.desktop/ui`: ohne `putCursor` grün, ohne `frame.focus` weiter rot). Notbehelf ist eine Wartezeile auf den Cursor des Terminals: für `:292` seit #403 (`shell/desktop-look.spec.js:299`), für `:53` seit Zug 62 (#410, `shell/desktop-keyboard.spec.js:67-69`). Der Fix von U56 nimmt beide Wartezeilen wieder heraus. | `apps/web/assets/apps/terminal/app.js:200,211,814` | cd-web-klein; die Karte cd-terminal-fokus ist zurückgezogen (Protokoll des Entwurfs, 11.12.) |
| U57 | **erledigt (#411, Zug 62).** Die Shell baute bei jedem `load()` Dock, Leerzustand und Startmenü neu, auch wenn die Liste gleich blieb. Ein Klick, dessen Drücken das Neuladen auslöst (das Fenster bekommt den Fokus), kann dabei verloren gehen. Gemessen am Taskleisten-Fall `shell/desktop-keyboard.spec.js:289`: 1 bis 2 von 25 rot bei 180 bis 240 ms Verzögerung. **Bestätigt** von cd-web-klein in chromium, ohne jede künstliche Verzögerung: Ein Klick ins Dock und einer auf eine Kachel im Startmenü gehen verloren, wenn die Liste zwischen Drücken und Loslassen neu kommt. Nicht betroffen sind die Taskleiste (`markBar` baut sie aus den Fenstern, `web/shell/desktop.js:840`) und die Desktop-Symbole (keine eigenen Knoten). Seit #411 baut die Shell Dock, Leerzustand und Startmenü nur neu, wenn sich die Liste geändert hat (`web/shell/desktop.js:804`); vier Fälle in `shell/desktop-reload.spec.js:37,45,54,64`. | bis #411 (`fba3c12e`): `web/shell/desktop.js:772,796-799,1225`; #411 | erledigt (Zug 62) |
| U58 | **neu.** Der Desktop merkt das Ende seiner Verbindung nicht. `fail()` beendet Kanäle und Socket, sagt aber niemandem außerhalb Bescheid. Das betrifft `E_PROTOCOL` (etwa eine `notify`, die `core.parseNotice` ablehnt), `E_UNREACHABLE` (Netz weg, API neu gestartet, Update) und das Ende nach `bye`. Das `bye` der API (Sitzung beendet, `shared/README.md:437`) ruft `handlers.bye()`, aber in der Shell meldet niemand `onBye` an. Gemessen von cd-u19 (chromium, Mock `notice=raw`): Nach einer Meldung, die den Vertrag bricht, endet die Verbindung; 1,5 s später gibt es keinen Hinweis, und der Desktop wirkt lebendig. Die zweite Prüfung in `Desktop.noticeBytes` ist auf dem echten Weg nicht erreichbar, weil `link.js` vorher ablehnt; sie bleibt als Verteidigung in der Tiefe. | `web/net/link.js:66,216,231,342`; `web/shell/desktop.js:1140` | eigene Aufgabe (Karte cd-verbindung), wartet auf Thomas |

### 3. Stört uns — heute

| # | Stand am 06.12.2026 | Beleg | Wer |
|---|---|---|---|
| U3 | **teilweise.** `release-gate.sh` mit den Schritten 0, 3, 4, 5 und 6, `govulncheck` und shellcheck laufen in der Linux-Prüfung; Schritt 4 (shellcheck auf jeder Stufe) bringt #353 in den Job, die Skripte sind seit #347 sauber (0 Befunde mit shellcheck 0.9.0, der Fassung der CI, Probe 47740686244). Offen: die Schritte 5–6 gegen ein echtes Release. | #271, #278, #347, #353 | Echtes Release: Thomas |
| U7 | **erledigt (Zug 55).** P9 (`E_BUSY`) ist seit #337 in `main`: Eine gehaltene Sperre bekommt `E_BUSY`, vor dem WebSocket 503 mit `Retry-After`; ein `E_UNREACHABLE` trägt kein `Retry-After` mehr. Seit #385 (Zug 53) schließen auch die Kanäle der Kern-Apps bei belegter Datenbank mit `E_BUSY`, ebenso `rights.Check` mit `reason.DB` (`api/rights/check.go:91`). Und gewollt: Kann die Anmeldung ihre Nonce nicht speichern, wird nur „belegt" (`dbwait.Busy`) zur Antwort `E_BUSY`; jeder andere Fehler bleibt verschluckt, weil er vom geschriebenen Wert abhängen und so verraten könnte, ob es den Namen gibt. Dass „belegt" nichts verrät, ist begründet, nicht gemessen. „Belegt" ist alles, was `Retry` wiederholt, auch 1047 (ein Galera-Knoten, der noch nicht bereit ist; Protokoll des Entwurfs, 07.12.). Gemessen war es lange nur mit einem nachgebauten Treiber. Seit #384 (Zug 55) misst der MariaDB-Job einen echten 1205: Eine zweite Verbindung hält eine Zeile mit `SELECT … FOR UPDATE`, und `BlobPut` liefert nach allen Versuchen `dbapi.ErrBusy` mit 1205 in der Kette; nach dem Rollback der Sperre gelingt derselbe Schritt (`TestALockHeldPastTheTriesIsBusy`). Die Mindestzahl des Jobs ist darum 22. | #337; `shared/wire/wire.go:503`; `api/httpapi/busy.go:45`; `api/login/start.go`; `apps/server-db/classes/mariadb/busy_test.go:80`; `.github/workflows/linux.yml:632` | ein echter 1205: erledigt (Zug 55), #384 (cd-db; die Zeilen im Job prüfte cd-tools), Folgeauftrag K384-1, ist #401 (cd-db, Prüfer cd-dbknoten): Der Fall prüft eine feste Mindestdauer, damit ein Store mit zu wenigen Versuchen rot wird (Mutant M5, `maxTries=1`, blieb grün). K401-1 hebt sie von 4 s auf 6 s: Gemessen gaben vier und fünf Versuche nach 4,1 und 5,1 s auf, acht brauchten 8,5 bis 10,2 s (MariaDB 11.8 in WSL, cd-db und cd-dbknoten); 6 s fängt einen bis fünf Versuche und bleibt 2 s unter dem, was acht mindestens brauchen. Erledigt (Zug 59, #401); ein eigenes FREI von cd-dbknoten für den Schritt von 4 s auf 6 s entfiel, weil er dessen eigenen Kleinpunkt mit dessen eigener Messung umsetzt, nur einen Testwert ändert und der Lauf ganz grün war · DB; `E_BUSY` an den Kanälen der Kern-Apps und in `rights.Check`: erledigt (#385, cd-migrate, Prüfer cd-db, Zug 53), ohne Weiche nach P8 und ohne neuen Satz; `reason.DB` bleibt, weil die Spalte Ergebnis den Code zeigt (Protokoll des Entwurfs, 10.12.) · API |
| U9 | **teilweise.** P11, P12, P14 stehen als Sätze im Vertrag; P5 ist gebaut (`dbapi.App.Image`, Migration 0002; Deinstallieren nimmt das Abbild weg). P15 kommt nach dem Schnitt. | #267, #299, #326 | P15: Welle 2 |
| U10 | **teilweise.** Stufe 1 gebaut: das Pflichtfeld `programs` mit fünf Nummern. Stufe 2, unveränderte Teile überspringen (Frage 31 c), ist zurückgestellt (Protokoll des Entwurfs, 07.12.): Jedes Update installiert weiter alle Teile, bis eine Prüfung im Bau sicherstellt, dass jede Änderung die `VERSION` ihres Teils erhöht. | #287; `docs/release-weg.md:391` | zurückgestellt · tools, Controller |
| U14 | **geschlossen, ohne Code (entschieden am 10.12.).** Gestückelt werden die Lesegrenzen des Pseudoterminals in `pumpOut` (`ctl/terminal/terminal.go:350`). Der Prüffall `TestAFaultEndsTheTerminalAtOnce` (`ctl/terminal/terminal_test.go:722`) hängt seit `7a946603` nicht mehr daran: `brokenChannel` (`:751`) lässt jeden Schreibvorgang scheitern, schon den ersten. Seit dem 06.12. geht kein roter Lauf auf ihn zurück. Ein Benutzer merkt das Stückeln nicht, denn der Browser dekodiert mit einem `TextDecoder` und `{ stream: true }` (`apps/web/assets/apps/terminal/app.js:783`). Warum der Runner häufiger stückelt, bleibt ungemessen; eine Messung wäre nur Neugier, und dafür wird nichts gebaut (Protokoll des Entwurfs, 10.12.). Gelesen von cd-tools. | #269; `7a946603` | erledigt · Controller |
| U18 | **offen, gewollt** (20.11.), nichts zu bauen. | `api/login/trust.go:33` | — |
| U19 | **teilweise, abgefedert.** Jede Sitzung kann weiter die Prüfwerte aller Passwortkonten lesen und offline raten. Das Webinterface verlangt beim Setzen eines Passworts 12 Zeichen; Entwurf und Anleitung empfehlen Verwaltern einen Passkey. | #282, #335; Entwurf :438-447; `docs/installation-kleines-system.md:426-431`; `docs/superpowers/specs/2026-12-06-u19-pruefwerte.md` | Folgen: Welle 2 |
| U20 | **erledigt (#352).** TOTP in der Oberfläche, Reste. Verliert `totp-confirm` den Wettlauf gegen ein Einschalten anderswo, fragt das Fenster noch einmal `me` und sagt dann, dass der Faktor inzwischen anderswo eingeschaltet wurde; ist `me` nicht lesbar, bleibt es bei „falscher Code“. `E_LIMIT` bei `totp-begin` hat einen eigenen Satz. Beim Kopieren der `otpauth://`-Adresse sagt ein Hinweis, dass sie den Schlüssel enthält; überschrieben wird die Zwischenablage nicht (Variante (c)). Ein QR-Code kommt nicht in v1 (entschieden 06.12.). | #295, #352; `tests/shell/totp.spec.js:114,129,141-144,264`; `api/coreapp/desktop.go:368,381` | erledigt |
| U21 | **neu.** TOTP-Härtung, Reste. Ein Zeitschritt zählt je Benutzer, nicht je Schlüssel: Wer TOTP aus- und im selben 30-Sekunden-Schritt wieder einschaltet, scheitert, und der neue Schlüssel ist verbraucht (gelesen, kein Fall). Wer sich direkt nach dem Einschalten mit demselben Code anmeldet, wird abgewiesen, und es zählt als Fehlversuch; so gewollt, und die Anleitung sagt es (`docs/installation-kleines-system.md:431-434`). Die Klausel `AND totp = ?` entscheidet heute nichts, kein Fall sieht sie. `userIDOfLocked` hat seit #342 einen Fall im Vertrag (`dbtest`, Gruppe „concurrent user“), gegen MariaDB 11.8 gefahren: Ohne `FOR UPDATE` wird er rot (Error 1020). Würde die Zeile zwischen Lesen und Schreiben gelöscht, käme `ErrUsed` statt `ErrNotFound`; kein Fall erreicht das. | `api/login/totp.go:56-66`; `api/coreapp/desktop.go:344-347`; `db/sqlstore/user.go:22-25,37-38,304`; #342; `shared/dbapi/dbtest/dbtest.go:39` | Galera: Anlage |
| U22 | **neu.** TOTP schützt nicht gegen eine übernommene API, die ein Verwalter-Passwort rät, denn die Controller sehen TOTP nie. Entschieden ist Weg (a): Entwurf berichtigt, Passkey für Verwalter empfohlen. Der nächste Schritt wäre eine Passkey-Pflicht für Root-Aufgaben am Controller; das ist eine Vertragsänderung und sperrte Verwalter mit Passwort aus. | Entwurf :448-455, :1151; #335 | Thomas |
| U23 | **erledigt (#372, #375).** Aufgehobene Daten hatten keine Größe: Der Controller maß beim Deinstallieren mit `KeepData` nur `data/`, nicht das podman-Lager daneben, und seine Antwort trug keine Zahl; die API behielt ihren alten Wert, und die Oberfläche zeigte nie eine Größe. Seit #372 misst `runtime.KeptSize` den ganzen Datenordner der App, die Antwort von `cd.store/controller/uninstall` trägt die Zahl (`core.UninstallResult`), und die API schreibt sie in ihre Zeile; ein Messfehler lässt das Deinstallieren nicht scheitern, 0 heißt „nicht gemessen“ (Protokoll des Entwurfs, 07.12.). Die Kommentare im Web zieht #375 nach. | `ctl/runtime/data.go:350`; `ctl/install/remove.go:150-167,174-176`; `shared/core/results.go:277`; `api/appstore/uninstall.go:109-127`; `web/apps/store.js:128-132`; #372, #375 | erledigt (Zug 48) |
| U24 | **erledigt (#354).** Scheiterte `migrate` beim Klick-Update von cd-api, zeigt die Oberfläche nur den allgemeinen Satz `store.node.refused`; einen eigenen hatte nur `E_FORBIDDEN`. Seit #354 steht ein eigener Satz da (`store.upd.migratefailed`). | #306; `web/apps/store.js:876`, `:1052-1111`; seit #354 `web/apps/store.js:880` | erledigt (Zug 43) |
| U25 | **erledigt (#354).** Fenster „Sicherung": Zwei gleichzeitige `refresh` für denselben Rechner setzen je einen Timer, dann laufen zwei Abfrage-Ketten. Der wartende Timer wird vor dem `await` gelöscht, der neue danach gesetzt, ohne nach einem inzwischen gesetzten zu sehen. Seit #354 nimmt das Scharfstellen zuerst den Timer des Rechners zurück (`disarm`). | #329; `web/apps/backup.js:122,126-129,142-148`; seit #354 `web/apps/backup.js:126,144,155` | erledigt (Zug 43) |
| U26 | **erledigt (#363).** Das Audit nimmt als Ergebnis nur `ok` und 16 bekannte Codes; ein unbekannter Code eines neueren Controllers würde `-` statt „unbekannt". Entschieden ist „als unbekannt protokolliert" (P10). Heute erreicht kein Code eines Controllers das Audit. Seit #363 behält das Audit einen Code, den es nicht kennt, so wie er kam. | #275; `api/audit/audit.go:61,102-114,176`; #363 | erledigt (Zug 44) |
| U27 | **neu.** Die Kanalgrenze der Shell zählt Kanäle mit, deren CLOSE noch unbeantwortet ist. Eine App genau an der Grenze kann kurz nach „geschlossen" noch `E_LIMIT` bekommen; die Leitung bleibt. Gelesen, nicht gemessen. | `web/net/link.js:38,52-56,275-276` | ein Dauerfall zur Kanalgrenze ist in `main` (#355, Zug 42, `77fccb31`) · Web |
| U28 | **neu.** Flatterfälle. `save.spec.js:26` (WebKit, einmal in Lauf 47700200556): Die Antwort auf das erste `page.goto` ging zwischen `php -S` und Browser verloren; ein Mechanismus ist nicht belegt, #334 behebt zwei dabei gefundene Fehler im Mock-Proxy, nicht diesen. `channels.spec.js:132` (Firefox) und `attacks.spec.js:339` (WebKit) sind seit #312 grün, brauchen unter Last aber 20 bis 27 s ihrer 30 s. Ein zweites Mal unter WebKit, diesmal schon in der Vorrichtung: Auf `main` `71a09f13` (Lauf 47751708358) lief `contracts/task.spec.js:341` in die Zeitgrenze „while setting up "shell"“, also im `page.goto` der Vorrichtung `shell`. Der Mechanismus ist weiter nicht belegt. Gelesen in den Spuren (cd-web-terminal, ohne Playwright): WebKit bekam im zweiten Fall kein Byte des Kopfs (Status −1, alle Zeiten −1); PHP nahm die Verbindung 2,5 ms nach dem `goto` an und schloss sie 1 ms später, danach war das Log 30,8 s still. Der erste Fall (`save.spec.js:26`) zeigt dasselbe Muster. Die Antwort geht also zwischen dem Schließen durch PHP und dem ersten Byte in WebKit verloren, an einer von drei Stellen: (a) der Mock bekam den Kopf von PHP nie, (b) er hatte ihn, aber die Bytes verließen `res` nicht, (c) sie gingen hinaus, und WebKit verarbeitete sie nicht. Aus diesem Material lässt es sich nicht sicher nachstellen; eine Diagnosezeile in `proxy()` ist freigegeben (cd-web-terminal), damit der nächste Fall (a), (b) und (c) trennt. Ein drittes Mal unter WebKit, im PR-Lauf von #358 (47756613216, Job 146421430592): `shell/busy.spec.js:258`, gehangen gegen 05:33 UTC, wieder im `page.goto` der Vorrichtung, im zweiten Versuch grün und damit „1 flatternd“, also rot. Die Spur (cd-web-terminal) zeigt dasselbe Muster: PHP nimmt an und schließt nach 0,2 ms, danach 30,6 s Stille. Damit liegt die Stelle dreimal zwischen dem Schließen durch PHP und dem ersten Byte in WebKit. Ein viertes Mal unter WebKit im Lauf 47765167693 von #366, Versuch 1: `contracts/proof.spec.js:455` hing im Aufbau (`fixtures/page.js:29`), im zweiten Versuch grün; ohne Spur, weil #365 damals noch nicht in `main` war. | #334, #312; `tests/fixtures/page.js:29`; Entwurf :1162; `gh run view 47751708358` | beobachten; ohne belegten Mechanismus kein Auftrag; die Diagnosezeile in `proxy()` ist seit Zug 46 in `main` (#365, cd-web-terminal); einen Fall für ihren engen Filter brachte #376 (K365-2, Zug 50), und #395 (K376-1, Zug 56) prüft ihn an einem dynamisch geladenen Modul, der Ladesorte der Hänger. Gelesen am 10.12. (cd-tools). Das Muster steht in sechs WebKit-Jobs vom 07. bis 11.12.: 146405811992 (`contracts/task.spec.js:341`), 146421430592 (`shell/busy.spec.js:258`), 146448657436 (`contracts/proof.spec.js:455`), 146513877731 (`shell/store.spec.js:1272`, im Lauf von #380) und 149451017086 (`shell/desktop-keyboard.spec.js:289`, im Lauf von #388, hängend im `beforeEach` in Zeile 21) und 149940446060 (`shell/world.spec.js:1253`, im Lauf 48772645367 auf `main` `fa823d7f` am 11.12., nach #404; der Lauf auf `main` war darum rot). Jedes Mal hängt das erste `page.goto` eines Falls, fünfmal in der Vorrichtung (`fixtures/page.js:29`), bei `store.spec.js` in dessen eigener Hilfe (`store.spec.js:36`). `php -S` meldet für eine Verbindung nur „Accepted“ und „Closing“, danach ist sein Log 30,5 bis 30,8 s still (am 11.12. 30,7 s), bis die Zeitgrenze von 30 s abläuft. Im zweiten Versuch ist der Fall grün und wird darum rot gezählt; Chromium und Firefox waren in denselben Läufen grün. Berichtigt: Die „leere Sprachdatei“ in #380 war keine leere Datei, sondern zwei Anfragen, die der Browser abbrach (09:03:19 und 09:12:23 UTC, nicht zur Zeit des Hängers um 09:09:49). `bytesWritten 0` zählt die ganze Verbindung, und PHP lieferte dieselbe Datei in derselben Millisekunde mit 200. Offen ist, ob (c) die Antwort hinausging und WebKit sie nicht verarbeitete oder (d) die Anfrage nie beim Mock ankam. Statt der Spur eines CI-Jobs sind seit Zug 60b zwei Diagnosezeilen im Mock in `main` (#405, cd-web-terminal, `4d645708`): `mock: quiet` (`tests/mock/api.js:313`) und `connection without request` (`:333`). Bisher kamen sie in keinem Lauf vor: im PR-Lauf von #405 (48776852108), in Zug 60 (48781550549), Zug 60b (48784631977), auf `main` `4d645708` (48787509347), in Zug 61 (48806249368), auf `main` `aaa77f71` (48824070562), im Lauf von #409 (48829173973) und in Zug 62 (48851774754). Offene Kleinpunkte: Kein Fall verbietet eine `quiet`-Zeile vor der ersten Anfrage (der Mutant „`last !== null` gestrichen“ lebt, KLEIN von cd-tools; die Zusicherung kommt in A31 Schritt 5b), und `bytesWritten` zählt je Verbindung, nicht je Antwort. cd-u19 hatte lokal unter Last zwei rote WebKit-Fälle (`setup:247`, `shell-lang` de-DE), in Ruhe 70 von 70 grün. Beim Nachlesen: Hat ein Lauf einen zweiten Versuch, liefert `gh run view --job <id> --log` das Log des letzten Versuchs, auch für die Nummer eines Jobs aus dem ersten; dessen Log gibt `gh api --allow-escape-sequences repos/sorglos-it/cirrodesk/actions/jobs/<id>/logs`. Zwei Hinweise vom 10.12., die nicht zu U28 gehören: `shell/terminal.spec.js:376` ist lokal unter Windows-WebKit dreimal von drei rot (Frist 5 s) und in der CI grün; Windows ist kein Ziel. Ein lokaler „Hänger“ von 5 min ist als nicht belegt geschlossen: Die Ausgabe stand gepuffert hinter `grep` und `head`. Die Web-Jobs enden ohnehin nach höchstens 30 min (`.github/workflows/linux.yml:359`) · Web-Tests |
| U29 | **erledigt (#377).** Die Test-API zerstörte bei einer zu großen Anfrage den Socket; die Antwort `E_TOOLARGE`, die die Testtür danach schickt, kam nie an. Seit #377 liest `readBody` den Rest und verwirft ihn, statt den Socket abzureißen; ein Fall in `desktop.spec.js` hält es in allen drei Browsern. | vor #377 (`aac0e52a`): `tests/mock/api.js:366,1370`; #377 | erledigt (Zug 50) |
| U30 | **neu.** In allen fünf Sprachen stehen `*-users.json`, `*-users2.json` und `*-users3.json` mit je 64 Schlüsseln genau auf der Grenze des Laders, `*-store2.json` hat 63. Ein neuer Schlüssel dort braucht eine neue Datei; ein Fall hält die Grenze seit #306. | `web/contracts/json.js:18` (`MAX_MEMBERS = 64`); `tests/shell/lang-limits.spec.js:17` | Hinweis an jeden Web-PR |
| U31 | **erledigt (#344, #308, #342, #348).** Veraltete Stellen, alle berichtigt: (1), (3), (4), (5) und (6) mit #344, #308 und #342, (2) mit #348, der den Fall als fünfte Zeile auf `tools/ci-must-run-root.txt` setzt: (1) `docs/sicherungsziel-einhaengen.md:157-158` nannte `api.db-wal` und `api.db-shm`, der Name kommt aber aus `API.DB.Path`, `api.db` ist ein Beispiel. (2) `TestUnpackOwnsWithOtherNumbers` überspringt sich ohne root mit Verweis auf CLAUDE.md, Abschnitt Tests; dort steht er nicht, auf `tools/ci-must-run-root.txt` auch nicht. Im Root-Job läuft er (Lauf 47713109842). (3) `tools/sicherung.sh:14-20` sagte, `cd-db` sei in keinem Release; seit #273 fährt es im cd-api-Archiv mit. (4) `tools/release/webfile.go:22-25` sagte, `installPart` packe nichts aus; seit #283 tut es das. (5) `docs/release-weg.md:313-314` kündigte die Umstellung von `update/migrate.go` an; sie kam mit #280. (6) `db/sqlstore/once.go:259-260` und `store.go:263-266` sagten, im Repo öffne niemand eine MariaDB-Verbindung und niemand setze `ClientFoundRows`; `nodeConfig` setzt es. #308 berichtigte beide Stellen, #342 denselben Satz in `once_test.go:20-22` und `user_test.go:143-144`. | (1) `shared/config/config.go:231`; (2) `ctl/backup/archive_test.go:234-235`; (5) `ctl/update/migrate.go:119`; (6) `db/mariadb/mariadb.go:204`, `gh pr diff 308`, #342 | erledigt (Zug 43) |
| U32 | **erledigt (#371).** Schloss der Controller einen weitergereichten App-Kanal mit einem Fehler, stand im Audit neben der Zeile des Relays trotzdem eine Zeile „ok“. Seit #371 schreibt `Forward` die eine Zeile des Kanals, wenn er endet, mit dem ersten Code des Controllers oder der API, nie einem der Shell. | vor #371 (`aac0e52a`): `api/relay/relay.go:197,205-206`; #371 | erledigt (Zug 50) |
| U33 | **erledigt (#343).** Die Seite „Protokoll“ (`cd.users/log`) nimmt den Benutzer `system`, den Platzhalter `-` in allen fünf Feldern, die `audit` damit füllt, und unbekannte Codes in Codeform; die Maschine steht als „System (automatisch)“ da. `kind` bleibt eine geschlossene Liste, so gewollt; eine Zeile außerhalb der Grammatik verwirft weiter die ganze Seite. | #343; `web/contracts/core.js:513,947`; `shared/core/results.go:186,191` | erledigt |
| U34 | **erledigt (#386).** Auf das OPEN eines weitergereichten Kanals wartete das Relay ohne eigene Frist auf die erste GRANT des Controllers (`hop.Next` mit dem Kontext von Sitzung und Tunnel); die CLOSE der Shell liest es erst danach. Schweigt der Controller, bleiben Kanal und Nummer belegt, bis Tunnel oder Sitzung enden. Nach einer Sekunde lief `ForwardRaw` noch (Probe von cd-zaehler auf `01a43354`, länger nicht gemessen). Seit #386 muss die erste GRANT binnen 15 s nach dem OPEN kommen (`relay.FirstGrantWait`), sonst endet der Kanal mit `E_TIMEOUT`; der Vertrag nennt diesen dritten Ausgang ohne Zahl (P386-1). | vor #386 (`5072cbdb`): `api/relay/relay.go:448-450,487`; seit #386: `api/relay/relay.go:106` | erledigt (Zug 54), #386 (cd-zaehler) mit P386-1 (Protokoll des Entwurfs, 10.12.) · API |
| U35 | **neu.** `cd-api` läuft als root: `cd-api.service` hat in `cd-all.sh` und `cd-api.sh` von ulh keine Zeile `User=` (cd-ulh, 07.12.). Die Pläne nennen nur den Controller als Dienst, der als root läuft. Was ein eigener Dienstbenutzer bräuchte, hat cd-ulh geplant (nicht gebaut). In CirroDesk setzt er drei Dinge voraus: (1) Der Dienst legt `setup-code` direkt in `/var/lib/cd` an (root, 0711), wo ein anderer Benutzer keine Datei anlegen kann. (2) Beide Units nennen `RuntimeDirectory=cd`, systemd gäbe `/run/cd` beim Start der API also dem Benutzer der API, auch den Ordner des Controllers; ein eigener Ordner für die API geht nicht, weil `join.SecretFile` fest auf `/run/cd/join-secret` steht. (3) Der Dienst schreibt `trust-anchor.json` selbst (Schritte B und D), über eine temporäre Datei im Ordner `/etc/cd`, in dem auch `api.json` und die Dateien des Controllers liegen. Für bestehende Anlagen bräuchte der Wechsel eine Ausnahme von der Regel aus A22 (1), dass `configure` und Updates keinen Besitz ändern (im Plan „P3“); das entscheidet Thomas. | ulh-Zweig `cd-umbenennung`; `docs/superpowers/plans/2026-09-19-ngc-plan-0-vertraege-grundgeruest.md:9141`, `docs/superpowers/plans/2026-09-23-ngc-plan-3-controller.md:17`; (1) `api/server/server.go:55`, `shared/config/config.go:37`; (2) `api/join/run.go:38`; (3) `shared/config/config.go:32,519-521`, `api/state/trust.go:276,337,376` | Entscheidung Thomas · ulh-Zweig, API |
| U36 | **erledigt (#356).** `hello` schickte die Lizenzen nacheinander im selben Aufruf und wartete bei N Lizenzen bis zu N Aufruffristen; beides war älter als die Naht aus #314 (cd-web-teilfehlt). Seit #356 hat kein Durchgang eine Gesamtfrist: `appstore.PushLicenses` hört bei Stille eines Aufrufs, bei einem Knoten, der weg ist, oder am Ende des ctx auf und zählt den Rest in einen Fehler (P356-1). | `api/server/server.go:867`; `api/appstore/license.go:398-400`; #356 | erledigt (Zug 46) |
| U38 | **erledigt (#357).** Nach einem Absturz in `restore-app` kann ein halber Tausch liegen bleiben. Stürzt der Controller mitten in `restore-app` einer **aktiven** App ab, räumt beim nächsten Start `Restore` auf, noch vor den Tunneln: `one` ruft `Recover`. Davor gibt `one` aber `false` zurück, wenn die Lizenz abgelaufen oder nicht lesbar ist oder die Daten gesperrt bleiben. Deaktiviert der Verwalter die App dann und aktiviert sie wieder, bleibt der halbe Tausch, denn `activate` ruft kein `Recover`. Solange die Zeile aktiv bleibt, holt es der nächste Start oder eine Verlängerung nach (`Licenses.Start` ruft `one`). Gelesen von cd-ctl bei der Prüfung von #346, nicht gefahren. **Warum unter 3:** Es braucht drei seltene Dinge zugleich: den Absturz mitten im Tausch, eine Lizenz oder Sperre, die den Start danach verhindert, und gerade dann ein Deaktivieren und Wiederaktivieren. Schließen soll es `install.Deps.Recover` nach `EnsureData` und vor `Create`, nach U37, weil beide `activate.go` ändern. So baut es #357. | `ctl/node/run.go:324-328`; `ctl/node/restore.go:172-192`; `ctl/node/run.go:716`; `ctl/install/activate.go:432,538`; seit #357 `ctl/install/activate.go:198,463` | erledigt (Zug 43) |
| U40 | **erledigt (#369).** Scheiterte in `activate` ein Schritt nach `putRow` (die Lizenz behalten oder die Folgenummer schreiben), nahmen die Rücknahmen den Container zurück; die eben geschriebene Zeile blieb. Seit #369 nimmt `rowUndo` die Zeile zurück, und die Rücknahmen laufen über das Ende des Kanals hinaus. | `ctl/install/activate.go:517-520,616-619,677`; #369 | erledigt (Zug 47) |
| U41 | **erledigt (#361).** Der Selbsttest `tools/ci-count-test.sh` flattert: Im Lauf 47749855320 (Job 146400044376) meldete er „output-by-name SURVIVED claim_dup_output“. Die Vorrichtung `dup` hängt an der Reihenfolge, in der `go test -json` die Pakete ausgibt (gelesen am Log, nicht nachgestellt). Seit #361 hängt `claim_dup_output` nicht mehr an der Paketreihenfolge; im Lauf 47760815350 meldet der Selbsttest „mutant output-by-name died on claim_dup_output“. | `tools/ci-count-test.sh:165-198,339,467`; #361 | erledigt (Zug 43) |
| U42 | **erledigt (#358).** `link.Write` versiegelte den Rahmen vor `conn.Write`. Brach der ctx des Aufrufers das Schreiben ab, war die Nonce verbraucht und der Rahmen nicht angekommen; der Browser konnte den nächsten nicht mehr öffnen und beendete die ganze Sitzung. Eigene ctx mit Abbruch haben `pump` (`pctx`), `transfer.go` (`cctx`) und das Lesen des Tunnels (`rctx`). Entschieden am 07.12. (Protokoll des Entwurfs): Ein Fehler von `link.Write` heißt immer, dass die Leitung zu ist; ein abgebrochener ctx verzögert das Schreiben höchstens um `WriteWait`, und `WriteWait` ist nie kürzer als die Lebendprüfung der Leitung. Seit #358 schreibt `Write` mit eigener Frist (`WriteWait` 120 s), und ein Fehler beendet die Leitung. | vor #358 (`15d4a9b3`): `api/link/link.go:306-318`; `api/relay/relay.go:374-377`; `api/relay/transfer.go:117`; `api/controllers/tunnel.go:187`; #358 | erledigt (Zug 46) |
| U43 | **erledigt (#373).** Der normale Linux-Job (Zählung auf `fbbb6280`: 35 übersprungen) hatte keine Liste der Fälle, die laufen müssen, wie sie der Root-Job mit `tools/ci-must-run-root.txt` hat. Fälle, die sich als root selbst überspringen, hätten dort still wegfallen können. Seit #373 hält `tools/ci-must-run-user.txt` sieben solche Fälle, und der Job zählt sie („must run: 7 listed, 0 did not pass“ in Zug 49); `ci-count-test.sh` prüft, dass jeder Name beider Listen als Fall in seinem Paket steht. Die Dateirechte-Prüfung in `shared/config` überspringt sich als root nicht und steht darum nicht auf der Liste. | `tools/ci-must-run-user.txt`; `.github/workflows/linux.yml:154,166,226`; `tools/ci-count.sh:30,46`; #373 | erledigt (Zug 49) |
| U44 | **erledigt (#368).** Lief im Tunnel des Controllers `WriteTimeout` ab, während die Bibliothek ihr Rahmenschloss für einen eigenen Ping hielt, kehrte `write` mit `ErrAPI` zurück, ohne die Leitung zu beenden. Die Nonce war verbraucht, und die API beendete den Tunnel erst beim nächsten Rahmen; das traf nur nach mindestens 30 s Stillstand. Seit #368 schließt ein Fehler oder eine Panik in `t.c.Write` die Leitung selbst (`t.c.CloseNow()` in einem `defer`), dieselbe Regel wie bei U42. Gefunden von cd-wire beim Lesen für U42. | vor #368 (`15d4a9b3`): `ctl/link/link.go:610-637`; #368 | erledigt (Zug 46) |
| U45 | **erledigt (#356).** `TestServeRunsThePushesAndWaitsForThem` war im Lauf 47759736989 (#358, `9b90fb84`) rot: „a licence taken while serve runs started no push“. Der Fall öffnete den Listener selbst, und `waitUntilServing` wählte nur per TCP an. Das gelang schon vor `s.push.start(ctx)`, und `kick` verwarf ohne `p.ctx`. Im Betrieb konnte es nicht passieren, weil nur der Dispatcher `LicenseTaken` ruft, hinter `Serve`; es war eine Lücke des Falls, und #356 schließt sie. | vor #356 (`15d4a9b3`): `api/server/licencepush_test.go:359`; `api/server/server_test.go:260`; `api/server/server.go:487`; `api/server/licencepush.go:54`; #356 | erledigt (Zug 46) |
| U46 | **erledigt (#388).** Die Schritte des Entfernens hatten keine eigene Grenze: `halt` (`podman ps`, dann `podman stop --time 10`, dessen Prozess selbst unbegrenzt läuft, dann `kill`), `Engine.Remove` (`podman rm`), `RemoveImage` (`podman rmi`) und `DropRun` (ohne ctx). Der ctx der Aktion ist nur ein `WithCancel` des Kanals; begrenzt ist alles erst durch dessen Ende, praktisch durch `relay.CallTimeout` der API, 50 s. Gefunden von cd-sicherung in #372 (Abschnitt „Frist“). Seit #388 läuft ein Entfernen nach `take` auf `context.WithoutCancel` zu Ende, jeder Schritt mit eigener Frist (`stepWait`, 2 min, nicht gemessen), alles zusammen höchstens `core.RemoveWait` (20 min). Wird es erst nach dem Ende seines Kanals fertig oder bleibt es dann stehen, geht eine Notiz an die Verwalter; dieselbe Aktion noch einmal auszulösen setzt fort (Vertrag: `shared/README.md`, „Entfernen läuft zu Ende“). | vor #388 (`5ed71e1c`): `ctl/install/remove.go:114,121,123,189,330-342`; seit #388: `ctl/install/remove.go:366-393,397,408,449`, `ctl/install/activate.go:420,424`, `shared/core/core.go:96`, `shared/README.md:585`; `ctl/runtime/podman.go:593,605-639`; `ctl/runtime/run.go:107`; `ctl/serve/serve.go:430`; `api/relay/relay.go:84` | erledigt (Zug 53): #388 (cd-ctl) mit U53, P382-2 (eine Warnung, wenn der Stop scheiterte), `core.RemoveWait` und der Notiz aus U49 (Protokoll des Entwurfs, 10.12.); geprüft von cd-sicherung (zehn Mutanten, alle rot), Vertrag vom Koordinator · Vertrag (Koordinator), Controller |
| U47 | **erledigt (#382).** `halt` teilte den ctx zwischen `podman stop` und `podman kill`. Hing podman, war der ctx aufgebraucht, `kill` scheiterte sofort, und `EndCgroup` wurde nie erreicht: Die Prozesse einer App, die der Verwalter abschaltet, liefen weiter. Seit #382 hat `kill` eine eigene Frist (`killTimeout`, 5 s, ohne den ctx des Aufrufers), und hat podman die App nicht angehalten, gehen zuerst SIGTERM an die Prozesse der cgroup und eine Frist von `StopGrace` (`TermCgroup`), danach `cgroup.kill`. Was dabei auffiel, steht in U53. | vor #382 (`a7af0b88`): `ctl/install/remove.go:313-321`, `ctl/runtime/podman.go:596-611`; seit #382, mit #388 umgebaut, `ctl/install/remove.go:366-393`, `ctl/runtime/podman.go:602,605-629`, `ctl/runtime/cgroup.go:397,457` | erledigt (Zug 51) |
| U48 | **erledigt (#381).** Hielt ein anderer Kanal die Sperre einer App, antwortete der Controller beim Entfernen, Aktivieren und Sichern mit `E_LIMIT`, und das Web zeigte dafür „Zu viele offene Verbindungen.“. Seit #381 antwortet er `E_BUSY`; `E_LIMIT` bleibt für „kein Platz“. Im Fenster „Sicherung“ heißt `E_BUSY` jetzt `backup.busy` und `E_LIMIT` der neue Satz `backup.space` (P381-2, fünf Sprachen); beim Aktivieren und Entfernen zeigt die Shell den allgemeinen Satz für `E_BUSY`. | vor #381 (`5072cbdb`): `ctl/serve/remove.go:73-75`, `ctl/serve/activate.go:121-122`, `ctl/serve/backup.go:70-74`, `api/coreapp/backup.go:55`, `web/apps/backup.js:169`; seit #381: `ctl/serve/remove.go:76`, `ctl/serve/activate.go:125`, `ctl/serve/backup.go:73`, `api/coreapp/backup.go:58,61`, `web/apps/backup.js:171-172`, `apps/web/public/assets/lang/de-backup.json:29-30` | erledigt (Zug 54), #381 (cd-wire), entschieden am 07.12. und 10.12. (Protokoll des Entwurfs); Prüfer cd-ctl, cd-web-teilfehlt und der Koordinator · Vertrag (Koordinator), Controller, API, Web |
| U49 | **erledigt (#397).** Wurde ein Entfernen im Controller erst nach `E_TIMEOUT` fertig, glich die API ihre Zeile nicht ab: Sie behielt die Zeile der App, weil der Aufruf mit einem Code endete; `status` steht nur im Speicher, `notify` geht nur an die Shells, und `hello` trägt nur die Vertrauensliste und die Lizenzen. Die falsche Zeile entsteht schon heute, auch ohne U46. Entschieden am 07.12. (Protokoll des Entwurfs): Weg 3′, die API wartet bei deactivate, uninstall und delete-data auf `WithoutCancel` bis `core.RemoveWait` plus einen Rand und schreibt danach Zeile und Audit mit eigener Frist; Weg 1 als Netz, eine Notiz des Controllers, wenn ein Entfernen erst nach dem Ende seines Kanals fertig wird. Dieselbe Aufgabe zu wiederholen geht nicht: Sie gilt für genau einen Kanal, lebt höchstens 300 s, und nur die Shell kann sie unterschreiben. Eine Meldung „entfernt“ im Vertrag kommt erst, wenn beides nicht reicht. Dazu (A): Auf dem Call-Kanal gibt es kein Lebenszeichen; die Stille der Sitzungen ist U50. (B): Die Kanalzeile des Audits wird mit eigener Frist geschrieben (`dbwait.Round` auf `WithoutCancel`) und überlebt die Sitzung. Seit #397 wartet die API bei `deactivate`, `uninstall` und `delete-data` bis `core.RemoveWait` plus `removeMargin` (20 s, nicht gemessen; `relay.callWait`), auch wenn die Sitzung inzwischen endete, und schreibt danach Zeile und Notiz mit eigener Frist von 30 s (`afterRemoval`). Die Shell sperrt die Zeile, sagt nach 5 s ohne Antwort „Der Rechner arbeitet noch daran.“ und bei `E_TIMEOUT` oder `E_UNREACHABLE` einen eigenen Satz (`store.inst.maybestill`), dann liest sie die Liste neu. | vor #397 (`25285061`): `api/appstore/uninstall.go:34-36,92-95`; seit #397: `api/relay/call.go:46`, `api/relay/relay.go:92`, `api/appstore/uninstall.go:39,100`, `api/appstore/deletedata.go:54`, `web/apps/store.js:126,1098`, `shared/README.md:590`; `api/controllers/registry.go:49-52`; `api/browser/control.go:61`; `api/server/server.go:867`; `ctl/access/access.go:218-222`; `shared/task/task.go:24` | Konstante (`core.RemoveWait`, 20 min) und Notiz sind seit Zug 53 in `main` (#388, mit U46); den API-Teil baut cd-dbknoten nach U46, mit kleinem eigenem Rand, weil der Rand schon in `RemoveWait` steckt (Protokoll des Entwurfs, 10.12.); erledigt (Zug 59), #397 (cd-dbknoten) mit (B), K397-1 (ein Kommentar) und P397-1 (Pflicht von cd-web-teilfehlt: ein Fall gegen eine verschluckte Zeitschaltung, Mutant M8). Kleinpunkte ohne Fall: M2 (Neuzeichnen während einer Entfernung), M6 (die Liste nach `maybestill` neu lesen), M12 (`maybestill` bei anderen Aktionen als dem Entfernen). Berichtigt: Der Lauf von #397 auf `309fdec0` (48675069535) war schon am 10.12. ganz grün; die Fassung davor nannte ihn noch offen · Controller, API, Web |
| U50 | **erledigt (#387).** Untätige Sitzungen fielen hinter Apache: Nach dem ersten Rahmen hat eine Sitzung keine Uhr und keinen Ping, und der Balancer gibt eine Verbindung nach seiner Leerlaufgrenze auf (`timeout=65`; welche Zahl wirklich gilt, ist nicht gemessen). Seit #387 pingt die API jede Sitzungsleitung, die 20 s lang nichts geschrieben hat und gerade nichts schreibt (`link.PingInterval`); Browser antworten selbst (Vertrag: `shared/README.md:412`). Gemessen in der CI mit echtem Apache: 2.4.52 gibt eine stille Leitung nach 65 s auf, 2.4.58 nach 300 s (`docs/messung-apache-stille.md`); der Fall `TestAQuietLinkBehindApacheLivesOnlyWithAPing` steht in `tools/ci-must-run-user.txt`. | vor #387 (`5072cbdb`): `api/link/link.go:98-105`; seit #387: `api/link/link.go:147`; `apps/server-controller/templates/apache-apis.conf.tmpl:14` | erledigt (Zug 54), #387 (cd-web-apache) mit Z1 (der Ping nur auf stiller Leitung, weil die Bibliothek jedem Ping eine feste Schreibfrist von 5 s gibt) und P387-1 (eine Sperre am Anfang von `tools/apache-stille.sh`) (Protokoll des Entwurfs, 10.12.) · API, tools |
| U51 | **erledigt (#396).** `ForCode` legte `E_TIMEOUT` und `E_UNREACHABLE` beide auf `NodeAway` („Der Rechner für diese Aktion ist gerade nicht verbunden.“). Ein verbundener Rechner, der nur schweigt, stand dadurch falsch im Audit. Seit #396 gibt `ForCode(E_TIMEOUT)` den neuen Grund `reason.NoAnswer`, „Es kam nicht rechtzeitig eine Antwort.“; `E_UNREACHABLE` bleibt `NodeAway`. Ein Bruch der Eingabe in `coreapp` bekommt nur bei `E_TOOLARGE` noch `TooLarge`, sonst den Satz seines Codes (`inputWhy`). | vor #396 (`d3eb674e`): `api/reason/reason.go:104,199-200`, `api/browser/input.go:113`; seit #396: `api/reason/reason.go:110,206-207`, `api/coreapp/dispatch.go:364`; `docs/vertraege-v1.2.md:5979` (bleibt als Bericht stehen) | entschieden am 10.12. (Protokoll des Entwurfs): `E_TIMEOUT` bekommt einen Grund ohne Schuldigen, „Es kam nicht rechtzeitig eine Antwort.“, denn nicht jede Quelle liegt am Rechner (`browser/input.go:113` endet so, wenn der Browser nicht rechtzeitig schickt); erledigt (Zug 57b), #396 (cd-zaehler, Prüfer cd-migrate) · API |
| U52 | **erledigt (#393).** Ein App-Kanal zu einer gehaltenen App antwortete `E_UNREACHABLE` mit `ReasonRestoring` („Die Daten der App werden gerade aus einer Sicherung zurückgeholt.“). Die Sperre ist aber `appGuard`, und auch ein Aktivieren, Aktualisieren oder Entfernen hält sie; dann stimmte der Satz nicht. Seit #393 endet der Kanal Ende zu Ende mit `E_BUSY` und `ReasonHeld` („Ein anderer Schritt hält die App gerade, etwa ein Aktivieren, Entfernen oder eine Rücksicherung.“); das Terminal hat dafür einen eigenen Satz in fünf Sprachen, ohne Alarm. | vor #393 (`31fa53d5`): `ctl/serve/app.go:219-223`, `ctl/serve/reason.go:61`; seit #393 (an `d3eb674e`): `ctl/serve/app.go:219-224`, `ctl/serve/reason.go:61-63`, `apps/web/assets/apps/terminal/app.js:59`; `ctl/node/run.go:860-866` | erledigt (Zug 56), #393 (cd-wire) nach dem Plan vom 10.12. (Protokoll des Entwurfs) · Controller, Vertrag, Web |
| U53 | **erledigt (#388).** Nach `cgroup.kill` blieb der Eintrag der App in podman auf `running`. Das nächste `podman stop` scheitert mit 125 („conmon exited prematurely“), darum scheitert das erste Aktivieren oder das `rm` nach `halt` einmal; der zweite Versuch geht durch. Gemessen von cd-sicherung in #382 (WSL, podman 5.4.2). Ein Rückschritt war das nicht: Vorher scheiterte das Entfernen bei klemmendem podman jedes Mal. | `ctl/runtime/cgroup.go:397-403`; vor #388 (`5ed71e1c`) `ctl/install/remove.go:330-342`, seit #388 `ctl/install/remove.go:366-393`; `ctl/runtime/podman.go:605`; #382 | erledigt (Zug 53), #388 (cd-ctl) mit U46: Hat das Beenden der cgroup Prozesse gefunden, folgt ein `podman stop` mit eigener Frist, dessen Fehler verworfen wird; dazu P382-2 (eine Warnung, wenn der Stop scheiterte). Die Bedingung ist „es gab Prozesse“, auch wenn das SIGTERM allein reichte (Protokoll des Entwurfs, 10.12.) · Controller |
| U54 | **erledigt (#392).** Scheiterte `OnceCreate` für die ID einer Aufgabe, antwortete `rights.Check` bei jedem Fehler `E_VERIFY` mit `reason.TaskSpent`, auch wenn die Datenbank nur belegt war. Dann stimmte der Satz nicht, und ein zweiter Versuch hätte Sinn. Seit #392 wird nur `dbapi.ErrBusy` zu `E_BUSY` mit `reason.DB`, denn das heißt: Jeder Versuch wurde zurückgerollt. Jeder andere Fehler bleibt `E_VERIFY`; im Restfall nach #391 (1213 nach `CONN_FAIL`) trifft der nächste Versuch die schon stehende Zeile und bekommt ebenfalls `E_VERIFY`. Die Aktion läuft nie doppelt, weil sie nur nach einem gelungenen `OnceCreate` läuft. Fail-closed bleibt, solange offen ist, ob die Aufgabe verbraucht wurde (Protokoll des Entwurfs, 10.12.). | vor #392 (`31fa53d5`): `api/rights/check.go:165-166`; seit #392: `api/rights/check.go:166,177-180` | erledigt (Zug 55), #392 (cd-migrate), gebaut nach #385 (dieselbe Datei); `E_BUSY` nur, wo sicher „nicht verbraucht, nur belegt“ gilt, und kein zweiter Versuch löst die Aktion zweimal aus (Protokoll des Entwurfs, 10.12.) · API |
| U55 | **erledigt (#399).** Ein App-Kanal hält `appGuard` vom Prüfen bis zum Start des Containers. Ein zweites Fenster derselben App bekam darum kurz `E_BUSY` (seit U52). Gemessen: `podman ps` unter der Sperre dauerte 1153 bis 1347 ms (WSL). Seit #399 versucht ein App-Kanal die Sperre sofort, dann alle 50 ms, höchstens `chanWait` = 12 s; erst danach kommt `E_BUSY` mit `ReasonHeld`. Die 12 s sind nicht gemessen. Aktivieren, Entfernen, die Rücksicherung und die Lizenzrunde bekommen weiter sofort `E_BUSY`. `podman ps` und der Start unter der Sperre haben je `install.StepWait`. | vor #399 (`d3eb674e`): `ctl/serve/app.go:197,219-226`; seit #399: `ctl/serve/app.go:291,323,334`; `ctl/node/run.go:860-866` | entschieden am 10.12. (Protokoll des Entwurfs): begrenztes Warten nur für App-Kanäle, etwa 12 s, nicht 15 s, weil `relay.FirstGrantWait` und `keptTimeout` (`ctl/runtime/data.go:323`) diese Länge haben; dazu Fristen für `podman ps` und den Start in `ensure`; erledigt (Zug 58), #399 (cd-ctl) · Controller |

### Nur an der Anlage messbar

Nach dem Neuaufsetzen. Vom 20.11.: die Ursache von A1, die `500` von api-2 (A4), die Nachmessungen
A7 und A24, der erste Selbstlauf (S8), A10, A12, A18 und `cd-db` gegen eine echte MariaDB (S9). Neu:

- **Galera:** ob ein Knoten ohne Mehrheit `DO 1` ablehnt (#264); der Fehler 1047 im Pool (#277);
  die Klausel `AND totp = ?` zwischen Knoten (U21); der Verdacht zu `nodeNonPrimary` (20.11.); die
  Rechte des Kontos `cd` auf `cd_schema` (#310).
- **Apache:** ob `BALANCER_WORKER_NAME` beim Protokollieren gesetzt ist und ob Apache für
  `/assets/` `304` gibt (#270).
- **Zweiter Web-Knoten:** was ein Browser mit zwei DNS-Adressen beim Ausfall erlebt (#272, #281).
- **Terminal:** ein echtes pty mit vi, sudo und less (#296) und ein echtes Ende wegen Leerlauf (#309).
- **systemd:** `Invocation` gegen ein echtes systemd (#317); was `systemctl is-active` während
  eines automatischen Neustarts sagt (#310). `cd-api anchor` als root mit echtem journald (#274).

### Was nur Thomas kann

1. **Release-Schlüssel** (S3, danach S4).
2. **Laden** (S1, damit S2).
3. **Erstes cd-Release und Push von `cd-umbenennung`**, nur zusammen. Was der Code dafür braucht,
   ist in `main` (#280, #283; das Fenster „Sicherung", #329). Das Release entsteht in einem
   frischen Ordner, weil ein altes `release.json` ohne `programs` `cd-store release` abbrechen
   lässt (`docs/release-weg.md:394-401`). Der Zweig hat ulh-`main` seit `ae1b628` herein
   (cd-ulh, 07.12.); vor dem Push noch einmal nachsehen.
4. **Anlage neu aufsetzen** mit diesem Release; Testanlagen brauchen das seit #302 ohnehin. Danach
   ist die Liste „Nur an der Anlage messbar" dran.
5. **Ein öffentlicher Name** für den einen Lauf mit echtem Zertifikat (S10).
6. **Vier Entscheidungen:** `docs/recovery-modus.md` (a) eigener Abschnitt zu `cd-api anchor`,
   (b) nur ein Verweis auf `docs/vertrauensanker.md` oder (c) nichts; bis dahin gilt (c) (#274).
   Eine Passkey-Pflicht für Root-Aufgaben am Controller (U22). Der Umbau des ulh-Rahmens (A34). Ein eigener Dienstbenutzer für `cd-api` (U35).
7. **Den Zweig `ctl-entfernen` auf GitHub löschen.** Er ist ganz in `main` (`gh api
   repos/sorglos-it/cirrodesk/compare/main...ctl-entfernen`: 0 Commits voraus).

### Ohne Thomas baubar (Stand)

Größe wie am 20.11.: klein = eine Stelle, mittel = mehrere Dateien oder zwei Teile, groß = über
mehrere Teile oder eine Vertragsänderung.

- **Web-Tests:** A31, in Arbeit ist Schritt 5b, danach die übrigen bis zum Wegfall der
  Attrappe (cd-u19; 2a ist #330, 2b ist #360) · U28: die zwei Diagnosezeilen im Mock sind in `main` (#405), offen sind zwei Kleinpunkte · die Diagnosezeile ist seit Zug 46 in `main` (#365), einen Fall für ihren engen Filter brachte #376; das Muster steht in sechs WebKit-Jobs (das
  erste `page.goto` eines Falls, danach 30 s Stille bei `php -S`); offen sind (c) und (d). Erledigt: A31 Schritt 3 (#379), 4 (#390) und 5a (#403) samt der ersten Ursache von P403-1 (#408) und dem Notbehelf für die zweite (#410), U29 (#377), K377-1 (ein zu großer Körper an `setup` und
  den beiden Schritten der Anmeldung bekommt vom Mock 413 `E_TOOLARGE` wie von der API), K376-1 und K376-2 (#395), KLEIN395-1 (#398: Der Mock hält
  die Grenze genau bei `MaxRequest` und `E_INTERNAL` für andere Fehler fest).
- **Web:** U56 (cd-web-klein; die Karte cd-terminal-fokus ist zurückgezogen) · U58 (Karte cd-verbindung) wartet auf Thomas. Erledigt: U57 (#411); der Selbsttest von `config-test.php` löst einen echten `E_WARNING` und ein echtes `E_DEPRECATED` aus
  (#389, K378-2 und K378-3); jede PHP-Warnung macht `config-test` rot (#378); U20 (#352); U24, U25 und S12 (#354); der Dauerfall
  zu U27 (#355); ein eigener Temp-Ordner je Lauf für `tests/php/config-test.php` (#366); die Kommentare zu U23 (#375).
- **API:** Erledigt: der API-Teil von U49 (#397, mit dem Hinweis in der Shell); ein
  Grund ohne Schuldigen für `E_TIMEOUT`, U51 (#396); `E_BUSY` statt `E_VERIFY` bei belegter Datenbank, U54 (#392); die erste GRANT mit Frist, U34 (#386); untätige Sitzungen hinter Apache, U50 (#387, Ping auf stiller
  Leitung); der Rest von U7, `E_BUSY` an den Kanälen der Kern-Apps und in `rights.Check` (#385); Notizen eines Controllers, die eine App nennen, nur an Verwalter (#380); A32 (#350), U39 (#359), U26 (#363), U36 und U45 (#356),
  U42 (#358), U32 (#371).
- **Controller:** Erledigt: begrenztes Warten eines App-Kanals vor einer gehaltenen App, U55 (#399);
  `E_BUSY` und ein Satz ohne Halter für einen App-Kanal zu einer gehaltenen App, U52 (#393); `E_BUSY` statt `E_LIMIT` bei
  einer gehaltenen Sperre, U48 (#381; Controller, Vertrag, API und Web in einem PR); Grenzen für die Schritte des Entfernens, U46, mit `core.RemoveWait`, der Notiz aus U49, U53 und P382-2 (#388);
  U47 (#382), U37 (#349), A22 (3) und (4) samt
  U31 (2) (#348), U38 (#357), U44 (#368), U40 (#369), U23 (#372).
- **Datenbank:** Erledigt: K384-1 mit K401-1 (#401, der Fall aus #384 prüft eine Mindestdauer von 6 s, damit ein
  Store mit zu wenigen Versuchen rot wird); ein echter 1205 im MariaDB-Job, U7 (#384, Mindestzahl 22); die Kommentare
  in `sqlstore` zu wiederholten Galera-Fehlern, die schon festgeschrieben sein können (#391).
- **tools:** Stufe 2 der Programmnummern, U10, ist zurückgestellt · ob `toolchain` in `go.mod` von `go1.27.2` auf
  `go1.27.5` steigt, entscheidet Thomas. Erledigt: die Linux-Prüfung nimmt Go 1.27.5 (#402, `GO_VERSION` in
  `.github/workflows/linux.yml:61`), weil `govulncheck` am 10.12. ab etwa 22:30 UTC in 1.27.4 vier erreichbare Lücken der
  Standardbibliothek fand (GO-2026-7038, -7049, -7051, -7052); die Liste der Fälle, die im normalen
  Linux-Job laufen müssen, U43 (#373); U3 Schritt 4
  (#353), U41 (#361), die letzte Prüfung in `pin.sh` als `if`/`then` (SC2015, #364), die Mindestzahl des MariaDB-Jobs, 21 (#370), seit #384 22, das HTML-Verbot (#367,
  Zug 45): `tools/check-html-senken.sh` läuft in `check.sh`, sein Selbsttest im Prüf-Job; die Ausnahmen stehen
  in `tools/html-senken-erlaubt.txt` (Protokoll des Entwurfs, 07.12.).
- **ulh-Zweig `cd-umbenennung`** (den Push macht Thomas): A22 (1) und ulh-`main` sind gebaut
  (`a2096a1`, `ae1b628`), die Prüfung läuft · ein eigener Dienstbenutzer für `cd-api`, U35 (Plan,
  Entscheidung Thomas).
- **Vertrag, API, Datenbank, Web:** P9 (U7) ist ganz in `main` (#337, #385, #384).
- **Welle 2:** P15 (nach dem Schnitt v1.3) und der Recovery-Modus. Gebaut sind P5 aus derselben Liste (#299, #326)
  und die Folgen aus U19 (`boot.totphint`, `web/shell/main.js:419`, `web/auth/login.js:247`).

**So gemessen.** Grundlage sind die PR-Texte (`gh pr view`), die Läufe auf GitHub (`gh run view`)
und der Code von `c5b39efb`, für die Nachträge vom 07.12. der von `264c6c20` samt den Anleitungen
dieses Nachtrags, für U37, U10, S9 und U35 und für U21, U31, U33 und U38 der von `3af9db58`, für A22 (2) der von `4a1fdfe4` (Merge von #346; derselbe
Baum `11d03947` wie Zug 39, dessen Lauf 47746650207 grün war), für die Zeilenangaben auf
`docs/sicherungsziel-einhaengen.md` deren Fassung aus diesem Nachtrag, für die Züge 40 und 41 (A32, U3, U7, U20 und die Fälle von U37), für U27, U28, U36, U39–U45, das HTML-Verbot, den Temp-Ordner und die Bau-Liste oben der von `fa2579e1` (Merge von #351), für Zug 42 der von `77fccb31` (Merge von #355), für die Züge 43 und 44 (A22, S12, U24–U26, U31, U38, U39, U41), U23, U28, U32, U36, U40, U42, U44, U45, das HTML-Verbot und die Bau-Liste oben der von `65ce39c8` (Merge von #362), für Zug 45 (A31 Schritt 2b, das HTML-Verbot) und U46 der von `15d4a9b3` (Merge von #367), für Zug 46 (A32, U28, U36, U42, U44, U45, den Temp-Ordner, die Mindestzahl) und U47–U49 der von `25eb0635` (Merge von #370), für die Züge 47 und 48 (U23, U40), U34 und U46–U51 der von `f6a3fcd4` (Merge von #374), für Zug 49 (U43) und U52 der von `aac0e52a` (Merge von #373), für Zug 50 (U28, U29, U32) und U34 der von `a7af0b88` (Merge von #376), für Zug 51 (U46, U47, U53), U7, U28, U54, die Entscheidungen vom 10.12. (A31, U34, U48, U50–U52), die Spalte „Wer“ und die Bau-Liste der von `076ee4c2` (Merge von #382), für die Züge 52 bis 54 (A31, U7, U34, U46, U48, U50, U53), U14, U49, U51, U52, U54, die Bau-Liste und jede Zeilenangabe oben in eine Datei, die sich seit `076ee4c2` geändert hat, der von `31fa53d5` (Merge von #381), für die Züge 55 und 56 (U7, U28, U52, U54), U49, U51, U55, KLEIN395-1, die Bau-Liste und jede Zeilenangabe oben in eine Datei, die sich seit `31fa53d5` geändert hat, der von `d3eb674e` (Merge von #395), für die Züge 57b und 58 (U51, U55, KLEIN395-1, #402), U7, U49, die Bau-Liste und jede Zeilenangabe oben in eine Datei, die sich seit `d3eb674e` geändert hat, der von `25285061` (Merge von #399), für Zug 59 (U7, U49), U28, A31, Welle 2, die Bau-Liste und jede Zeilenangabe oben in eine Datei, die sich seit `25285061` geändert hat, der von `20b741be` (Merge von #397), für die Züge 60 und 60b, U28, A31, die Bau-Liste und jede Zeilenangabe oben in eine Datei, die sich seit `20b741be` geändert hat, der von `4d645708` (Merge von #405); U28 dazu aus den Logs der fünf Jobs, bei Läufen mit zweitem Versuch aus dem des ersten (`gh api …/actions/jobs/<id>/logs`), und U14 aus allen roten Läufen seit dem 06.12. samt den ersten Versuchen wiederholter Läufe; dazu `gh pr list` zum Kopf dieses PRs: Jede Pfad- und Zeilenangabe ist dort mit `git grep` oder `sed -n`
nachgesehen, jeder Testname mit `git grep`. ulh ist nur gelesen (`git log`, `git grep` in
`Z:\GitHub\unknown-helper`, `gh api`). Was nur der Koordinator weiß, etwa der Plan
von A31 und die Ursachen von A33 (cd-sicherung) und U32 (cd-zaehler), steht ohne weiteren Beleg da. **Nicht gemessen:** alles an der
Anlage, der ulh-Prüfsatz, der Inhalt eines Release-Archivs und ob `store.cirrodesk.org` erreichbar
ist.

## Stand am 20.11.2026 (nachgemessen)

Jede Zeile der Abschnitte 1–3 ist am 20.11.2026 neu gemessen: am CirroDesk-Code auf `main`
(`b7a21def`) und an ulh, dem Installationswerkzeug. Was danach auf `main` kam (#247 bis #252), ändert
keinen dieser Einträge; alle Zeilenangaben gelten für `d359b96a`. Dazu kommen zwei neue Zeilen aus der
Sichtung der API-Zweige (A29, A30). Die Tabellen ab „Stand am 15.11.2026" bleiben als Geschichte
stehen.

**Das Wichtigste**

- **69 Zeilen** (16 sperren, 35 halten auf, 18 stören uns; A29 und A30 sind neu, die Zahlen 14 und 32
  unten zählten anders): **22 zu, 21 teilweise, 26 offen.**
- **„Zu" heißt: im Code.** Beim Nutzer ist davon fast nichts. Das letzte Release ist 0.2.2 vom
  23.10.2026 (`gh release list`), ulh-`main` steht seit dem 07.11. still. Was danach gebaut wurde, kommt
  erst mit dem **ersten cd-Release** und dem **Push von `cd-umbenennung`** an — nur zusammen, beides
  macht Thomas. Schon beim Nutzer sind S13 (seit 0.2.0), A20 und U17 (auf ulh-`main`).
- **Abschnitt 5 ist zum Teil überholt.** Thomas hat am 24.10.2026 geschrieben: „keine ahnung entscheide
  selbständig nach den grundsätzen stabilität vor sicherheit vor performance"
  (`docs/thomas-entscheidet.md:5-6`). Danach sind dort 28 von 32 Fragen entschieden (hier stand 27), darunter P10,
  `noexec` (A15), der Digest (A16) und die Rohtasten im Terminal (A17). **Im Entscheidungsprotokoll des
  Entwurfs fehlten diese Entscheidungen**; am 20.11.2026 sind sie nachgetragen. Die
  stehende Zustimmung (S8) ist am 15.11. entschieden, der Push für A20 am 30.10. geschehen.
- **Bei Thomas bleiben fünf Dinge**; die sieben offenen Entscheidungen sind am 20.11.2026 gefallen. Ohne
  ihn baubar ist der Rest,
  meist in kleinen Stücken. Beide Listen stehen am Ende dieses Abschnitts.

**Abkürzungen in den Belegen.** `api/`, `ctl/`, `db/` = `apps/server-api/classes/`,
`apps/server-controller/classes/`, `apps/server-db/classes/`; `web/` = `apps/web/public/assets/js/`.
`TE` = `docs/thomas-entscheidet.md`, `Buch` = `docs/vertraege-v1.2.md`, `Entwurf` =
`docs/superpowers/specs/2026-09-19-ngc-kern-design.md`. ulh-Skripte liegen unter
`apps/cli-ulh/assets/scripts/`: `ulh-main:` = ulh-`main` `2181c9b` (das holt jede ulh-Installation),
`cdu:` = ulh-Zweig `cd-umbenennung` `7c1e554`.

### ulh

- **ulh-`main`** (`2181c9b`, 07.11.2026) ist unverändert (`git ls-remote`). Die Skripte heißen dort
  `ngc-*.sh` und erwarten Releases mit `ngc-*`-Dateien. Pull Requests im ulh-Repo: keine
  (`gh pr list -R sorglos-it/unknown-helper --state all` listet 0).
- **`cd-umbenennung`** (`7c1e554`) liegt nur lokal in `Z:\GitHub\unknown-helper`: 9 Commits, 19
  Dateien. Darin die Umbenennung auf `cd-*.sh`, die Balancer-Datei aus dem Vertrag (A4),
  `RuntimeDirectoryPreserve=yes` für die API, das Entpacken der Oberfläche aus `ui/` (S7) und ein
  Unit-Kommentar zum Beitritt.
- **Prüfsatz heute gemessen** (WSL Debian, OpenSSL 3.5.7, Baum per `git archive`, Sonde `(exit 7)` =
  7): `7c1e554` **864 bestanden, 0 rot**; `2181c9b` **849 bestanden, 0 rot**; übersprungen 0. Nicht
  gemessen: ulhs Prüfung auf GitHub, ein echtes Debian außerhalb von WSL.
- Auf GitHub liegt noch `ulh-s3a-kommentar` (`2094cac`, alte Namen): die Berichtigung S3a, die
  `cd-umbenennung` fehlt.

### 1. Sperrt — heute

| # | Stand am 20.11.2026 | Beleg | Wer |
|---|---|---|---|
| S1 | **offen.** Entschieden (Variante A, 15.11.), Anleitung da. Es fehlen Store-Schlüssel, Adresse und Katalog; ohne eigenen Store hält die Installation an. | Entwurf :1060; `docs/cd-store-betreiben.md` (PR 214); `cdu:cd-api.sh:96-97` (Adresse `https://store.cirrodesk.org`, Schlüssel ein Platzhalter), Abbruch `:413-416`; `ulh-main` gleich mit ngc-Namen | Thomas: Schlüssel, Webspace, Adresse, Push |
| S2 | **teilweise.** Drei echte Apps gebaut (Rechner, Uhr, Dateien), keine veröffentlicht, weil es keinen Laden gibt (S1). Das alte Beispiel `calculator` liegt entgegen der Entscheidung noch im Web-Teil und geht mit jedem Release raus. | PR 202, 215, 212 (`apps/store-*`); Entwurf :1069; `tools/release/entrypoints-web.txt:13` | Veröffentlichen: Thomas (über S1). Beispiel entfernen: baubar, klein · Web, tools |
| S3 | **offen.** Alle vier Skripte tragen den Dateischlüssel `pN6Z6a9NR0aG6aEJIJ5EHg`, nicht den Stick. | `cdu:cd-api.sh:88`, `cd-all.sh:169`, `cd-controller.sh:89`, `cd-web.sh:105` (`ulh-main` gleich); `docs/release-schluessel.md:17-21`; TE :17 (Fragen 2, 3 bleiben bei Thomas) | Thomas: Entscheidung, Schlüssel |
| S3a | **offen.** Der falsche Satz steht auf beiden ulh-Ständen; die Berichtigung liegt nur auf `ulh-s3a-kommentar`, mit alten Namen. | `cdu:cd-all.sh:167`, `cd-api.sh:85`, `cd-controller.sh:87`, `cd-web.sh:102` | baubar, klein · ulh-Zweig |
| S4 | **offen.** `Sign` unterschreibt weiter die rohe Nachricht; der Stick kann das nicht. | `shared/sign/sign.go:120` | Thomas (folgt aus S3); danach groß · shared/, Web, tools, ulh |
| S5 | **offen.** Entschieden ist ein Unterbefehl `test-key <Datei>` (Frage 6), gebaut ist er nicht; der Schlüssel bleibt eine nackte Zuweisung. | TE :81; `test-key` 0 Treffer auf `ulh-main`, `cdu`, `ulh-s3a-kommentar`; `cdu:cd-api.sh:88` | baubar, mittel · ulh-Zweig |
| S6 | **zu.** Einen eigenen Passkey hinzufügen geht. | PR 203; `web/apps/users.js:689` (`credentials.create`); `apps/web/tests/shell/passkey-add.spec.js` | — |
| S7 | **zu.** Das Web-Paket legt die Oberfläche unter `ui/`, der Controller weist anderes ab, ulh entpackt die `ui/`-Form. | PR 211, 213; `tools/pack-release.sh:178-224`; `TestInstallWebRefusesAPackageWithoutUI` (`ctl/update/install_test.go:1503`); `cdu` `32ef215`, `cd-web.sh:626-656`, ulh-Fall „an archive written by cd-store web goes in" | Release und Push, nur zusammen (Thomas) |
| S8 | **zu.** Ohne gespeicherte Fassung fragt der Controller das Programm oder liest `ui/VERSION`. Ein Lauf an der Anlage fehlt. | PR 210; Entwurf :1062; `ctl/update/install.go:396-455`; `TestInstallWithoutAWrittenVersionAsksTheProgram` (`install_test.go:1532`) | Lauf an der Anlage (Thomas) |
| S9 | **teilweise.** `cd-db backup/restore` gibt es und wird gebaut, kommt aber auf keinen Datenbankknoten: kein Release-Teil, kein ulh-Skript. Nie gegen eine echte MariaDB gelaufen. | PR 198, 231; `tools/build-release.sh:202` (`api_progs="cd-api cd-store"`); `TestThereIsNoDatabasePart` (`tools/release/release_test.go:56`); in ulh installiert kein Skript `cd-db` (beide Stände) | Weg wählen: Koordinator; dann baubar, mittel · tools, cd-store, ulh. Lauf: Anlage |
| S10 | **offen.** Entschieden ist ein Lauf mit echtem Namen vor der Veröffentlichung (Frage 32); gemacht ist er nicht. | TE :384 | Thomas: öffentlicher Name, Anlage |
| S11 | **offen.** Nur VM 301 trägt die Rolle `web`. | `docs/proxmox-sechs.md:40`; kein Eintrag im Protokoll | entschieden 20.11.: zweiter Knoten, gleicher Name, gleiches Zertifikat; danach mittel · ulh, tools, docs |
| S12 | **teilweise, fast zu.** Alle fünf Sprachen haben je 459 Schlüssel in 11 Dateien. Rund 15 Texte sind noch deutsch, etwa „im Monat" und „je Benutzer" an jedem Preis und die Terminal-App. | PR 230, 233, 238–241; `apps/web/public/assets/lang/` (mit node gezählt); `web/apps/store.js:1067,1069`; `apps/web/assets/apps/terminal/app.js:56-59` | baubar, klein · Web |
| S13 | **zu, seit 0.2.0 auch beim Nutzer.** Eine Lizenz mit Ausstellungszeit in der Zukunft wird abgewiesen. War schon am 30.10. erledigt. | `api/appstore/license.go:101`; `TestALicenseIssuedInTheFutureIsRefused` (`license_test.go:736`); `a9592aa6` und `d1f0f175` sind Vorfahren von `v0.2.0` | — |
| S14 | **zu.** Die Oberfläche öffnet die Vertrauensliste bei der neuesten Fassung. Auf `main` erst seit dem 08.11. (PR 164), nicht in 0.2.2. | `589324b8` ist Vorfahr von `main`, nicht von `v0.2.2`; `apps/web/tests/shell/trustgrowth.spec.js:47` | — |
| S15 | **zu im Code.** `cd-ein` wurde nie eingerichtet (Punkt 100). Eine solche Anlage antwortet jetzt `E_NOT_SET_UP` und schickt zur Einrichtung (wie A3). | Buch :8235; `api/login/start.go:79-86`, `finish.go:102-108`; `TestALoginBeforeTheSetupSaysNotSetUp` (`notsetup_test.go:20`) | Maschine geht mit dem Neuaufsetzen (Thomas) |

### 2. Hält auf — heute

| # | Stand am 20.11.2026 | Beleg | Wer |
|---|---|---|---|
| A1 | **teilweise.** Der Controller schreibt jetzt, warum er eine Aktivierung abweist. Die API schreibt bei ihren eigenen Abweisungen (`E_VERIFY`) nur „Der Rechner hat die Aufgabe abgelehnt" ins Audit, keine eigene Zeile. Die Ursache aus R5 ist nie gefunden. | PR 216; `ctl/install/activate.go:193-202`; `TestTheJournalSaysWhyAnActivationWasRefused` (`reason_test.go:232`); `api/appstore/activate.go:199,382`; `api/coreapp/store.go:333-339` | API-Zeile: baubar, klein · API. Ursache: Anlage |
| A2 | **zu.** Fehlt die Datenbank, startet der Controller nicht und sagt es. | PR 225; `ctl/node/run.go:582-585`; `TestAControllerWithoutItsDatabaseDoesNotStart` (`nodb_test.go:17`) | — |
| A3 | **zu.** Eigener Code `E_NOT_SET_UP`; die Anmeldung schickt zur Einrichtung. | PR 209, 220, 234; `shared/wire/wire.go:470-473`; `notsetup_test.go:20`; `apps/web/tests/shell/busy.spec.js:296` | — |
| A4 | **teilweise.** Die Balancer-Vorlage trägt `connectiontimeout=2`, `Retry-After` und `LogLevel proxy:info`; in ulh nur auf `cdu`. Die nackte `500` bleibt mit Absicht. Warum api-2 sechs `500` gab: offen. | `ctl/apache/apache.go:109-140`; `TestTheBalancerAnswersAMissingMemberHonestly` (`apache_test.go:685`); `cdu` `5146658`; Buch :6959 | Push, Release, Anlage (Thomas) |
| A5 | **zu.** Eine Zeile, wenn ein Laden ausfällt, und eine, wenn er wiederkommt. | PR 204; `api/appstore/fetch.go:195,209-227`; `TestJournalSaysAChangeOnce` (`journal_test.go:14`) | — |
| A6 | **zu.** Die Kanalnummer wird frei, sobald beide CLOSE da sind; das nächste OPEN geht nicht mehr verloren. | PR 205, 236; `ctl/link/channel.go:571,713`; `TestOpenWhileOwnCloseIsStillBeingWritten` (`channel_test.go:1424`) | — |
| A7 | **teilweise.** Es war ein halber Vorgang; der Rest ist gebaut. Die Oberfläche fragt die Liste nach „Aufnehmen" nicht neu ab. Nicht nachgemessen. | `api/coreapp/users.go:266-339`; `TestAListedControllerLeavesTheWaitingList` (`users_test.go:1069`); `web/apps/users.js:1671-1676` | Liste neu abfragen: baubar, klein · Web. Messung: Anlage |
| A8 | **offen, ohne Anlage lösbar.** Die „fünfte" Einstellung ist die HSTS-Zeile des ganzen Hosts, dieselbe wie die vierte. ulh zählt Zeilen statt Einstellungen und warnt darum ohne Grund. | `apps/web/templates/apache-vhost.conf:404`, `:640`; `ulh-main:ngc-web.sh:1084-1087` | baubar, klein · ulh-Zweig, docs |
| A8a | **teilweise.** Fehlt ein Controller, steht nach zwei Runden eine Warnung im Journal. Die Oberfläche meldet es nicht, und fehlende API- oder Datenbankknoten prüft niemand. | PR 208; `api/server/missing.go:31-50`; `TestAbsenceSaysOnceGoneAndOnceBack` (`missing_test.go:12`); das Feld `online` gibt es (`shared/core/results.go:142`) | baubar, mittel · Web |
| A8b | **teilweise.** Bei jedem Start meldet CirroDesk eine abweichende Spalte im Journal. Es startet trotzdem, und so bleibt es (entschieden 20.11.). | PR 159; `db/sqlstore/drift.go:25,110` (kam mit PR 198); `TestCheckColumnsFindsTheBentColumn` (`drift_test.go:15`); `docs/schema-pruefung-beim-start.md:330-339` | entschieden 20.11.: Weg A wird nicht gebaut, das Blatt ist nachgezogen; der Fall für `OncePeek` (A19a) bleibt · Datenbank |
| A8c | **teilweise.** Jede API-Anfrage hat jetzt eine Zeile mit dem Knoten. Apaches Protokoll nennt den Arbeiter des Lastverteilers weiter nicht. | PR 204; `api/server/reqlog.go:22-45`; `TestRequestLogNamesNodePathAndStatusOnly` (`reqlog_test.go:18`); `apache-vhost.conf:319`, `BALANCER_WORKER` 0 Treffer | baubar, klein · Web |
| A9 | **zu.** Abgelaufene Lizenz: kein Container, `E_LICENSE`. | PR 200; `ctl/serve/app.go:245-259`; `TestAnAppWithoutALicenceReachesNoContainer` (`reason_test.go:400`) | — |
| A10 | **zu im Code.** Jede App bekommt eine eigene cgroup mit `pids.max`, `memory.max` und `cpu.max`, und der Controller liest jede Zahl zurück. „Delegate oder linger" entfällt. | PR 155; Buch Punkt 101; `ctl/runtime/cgroup.go:199-339`; `cgroup_test.go:249,292` | Anlage (Thomas) |
| A11 | **zu.** Eine Grenze, die nicht greift, fällt auf; ein Container außerhalb seiner cgroup wird angehalten. Rest: beim `create` geht podmans stderr verloren. | PR 155; `cgroup.go:317-339`; `TestEnsureCgroupRefusesWhenTheKernelDoesNotHoldTheLimit` (`cgroup_test.go:292`); `ctl/runtime/podman.go:350` | Rest: baubar, klein · Controller |
| A12 | **zu im Code.** Was eine App in `/tmp` schreibt, zählt gegen ihre Speichergrenze (Vorgabe 256 MiB); gemessen: 400 MiB führen zum Abbruch. | `ctl/runtime/podman.go:270-287`; `cgroup.go:279-286`; Buch :8470-8482 | Anlage (Thomas) |
| A13 | **teilweise.** Der Beitritt prüft die MAC jetzt vor dem Verbrauch. Die Kopplung von Controllern verbraucht weiter zuerst, und den Zähler aus Frage 23 gibt es nirgends. | PR 206, 221; `api/join/join.go:122,163`; `api/controllers/pair.go:89`; `TestPairSpendsTheSecretBeforeTheMAC` (`pair_test.go:123`); TE :277 | baubar: Zähler mittel · shared/, API; danach Kopplung klein · API |
| A14 | **zu.** Eine zweite Anfrage für einen wartenden Namen wird abgewiesen. Rest: der Text sagt noch „Der Beitrittscode ist verbraucht", seit PR 221 falsch. | PR 201; `api/join/join.go:146-157`; `TestASecondRequestForAWaitingNameIsRefused` (`join_test.go:478`); `apps/server-api/main.go:246` | Rest: baubar, klein · API |
| A15 | **offen, aber entschieden.** `noexec` auf `/data` ist seit 24.10. beschlossen (Frage 25, „vor der Veröffentlichung"), nicht gebaut. | TE :305; `ctl/runtime/podman.go:304` (`rw,nosuid,nodev`) | baubar, klein · Controller, docs |
| A16 | **teilweise.** Der Digest ist seit 15.10. festgenagelt, und wer ihn anhebt, ist geregelt. Es fehlt die Prüfung, die meldet, wenn er alt wird (Frage 26). | `apps/server-controller/templates/terminal/Containerfile:30`; `tools/pin-base.sh:11-24`; `pin-base` sonst 0 Treffer in `tools/` und `.github/` | baubar, klein · tools |
| A17 | **offen, aber entschieden.** Rohtasten (Frage 27); gebaut ist weiter das Zeilenfeld. | TE :327; `apps/web/assets/apps/terminal/app.js:118-119,377-403` | baubar, mittel bis groß · Web |
| A18 | **offen, nur an der Anlage.** Der Code schreibt `innodb_encrypt_log=ON`; das `OFF` auf db-3 kam aus einer Handdatei. | `cdu:cd-db.sh:517` (`ulh-main` gleich); `apps/server-db/templates/galera.cnf:62`; Buch Punkt 93 | Neuaufsetzen (Thomas) |
| A19 | **offen.** `wsrep_dirty_reads` ist nirgends gesetzt (entschieden 20.11.: bleibt aus). | 0 Treffer in `apps/` beider Repos; Buch :6954 | eine Zeile `wsrep_dirty_reads=OFF` mit Grund in `apps/server-db/templates/galera.cnf`: klein · Datenbank |
| A19a | **zu.** Der Ablauf eines Einmalwerts wird zusätzlich in Go geprüft. | PR 181; `db/sqlstore/once.go:163-169`; `TestOnceUseRefusesAnExpiredValueOnABentColumn` (`expiredtype_test.go:73`) | — |
| A20 | **zu, auf ulh-`main`.** Die API darf `/etc/ngc` schreiben (seit 30.10., Merge `a61e3fc`); die `/etc/cd`-Form steht auf `cdu`. | `ulh-main:ngc-api.sh:57,1085`, `ngc-all.sh:1443`; `cdu:cd-api.sh:1094` | Push der Umbenennung (Thomas) |
| A21 | **offen.** Kein Skript legt `/var/lib/cd/staged` an. | gelesen in `cdu:cd-api.sh:646-656`; `mkdir` oder `ensure_dir` darauf: 0 Treffer auf beiden ulh-Ständen | baubar, klein · ulh-Zweig |
| A22 | **teilweise.** Sicherung und Rücksicherung gibt es als Befehle; `cd-db` kommt nicht zum Nutzer (S9). In der Oberfläche gibt es beides nicht. | `apps/server-api/main.go:73`; `db/dbcli/dbcli.go:47,112`; „backup" und „sicherung": 0 Treffer in `apps/web/public/`, `apps/web/assets/` | baubar, groß · shared/, API, Controller, Web |
| A23 | **offen.** Das Wiederherstellen legt Benutzer und Datenordner einer App nicht an; die Form ist am 20.11. entschieden: ein eigener Schritt, nicht `node.Restore`. | `ctl/node/restore.go:139,216`; `docs/sicherung-und-weg-zurueck.md:993` | dbKey über die alte `controller.json` vorgeben: Anleitung und ulh-Fall, klein · docs, ulh-Zweig |
| A24 | **teilweise.** Gebaut wie am 15.11. entschieden: ein Kanalfehler schließt nur den Kanal. Ob das den gemessenen Fall trifft (Punkt 77, `ErrLink` im Controller), ist offen. | PR 224; `api/controllers/tunnel.go:203-225`; `TestAContractBreakOnOneChannelLeavesTheOthersAlone` (`tunnel_test.go:249`) | Nachmessung: Anlage (Thomas) |
| A25 | **teilweise.** `cd.store/refresh` gibt es in Vertrag und API, höchstens einmal je Minute. Die Oberfläche ruft es nicht; der Knopf „Jetzt nachsehen" baut nur den Schirm neu. | PR 227; `shared/core/core.go:56`; `TestRefreshNowFetchesAtMostOnceAMinute` (`refresh_test.go:8`); `ACT_REFRESH` nur in `web/contracts/core.js:66,142`; `web/shell/stale.js:51` | baubar, klein · Web |
| A26 | **teilweise.** Der Kopplungscode gilt 24 Stunden, und „Kopplungscode zeigen" gibt jederzeit einen neuen aus. Entschieden ist eine Stunde (Frage 18). | `shared/tunnel/tunnel.go:35` (`PairLifetime = 86400`); `web/apps/users.js:1530`; TE :215 | baubar, klein · shared/ (Koordinator) |
| A27 | **offen.** Die Anleitung nennt vier WSL-Fallen, nicht das gemeinsame Netz. | `docs/installation-kleines-system.md:780-802` | baubar, klein · docs |
| A28 | **offen.** Die Anleitung beginnt weiter mit „zwei Entscheidungen von Thomas" und beschreibt das Web-Paket in alter Form. | `docs/installation-kleines-system.md:57,94-96,281` | baubar, klein · docs (endgültig mit dem cd-Release) |
| A28a | **offen.** Für `/assets/` setzt die Vorlage keinen `Cache-Control`; jede Anmeldung lädt ihr Rechenwerk neu. | `apache-vhost.conf:594` (nur Kommentar), `:636-642`; `web/contracts/proof.js:254` | baubar, mittel · Web |
| A29 | **offen, neu.** Den Vertrauensanker außerhalb der Datenbank legt nur die Kopplung eines Controllers an; die API rückt ihn nur vor, wo die Datei schon liegt. Ein API-Server ohne gekoppelten Controller hat diesen Schutz nicht, auch ein beigetretener nicht: der Beitrittscode trägt den Anker, die API zeigt ihn nur an. Im Labor am 24.10. gemessen: api-1 und api-2 ohne Datei, die Liste auf Fassung 3. | `ctl/node/main.go:287`; `api/state/trust.go:228,239` (`advanceAnchor`), `:287-294` (`ResealAnchor`: „An installation without the file never gets one here"); `api/join/run.go:201`; `docs/proxmox-sechs.md:309-317` | entschieden 20.11.: zuerst ein Rückweg für root (E), dann anlegen bei Einrichtung und Beitritt und vorrücken beim Auffrischen (B–D) in einem Zug; E mittel, B–D klein · API, docs |
| A30 | **offen, neu; die Behebung liegt in PR #257 (offen).** Ein App-Paket lässt sich auf einer eingerichteten Anlage nicht hochladen. Hochladen ist immer „kritisch", der erste Verwalter steht auf Stufe `critical`, aber die Oberfläche schickt den Upload ohne unterschriebene Aufgabe und ohne Bestätigung; die API antwortet `E_CONFIRM`. Die Test-Attrappe stand auf Stufe `off`, darum fiel es in keinem Fall auf. Rest laut #257: `cd.store/api/set-update` geht weiter ohne Aufgabe. | `shared/core/core.go:310-318`; `web/auth/setup.js:181`; `web/apps/store.js:547` (`this.ask(A.upload, null, …)`), `:884-886`; `shared/task/task.go:175,183`; `api/rights/check.go:146,165-166`; `web/shell/fake-link.js:597`; PR #257 | #257 prüfen und zusammenführen (Koordinator) |

### 3. Stört uns — heute

| # | Stand am 20.11.2026 | Beleg | Wer |
|---|---|---|---|
| U1 | **teilweise.** Alle sechs Grenzen der Vertrauensliste haben seit 18.10. einen Fall. Es fehlt ein Fall, der `session.go:481` gegen eine ungeprüfte Liste hält; `vertragsdeckung.md` sagt noch „kein Fall". | `TestTheSizeCapsOfAListAreValidated` (`shared/trust/trust_test.go:866`), `TestTheBudgetAndTheCapsAgree` (`budget_test.go:19`); `shared/session/session.go:481` | baubar, klein · shared/ (nur Fälle) |
| U2 | **zu.** Alle vier Prüffälle sind in Ordnung. Nebenbei: E15 überspringt sich auf GitHub, weil dort kein busybox-Abbild liegt. | `ctl/install/activate_test.go:1193`; `ctl/node/run_test.go:525` (PR 217); `ctl/terminal/terminal_test.go:540`; `ctl/serve/attack_test.go:400-446` | — |
| U3 | **teilweise.** `TestReleaseScript` läuft bei jedem Push mit echtem `jq`. `tools/release-gate.sh` ist nie gelaufen (Schritte 4–6), `govulncheck` läuft in keiner Prüfung. | `gh run view 44636049436` (`b7a21def` grün); `tools/release-gate.sh:11`; `release-gate` und `govulncheck` 0 Treffer in `.github/workflows/` | baubar, klein · tools; gegen ein echtes Release erst mit dem cd-Release |
| U4 | **offen, aber entschieden.** `cd-api migrate` lädt weiter die ganze `api.json`, und niemand startet es außer von Hand. Entschieden ist P7 (a). | `apps/server-api/main.go:71,136-137,165-166`; `LoadMigrate` 0 Treffer; TE :227 | baubar, groß · shared/, API, Controller, ulh |
| U5 | **teilweise.** P10 ist am 24.10. entschieden: ein unbekannter Code wird angenommen. Gebaut ist es nicht, und im Protokoll steht es nicht. | TE :144; `shared/wire/wire.go:532-535` weist ab, gehalten von `wire_test.go:436`; `web/contracts/wire.js:570` | Protokoll: Koordinator. Bau: wenige Zeilen, aber Vertragsänderung · shared/, Web |
| U6 | **offen, aber entschieden.** P8, eigener Schließgrund für den Leerlauf, nach P10. | TE :154; `E_IDLE` 0 Treffer in `shared/`, `apps/` | baubar, groß · shared/, Controller, Web |
| U7 | **offen, aber entschieden.** P9 (`E_BUSY`), nach P8. „Datenbank besetzt" wird weiter ein interner Fehler. | TE :164; `api/httpapi/fault.go:83-84`; `E_BUSY` nur in Kommentaren | baubar, groß · shared/, API, DB, Web |
| U8 | **offen, aber entschieden.** P1 (a). `store.ValidDownloadURL` gibt es nicht; Pfad und Query einer Download-Adresse prüft niemand. | TE :174; `shared/store/catalog.go:208`; `api/appstore/fetch.go:433-446` | baubar, klein im Umfang (Vertragsergänzung) · shared/, API |
| U9 | **offen, aber entschieden.** P11, P12, P5, P14 und P15; keiner gebaut. | TE :185, :195, :205, :251, :262; `shared/dbapi/dbapi.go:83-99` (kein Verweisfeld) | P11, P12, P14: klein · shared/. P5: groß · shared/, DB, Controller. P15: groß, nach dem Schnitt |
| U10 | **teilweise.** Entschieden ist eine eigene Release-Nummer (Frage 31). Gebaut ist eine Nummer, die in alle Programme gestempelt wird; im Vertrag steht es nicht. | TE :374; `tools/build-release.sh:5-6,223`; `shared/store/catalog.go:146` | Satz: klein · shared/. Ob das Gebaute zur Entscheidung passt: Koordinator |
| U11 | **offen.** ulh legt `/var/lib/cd` mit `0755` und `release.seq` mit `0644` an. Entschieden 20.11.: `0711` und `0640`. | `cdu:cd-api.sh:734,736` (ebenso die anderen drei Skripte, `ulh-main` gleich); Buch :7293 | alle vier Skripte gleich ändern: klein · ulh-Zweig |
| U12 | **zu.** Der Kommentar an `--read-only` sagt jetzt, was stimmt. | PR 155; `ctl/runtime/podman.go:270-286` | — |
| U13 | **teilweise.** Die Herkunft ist geklärt: die Warnzeilen von rootless podman. Sie zählen weiter als stderr der App. | `ctl/runtime/cgroup.go:43-51`; `ctl/serve/call.go:207-210` | baubar, klein · Controller |
| U14 | **teilweise.** Die Vorrichtung ist behoben (Punkt 85: danach 30 von 30 grün). Warum der Runner häufiger stückelt, ist ungemessen. | `ctl/terminal/terminal_test.go:683,712` (`7a946603`); Buch :6159 | baubar, klein · docs |
| U15 | **zu.** `STAND.md` ist vom 19.11.2026, mit Nachträgen vom 20.11. | `docs/STAND.md:3`; PR 244, 246, 248 | — |
| U16 | **zu, war kein Mangel.** Die Vertrauensliste kennt nur `api` und `controller`; `web` ist die Rolle eines Controllers. | `shared/trust/trust.go:50-53` | — |
| U17 | **zu.** Einheit und Programm sagen beide `0711`. | `ulh-main:ngc-controller.sh:1244` (seit 25.10.); `cdu:cd-controller.sh:1244`; `ctl/runtime/run.go:65-67` | — |
| U18 | **offen.** Die Oberfläche schickt den Anmeldebeweis weiter, bevor sie prüft, mit wem sie spricht; am 20.11. als gewollt entschieden (siehe U19). | `web/auth/login.js:177,195,201`; `api/login/trust.go:33` | nichts zu bauen |

### Was nur Thomas kann

1. **Release-Schlüssel** (S3, danach S4): Stick oder Datei (TE, Fragen 2 und 3).
2. **Laden** (S1, damit S2): Store-Schlüssel ziehen, Webspace und Adresse festlegen (ulh nimmt
   `https://store.cirrodesk.org` an), Katalog hochladen, Schlüssel in ulh eintragen (TE, Frage 4).
3. **Erstes cd-Release und Push von `cd-umbenennung` nach ulh-`main`**, nur zusammen (`docs/STAND.md`,
   „Auslieferungskette"). Erst damit kommt alles, was oben „zu" heißt, beim Nutzer an.
4. **Anlage neu aufsetzen** mit diesem Release. Damit erledigen sich A18 und S15. Erst danach messbar:
   die Ursache von A1, die `500` von api-2 (A4), die Nachmessungen A7 und A24, der erste Selbstlauf
   (S8) und `cd-db` gegen eine echte MariaDB (S9).
5. **Ein öffentlicher Name** für den einen Lauf mit echtem Zertifikat (S10, TE Frage 32).

**Die sieben Entscheidungen, die nicht auf dem Blatt vom 24.10. standen, sind am 20.11.2026 gefallen**
(Nachtrag): Thomas hat bestätigt, dass seine Vorgabe vom 24.10. auch für sie gilt, und der Koordinator hat
nach der Rangfolge entschieden. `wsrep_dirty_reads` (A19) bleibt aus; die Form des Wegs zurück (A23) ist
festgelegt; bei abweichender Spalte (A8b) startet CirroDesk weiter und meldet es; die Rolle `web` bekommt
einen zweiten Knoten (S11); `/var/lib/cd` wird `0711` (U11); „erst beweisen, dann prüfen, wem" (U18) ist
gewollt; ein API-Server legt seinen Anker selbst an, sobald es einen Rückweg gibt (A29). Das Warum steht
je Zeile im Protokoll des Entwurfs, Abschnitt 6. Bei Thomas bleiben nur 1–5.

**Neu beim Entscheiden gefunden (20.11.2026), noch nicht eingeordnet:**
- **U19: Jede Sitzung kann die Passwort-Prüfwerte aller Konten lesen.** Die Vertrauensliste trägt für
  jedes Passwortkonto den abgeleiteten öffentlichen Schlüssel und die KDF-Parameter
  (`shared/proof/proof.go`, `UserKey`: `pub`, `kdf`), und `api/login/trust.go` gibt die Kette jeder
  Sitzung. Wer angemeldet ist, kann damit das Passwort jedes anderen Kontos offline raten (Argon2id mit
  den echten Parametern). Passkey-Konten betrifft es nicht. Entscheidung fehlt; zuerst abwägen.
- **Vermutet, nicht gemessen:** Der Testknoten `nodeNonPrimary` lehnt schon das `SET` beim Verbinden ab
  (`db/mariadb/fakenode_test.go:51,243`); eine echte MariaDB erlaubt `SET` auf einem Knoten ohne
  Mehrheit. Dann greift das Ausweichen auf den nächsten Knoten (`db/mariadb/nodes.go:107-144`) im Feld
  vermutlich nicht. Messen an der Anlage nach dem Neuaufsetzen.

### Ohne Thomas baubar (Vorschlag)

Nach Teilen. Größe grob: klein = eine Stelle, mittel = mehrere Dateien oder zwei Teile, groß = über
mehrere Teile oder eine Vertragsänderung.

- **Koordinator (`shared/`, Protokoll):** ~~die Entscheidungen vom 24.10. ins Protokoll~~ (am 20.11.
  nachgetragen) · ~~PR #257 prüfen und zusammenführen, A30~~ (am 20.11. zusammengeführt) ·
  P10 bauen, U5 (wenige Zeilen, aber Vertragsänderung; mit Web) · `PairLifetime` auf eine Stunde, A26
  (klein) · Sätze zu P11, P12, P14 und zur Release-Nummer, U9 und U10 (klein) · Fälle für U1 (klein) ·
  `store.ValidDownloadURL`, U8 (klein, mit API) · Zähler für falsche MACs, A13 (mittel, mit API) · Weg
  für `cd-db` auf die Datenbankknoten, S9 (mittel, mit tools, cd-store, ulh) · danach in der Reihenfolge
  von TE: P8 (U6), P9 (U7), P7 (U4), P5 (U9), je groß.
- **Web:** Resttexte übersetzen, S12 · Knopf für `cd.store/refresh`, A25 · Liste nach „Aufnehmen" neu
  abfragen, A7 · Arbeiter des Lastverteilers ins Apache-Protokoll, A8c · Beispiel `calculator`
  entfernen, S2 · ein Fall, der einen Passkey anlegt und sich damit anmeldet, S6 · den Kommentar
  „nothing is ticked" in `users.js` an den Code angleichen (Systemrechte, 20.11.) — alle klein. Meldung
  „mir fehlt ein Teil", A8a (mittel) · Zwischenspeicher für `/assets/`, A28a (mittel) · Terminal mit
  Rohtasten, A17 (mittel bis groß) · Sicherung und Rücksicherung in der Oberfläche, A22 (groß, mit
  `shared/`, API, Controller).
- **API:** eigene Zeile beim Abweisen einer Aktivierung, A1 · Text „Der Beitrittscode ist verbraucht"
  berichtigen, A14 · die Kopplung prüft die MAC vor dem Verbrauch, A13 (nach dem Zähler) — alle klein.
  Vertrauensanker, A29: zuerst der Rückweg für root (E, mittel; vorher `docs/recovery-modus.md`
  lesen), danach anlegen bei Einrichtung und Beitritt und vorrücken beim Auffrischen (B–D, klein) in
  einem Zug.
- **Controller:** `noexec` auf `/data`, A15 · podmans Warnzeilen nicht als stderr der App zählen, U13 ·
  stderr beim `create` behalten, A11 — alle klein.
- **Datenbank:** ein Fall für `OncePeek` mit verbogener Spalte, A19a · `wsrep_dirty_reads=OFF` mit
  Grund in `templates/galera.cnf`, A19 — beide klein.
- **ulh-Zweig `cd-umbenennung`** (den Push macht Thomas): Berichtigung S3a nachziehen ·
  `/var/lib/cd/staged` anlegen, A21 · die HSTS-Zeile nicht doppelt zählen, A8 · `/var/lib/cd` auf
  `0711` und `release.seq` auf `0640`, in allen vier Skripten, U11 · ein Fall für den dbKey aus der
  alten `controller.json`, A23 — alle klein. Unterbefehl `test-key <Datei>`, S5 · ein vorhandenes
  Web-Zertifikat übernehmen, statt eines zu erzeugen, S11 — beide mittel.
- **tools:** Altersprüfung des Digests, A16 · `govulncheck` und `release-gate.sh` Schritte 5–6 gegen
  den Testvektor in die Prüfung, U3 · den veralteten Kommentar in `tools/sicherung.sh:14-15`
  berichtigen, A23 — klein. Zweiter Web-Knoten in `tools/proxmox-sechs*.sh`, S11 — mittel.
- **docs:** WSL-Netz, A27 · Anleitung Abschnitt 1, A28 · Buch zu A8
  und U14 · `vertragsdeckung.md`, U1 · Zeilenangabe in `docs/cd-store-betreiben.md`, S1 ·
  `docs/zweiter-benutzer-schritte.md:21-28` nennt PR 118 als nicht verschmolzen (verschmolzen seit
  24.10., ausgerollt erst mit dem cd-Release) · Anleitung: der dbKey bei einer Neuinstallation über die
  alte `controller.json`, A23 · `docs/proxmox-sechs.md` für den zweiten Web-Knoten, S11 — alle klein.

**So gemessen.** Vier Lesedurchgänge (S, A1–A14, A15–A28a, U) haben jede Zeile am Code nachgesehen und
nichts geändert; über 50 ihrer Belege sind danach einzeln nachgeprüft (`git grep`, `sed -n`, `gh`),
alle stimmten. A29 und A30 hat der Partner „Zweige API" am 20.11. gefunden; beide sind am Code von
`d359b96a` nachgesehen. CirroDesk-Tests wurden nicht gestartet; die Linux-Prüfung auf GitHub ist für `b7a21def`
grün (`gh run view 44636049436`). **Nicht gemessen:** alles an der Anlage (sie fährt noch NGC 0.2.x),
der Inhalt der Release-Archive und ob `store.cirrodesk.org` erreichbar ist.

## Stand am 15.11.2026 (Koordinator)

Die Tabellen unten sind der Stand vom 30.10. Seitdem, alles in `main` oder als PR offen:

| Punkt | Stand |
|---|---|
| S1 | entschieden (A, eigener Webspace); Anleitung PR 214. Offen: `storeUrl`, Schlüssel und ulh-Push (Thomas) |
| S6 | gebaut: Passkey hinzufügen, PR 203 |
| S7 | entschieden (Paket unter `ui/`); Controller-Seite PR 213, Packen PR 211 mit `tools/pack-release.sh`. Offen: ulh `cd-web.sh` (Thomas) |
| S8 | entschieden; Controller fragt das Programm nach seiner Fassung (PR 210); cd-web über `ui/VERSION`. `core.Unattended` bleibt |
| S9 | gebaut: `cd-db backup/restore`, PR 198. Offen: Lauf gegen eine echte MariaDB, `cd-db` in den Bau-Skripten |
| S12 | entschieden: nach dem WhiteSur-Look |
| S14 | war am 31.10. schon behoben (589324b8) |
| A1 | Controller-Hälfte PR 216 |
| A2 | entschieden (Dienst startet ohne Datenbank nicht), Bau beim Controller |
| A3 | entschieden (`E_NOT_SET_UP`); Journal PR 209, Vertrag und Antwort PR 220 |
| A5, A8c | PR 204 |
| A8a | PR 208 |
| A9 | PR 200 |
| A11 | war mit #155 gebaut |
| A13 | `OncePeek` PR 206, Aufruf im Beitritt PR 221 |
| A14 | PR 201 |
| A19a | mit den Riegeln in Go erledigt |
| A24 | entschieden (nur der Kanal); README stimmte schon, die API baut um |
| A25 | `cd.store/refresh`, Zweig `shared-store-refresh` |
| E32 | PR 218 |
| U2 | PR 217 |

Entscheidungen dazu: Entscheidungsprotokoll im Entwurf, Einträge vom 15.11.2026.

**Die Frage:** CirroDesk läuft. Acht Maschinen, zwei Apps, drei Datenbankknoten, Paketfilter, 95
Punkte im Entscheidungsbuch, drei veröffentlichte Fassungen. Trotzdem fehlt eine Antwort auf:
**was hält einen Fremden auf?**

**Woher das kommt.** Gesammelt wurden vier Quellen, dann gezählt:

| Quelle | Stellen |
|---|---:|
| `docs/thomas-entscheidet.md` — 32 Fragen + 3 Messungen | **35** |
| `docs/bis-zur-veroeffentlichung.md` — H1–H10 + H4a, R1–R17, B1–B8 | **36** |
| `docs/messungen-m1-m3.md` — offene Lücken | **3** |
| `docs/vertraege-v1.2.md`, Punkte 63–95 — „zu bauen" / „offen" / „nicht gemessen" | **24** |
| Meldungen anderer Stränge, alle am 30.10.2026 gemessen (A8a–A8c, A19a, A28a, S14, S15, U16–U18) | **10** |
| **gefunden, mit Doppelungen** | **108** |

Nach Abzug der Doppelungen (dieselbe Sache steht oft an drei Stellen) bleiben **64 eigene
Einträge**: **14 sperren**, **32 halten auf**, **18 stören nur uns**.

**Was sich seit dem 18.10.2026 geschlossen hat** — am 30.10.2026 selbst nachgesehen, nicht
übernommen:

| Alt | Heute |
|---|---|
| H1 Repo ist privat | **zu.** `gh repo view` sagt `PUBLIC`. |
| H2 kein Release | **zu.** Drei: 0.2.0, 0.2.1, 0.2.2 (`gh release list`). |
| H3 kein `cd-*`-Skript auf ulh-`main` | **zu.** Alle fünf liegen dort, und `catalog.yaml` kennt CirroDesk. |
| H7 `Updater: nil` | **zu.** `run.go:667` verdrahtet den Updater. |
| H8 eine Installation hat einen Benutzer | **zu.** `users.js:783` schreibt in `next.users` (Punkt 73). |
| H9 vier Behebungen auf unverbundenen Zweigen | **zu** (Punkt 63 ff.). |

Das ist der halbe Weg. Was bleibt, steht unten.

---

## 1. Sperrt — ohne das kann ein Fremder CirroDesk nicht benutzen

| # | Worum | Wo gemessen | Was es braucht |
|---|---|---|---|
| **S1** | **Es gibt keinen Laden.** `CD_STORE_KEY_DEFAULT="REPLACE-THIS-LINE-WITH-THE-CD-STORE-KEY"` steht am 30.10.2026 unverändert auf ulh-`main` (`cd-api.sh:97`). Jede Installation muss ihren eigenen Store nennen — es gibt keine Apps von CirroDesk. | Punkt 56, 57 · Frage 4 | **Entscheidung** (Thomas), danach bauen |
| **S2** | **Zwei Apps, und beide sind Beispiele.** Im Repo liegen `calculator` und `terminal`. Auf der Anlage läuft als zweite eine **Uhr**. CirroDesk verspricht einen Schreibtisch mit Apps in Containern. | Punkt 95 · B3 | bauen |
| **S3** | **Der Release-Schlüssel ist eine Datei auf einer Testmaschine.** Der öffentliche Schlüssel in den vier Skripten ist der mit der Kennung `pN6Z6a9NR0aG6aEJIJ5EHg` — der dateibasierte, nicht der vom Stick. Drei veröffentlichte Fassungen sind damit unterschrieben. Wer auf dieser einen Maschine root ist, unterschreibt CirroDesk für alle. | Punkt 57 · H4 · Frage 2/3 | **Entscheidung** (Thomas) |
| **S3a** | **Der Kommentar darüber sagt das Gegenteil.** „The placeholder below is not a key, so every install stops at the check" — darunter steht ein echter, gültiger Schlüssel. Es stoppt nichts, und das Repo ist jetzt öffentlich. | H4a, am 30.10. auf ulh-`main` nachgesehen | drei Zeilen |
| **S4** | **Punkt 19 ist nicht gebaut.** `shared/sign/sign.go:112` unterschreibt die rohe Nachricht, nicht einen Digest. Darum **kann** der Stick nicht unterschreiben, selbst wenn Thomas sich für ihn entscheidet. Änderung in `shared/` — nur im v1.3-Schnitt. | Punkt 19 (gilt) | bauen, nach P10 |
| **S5** | **Ein Fremder kann die Kette nicht mit eigenem Schlüssel prüfen.** `CD_RELEASE_KEY="…"` ist eine nackte Zuweisung, anders als alles daneben. Nur mit `sed` in vier Skripten zu ändern — und wer die Skripte verbiegt, prüft nicht mehr die Skripte. | Punkt 62, Befund 2 · Frage 6 | bauen |
| **S6** | **„Mit Passkey anmelden" kann nicht gehen.** `credentials.create` hat auf `main` **null** Treffer in `apps/web/public/` (am 30.10. gezählt). Die Oberfläche empfiehlt Passkeys selbst. 22 Vertragsposten leben nur im Prüfstand. | R2 | bauen |
| **S7** | **Ein `cd-web`-Update kann nicht gehen.** Die Skripte bauen Namen im Wurzelverzeichnis, der Controller packt nur `ui/` aus, `store.WalkUI` weist das Wurzel-tar ab. Ein Fremder installiert und aktualisiert die Oberfläche nie. | P3 · Punkt 56 (als falsch gemessen) · Frage 7 | **Entscheidung**, danach bauen |
| **S8** | **Die Selbstaktualisierung endet am ersten Knoten.** Vier Läufe in Folge `cd-api 0.2.2 db-1 E_INTERNAL`. Ursache: ein unbeaufsichtigter Lauf darf kein CirroDesk-Teil einsetzen — die stehende Zustimmung ist gebaut und wirkungslos. | Punkt 82 | **Entscheidung** (a oder b), danach bauen |
| **S9** | **Benutzerdaten werden nicht gesichert.** Zwei Stellen im Code schicken den Admin an `cd-db backup`. **Das Programm existiert nicht** — `apps/server-db/` hat kein `main.go`, auf keiner Maschine liegt ein `cd-db`. Gesichert wird nur, was die Anlage ohnehin wiederbekäme. | Punkt 81 | bauen |
| **S10** | **Für `.lan` stellt keine Zertifizierungsstelle aus.** Alles seit Punkt 58 ist mit selbst unterschriebenem Zertifikat gemessen, in einem Browser, der es für den Lauf annimmt. Die Setup-Seite weigert sich über `http://`. Was ein Fremder mit `letsencrypt` erlebt, weiß niemand. | Frage 32 · R10 | **Messung** auf einer Maschine mit echtem Namen |
| **S11** | **Die Oberfläche liegt auf einer Maschine.** Die Rolle `web` hat nur VM 301 (`cd-web-api-1`). Fällt sie, ist CirroDesk weg — auch wenn die anderen fünf laufen. | `docs/proxmox-sechs.md:33` | **Entscheidung** + bauen |
| **S12** | **Die Oberfläche ist deutsch.** Die fünf Sprachdateien tragen je rund 21 Schlüssel, alle aus Anmeldung und Einrichtung; rund 233 Zeichenketten stehen als deutscher Text im Code. `lang.js` nennt fünf Sprachen und `FALLBACK = "en"` — ein englischer Nutzer bekommt trotzdem Deutsch. Die README ist englisch. | B1, Zählung am 30.10. bestätigt | bauen |
| **S13** | **Eine Lizenz mit Ausstellungszeit in der Zukunft sperrt jede spätere aus** — dauerhaft, und der Verwalter liest „gültig". Die Zeile liegt in eingefrorenem `shared/store/catalog.go:321`. | R1 (S1) · Punkt 63 | **Entscheidung** P10 zuerst |
| **S14** | **Die erste Anmeldung sagt „Anmeldung fehlgeschlagen" — bei jedem.** Die Oberfläche baut ihre Vertrauensmaske aus der **ältesten** Fassung der Liste; dort steht nur api-1. Antwortet api-2, findet `verifyAPI` keinen Aussteller, wirft `session: malformed certificate` ohne Code, und die Oberfläche zeichnet „Passwort falsch". Beleg: acht Fassungen aus `cd_blob`, Lastverteiler-Parität 3 + 5 = 8. | am 30.10.2026 von einem anderen Strang gemessen | bauen (ein Strang entwirft die Behebung) |
| **S15** | **`cd-ein` hat keine Vertrauensliste** und ist damit unbenutzbar: 302 Klagen „state: no trust list yet" in sieben Tagen, `login/finish` antwortet dort jedem `E_UNREACHABLE`. Auf dieser Maschine kann sich niemand anmelden, nie. | am 30.10.2026 von einem anderen Strang gemessen | bauen (niemand sitzt daran) |

**Das sind 14 Sachen** (S3a gehört zu S3).

---

## 2. Hält auf — es geht, kostet ihn aber eine Stunde oder einen Befund, den wir kennen

### Er sieht nicht, was los ist

| # | Worum | Wo | Was es braucht |
|---|---|---|---|
| **A1** | `E_VERIFY` beim Aktivieren ist nicht erklärt. Weder API noch Controller schreibt eine Zeile über die Abweisung. | R5 | messen |
| **A2** | Ist die Datenbank des Controllers weg, kommt der Dienst `active` hoch und hat einfach keine Apps. Bewusst so gelassen. | R14 | bauen |
| **A3** | Eine migrierte, nicht eingerichtete Anlage sagt bei **jeder** Anmeldung „die Datenbank konnte nicht erreicht werden" — über eine Datenbank, die einwandfrei antwortet. 12 288 solcher Zeilen in 3,4 s gemessen. | B7, hängt an P9 | **Entscheidung** |
| **A4** | Ein fehlendes Mitglied des Lastverteilers wird dem Benutzer als `HTTP 500` zugestellt, und nichts schreibt es auf. Warum api-2 sechs `500` gab und api-1 keine: offen. | Punkt 90, 91, 92 | messen |
| **A5** | Die Anlage fragt stündlich nach ihrem Laden, bekommt keine Antwort und sagt es niemandem. | Punkt 79 | bauen |
| **A6** | Eine Kanalnummer gilt als belegt, nachdem die API die Freigabe schon gelesen hat — das nächste `OPEN` darauf verschwindet lautlos. | Punkt 86 | bauen |
| **A7** | Nach „Aufnehmen" zeigt die Liste den Server weiter, der Anker bleibt bei `seq: 1`. Ob ausbleibende Auffrischung oder halber Vorgang: **nicht gemessen**. | B6 · Punkt 62 | messen, dann bauen |
| **A8** | Die fünfte Schutzeinstellung der Oberfläche ist nicht gemessen — die Oberfläche sagt über sich selbst, dass sie eine nicht kennt. | B8 · Punkt 56 | messen |
| **A8a** | **Ein Teil kann wegbrechen, ohne dass es jemand sieht.** Controller auf svc-1 aus: alle App-Container weg — die Anlage meldete trotzdem 40 von 40 guten Anmeldungen. CirroDesk hat keine Stelle, die sagt „mir fehlt ein Teil". | am 30.10.2026 von einem anderen Strang gemessen | bauen |
| **A8b** | **CirroDesk startet ohne eine Klage, wenn ein Spaltentyp vom Erwarteten abweicht** — und liest danach eine falsche Reihenfolge. Gemessen an `cd_blob`, auf SQLite und auf MariaDB. | am 30.10.2026 von einem anderen Strang gemessen | bauen |
| **A8c** | **Kein Protokoll je Anfrage.** Weder api-1 noch api-2 schreibt eine Zeile für eine einzelne Anfrage (33 bzw. 75 Journalzeilen, alles Start, Tunnel, Runden), und das Protokollformat des Stellvertreters trägt den Namen des Lastverteiler-Arbeiters nicht. Bei einem Fehler über zwei Knoten ist **nicht feststellbar, welcher geantwortet hat**. Hat heute eine Ursachensuche fast zum Stillstand gebracht. | am 30.10.2026 von einem anderen Strang gemessen | bauen (niemand sitzt daran) |

### Riegel, die gebaut sind und nicht greifen

| # | Worum | Wo | Was es braucht |
|---|---|---|---|
| **A9** | `E_LICENSE` verlässt das Controller-Paket nicht. Ein App-Kanal läuft auch für eine App mit abgelaufener Lizenz. | R6 | bauen |
| **A10** | `--pids-limit 512` und `--memory 256m` liegen **nicht an** — gemessen im Verhalten: 600 Aufgaben über einer Decke von 512, keine schlug fehl. Ursache: kein App-Container hat eine eigene cgroup (`Delegate=no` auf allen drei gemessenen Knoten). | Punkt 72 (Posten 1) · Punkt 95 | **Entscheidung** (Delegate oder linger), dann bauen |
| **A11** | Der Controller bemerkt nicht, dass podman einen Schalter verwirft. Ein still verworfener Schalter ist schlimmer als ein fehlender: der Prüffall bleibt grün. | Punkt 72 (Posten 2) | bauen |
| **A12** | `--read-only` lässt vier beschreibbare Ordner offen (`/tmp`, `/run`, `/var/tmp` je 3,9 GiB, `/dev/shm`). Zusammen mit `memory.max = max` ist das ein Weg, den Speicher des Wirts zu füllen, ohne eine Grenze zu verletzen, die irgendwo steht. | Punkt 95 | **Entscheidung** (cgroup oder Größe der tmpfs) |
| **A13** | Der Einmal-Code wird vor der MAC-Prüfung verbraucht: wer die Adresse kennt, verbrennt jeden wartenden Beitrittscode. **Blockiert** — keine Methode in `shared/dbapi` liest einen Einmal-Wert, ohne ihn zu verbrauchen. | Punkt 26 · Frage 23 | **Entscheidung** P10, dann bauen |
| **A14** | Eine zweite Beitrittsanfrage für denselben Namen überschreibt die erste, und der Admin erfährt nichts davon. | Punkt 27 · Frage 24 | bauen |
| **A15** | `noexec` auf `/data` fehlt: eine App darf dort abgelegte Skripte ausführen. Verhaltensänderung für jede Anlage, die das heute tut. | Punkt 51 · Frage 25 | **Entscheidung** |
| **A16** | Das Terminal-Abbild hängt an `debian:13-slim`, nicht an einem Digest — wer den Tag beherrscht, beherrscht einen Container mit `needs:["root"]`. Und: **wer hebt den Digest an?** | Punkt 39 · Frage 26 | **Entscheidung** |
| **A17** | Terminal: Zeilenfeld statt Rohtasten — ein Admin tippt irgendwann sein `sudo`-Passwort in ein Feld, das es anzeigt. | Punkt 41 · Frage 27 | bauen |
| **A18** | Auf db-3 steht die Protokollverschlüsselung weiter auf `OFF`. | Punkt 93 | bauen |
| **A19** | Bei verlorener Mehrheit ist auch das **Lesen** zu (`ERROR 1047` beim `SELECT`). Ob `wsrep_dirty_reads` an soll: offen — veraltete Daten gegen gar keine. | Punkt 92 | **Entscheidung** |
| **A19a** | **Ein abgelaufener Einmalwert wird auf SQLite angenommen** und gibt sein Geheimnis heraus, wenn der Spaltentyp abweicht — der Riegel steht in SQL und kippt dort um. Gehört zu A8b und zu A13. | am 30.10.2026 von einem anderen Strang gemessen | bauen (ein Strang baut zwei Riegel in Go) |

### Die Anlage von Hand nachbessern

| # | Worum | Wo | Was es braucht |
|---|---|---|---|
| **A20** | `ReadWritePaths` nennt `/etc/cd` nicht (`cd-api.sh:1065` auf ulh-`main`, am 30.10. nachgesehen). Die API kann den Vertrauensanker nicht hochziehen — die Vertrauensliste kann nicht wachsen. | R9 · Punkt 62 · Frage 5 | zwei Zeilen; Push nur durch Thomas |
| **A21** | `/var/lib/cd/staged` legt kein Skript an. Wer ohne Release-Adresse installiert, legt den Ordner selbst. | Punkt 62, Befund 3 | eine Zeile |
| **A22** | Eine Sicherung geht nur über die Befehlszeile, eine Rücksicherung gar nicht. „backup" kommt in `apps/web/public/` **nirgends** vor (am 30.10. gegengeprüft). Das ist das Erste, was ein DSM-Nutzer sucht. | B2 | bauen |
| **A23** | Der Weg zurück geht — er bleibt an einem Systembenutzer hängen, den keine Sicherung kennt. | Punkt 87 | bauen |
| **A24** | Eine fehlgeschlagene Einrichtung reißt eine fremde, laufende App aus der Leitung. Die Trennung, die ein Container leistet, endet am gemeinsamen Tunnel. | Punkt 77 | bauen |
| **A25** | Eine frische Anlage hat eine Stunde lang keinen Laden; der Knopf „Jetzt nachsehen" fehlt. | Punkt 66 · Frage 29 | bauen |
| **A26** | Der Kopplungscode gilt unbefristet, und es gibt keinen sichtbaren Weg, einen neuen auszugeben. | Frage 18 (P6) | bauen |
| **A27** | Zwei CirroDesk-Anlagen können auf einem WSL-Rechner nicht nebeneinander laufen (alle Instanzen teilen ein Netz). Fehlt nur in der Anleitung — und genau dort probiert ein Fremder CirroDesk zuerst. | R8 · Punkt 62 | ein Absatz |
| **A28** | `docs/installation-kleines-system.md` nennt als Erstes „zwei Entscheidungen von Thomas" samt Selberbauen und Selberunterschreiben. Mit drei veröffentlichten Fassungen ist die Anleitung an dieser Stelle überholt. | eigener Vergleich 30.10. | schreiben |
| **A28a** | **Kein Zwischenspeicher für die Rechendateien.** Thomas' Browser holte in einer Woche `argon2.js` 55-mal und `_md.js`/`_u64.js`/`utils.js` je 83-mal: die Anmeldung lädt ihr Rechenwerk bei jedem Versuch neu. Kostet Zeit und Datenmenge — und deshalb misst die Frist auf die Herleitung heute Laden **plus** Rechnen. | am 30.10.2026 von einem anderen Strang gemessen | bauen (niemand sitzt daran) |

**Das sind 32 Sachen.**

---

## 3. Stört uns — technische Schuld, die ein Fremder nie sieht

| # | Worum | Wo |
|---|---|---|
| **U1** | **Elf von siebzehn ungemessenen Vertragsposten sind Sicherheitsriegel.** Das Schwerste ist ein einziges `if` (`trust.go:489`): `MaxNodes`, `MaxStores`, `MaxAuto` haben **keinen** Fall, ebenso `MaxKeysPerUser`, `MaxRoot`, `MaxEntries`. `session.go:455` indiziert ein Feld fester Länge aus einer Zahl, die aus der verteilten Vertrauensliste kommt. | R3 · `vertragsdeckung.md` |
| **U2** | Vier Prüffälle in Ordnung bringen: einer lässt einen Systembenutzer auf der Maschine zurück, einer startet den echten Controller und hängt 10 Minuten, E15 maß das **falsche** Dateisystem. | R7 |
| **U3** | `tools/release-gate.sh` Schritte 4–6 sind nie ausgeführt; `govulncheck` nie auf echtem Debian; `TestReleaseScript` nie mit echtem `jq`. Das Tor vor dem ersten Release ist selbst ungemessen. | R12 |
| **U4** | Der Weg der Migrationen ist nie gelaufen. Dazu verlangt `cd-api migrate` eine ganze `api.json`, die ein reiner db-Knoten nicht hat. | R13 · P7 · Frage 19 |
| **U5** | **P10 ist das Tor:** darf ein Vertrag von `shared/` überhaupt etwas dazubekommen? Ohne P10 bleibt jede Ergänzung für immer ein Bruch — S4, S13, U6, U7 und A13 hängen daran. | Frage 11 · Punkt 54 |
| **U6** | P8 — eigener Schließgrund für die Leerlaufgrenze. Ein Leerlauf bleibt von einem Absturz nicht zu unterscheiden. | Frage 12 · Punkt 35 |
| **U7** | P9 — eigener Code `E_BUSY`. Heute liest der Benutzer bei drei verschiedenen Lagen immer „Dienst nicht erreichbar". | Frage 13 |
| **U8** | P1 — `store.ValidDownloadURL` wird nicht ausgeführt; Pfad und Query einer Download-Adresse prüft dauerhaft niemand. | Frage 14 · Punkt 25 |
| **U9** | P11, P12, P5, P14, P15 — vier Sätze in den Vertrag und ein Verweisfeld in `dbapi.App` (sonst bleibt ein Abbild ohne Verweis für immer liegen und zählt als Benutzerdaten). | Fragen 15–17, 21, 22 |
| **U10** | Welche der fünf Nummern ist die Fassung eines Releases? Heute gibt es fünf Programmnummern und keine Release-Nummer. | Frage 31 (D4) |
| **U11** | `/var/lib/cd` ist `0755` und von jedem App-Benutzer auflistbar, `release.seq` ist `0644`. Kein Loch, aber die App erfährt den Aufbau des Servers und die laufende Release-Nummer. | Punkt 95 |
| **U12** | Der Kommentar an `--read-only` („the only place it may write") ist falsch. Genau diese Sorte Satz wird sonst als Zusicherung weitergelesen. | Punkt 95 |
| **U13** | Nicht geklärt: die 477 Byte stderr, die das Protokoll einer App zuschreibt, die sie nicht geschrieben hat. | Punkt 78 |
| **U14** | Nicht geklärt: warum ein Prüffall auf einem GitHub-Runner häufiger flattert als auf dem eigenen Rechner. | Punkt 85 |
| **U15** | `docs/STAND.md` ist vom **10.10.2026** und beschreibt eine Lage, die es nicht mehr gibt („nichts davon ist je gelaufen"). Wer es zuerst liest, liest 20 Tage Rückstand. | eigener Vergleich 30.10. |
| **U16** | `web-api-1` steht in der Vertrauensliste als `controller` statt als `web`. | am 30.10.2026 von einem anderen Strang gemessen |
| **U17** | Die Einheit des Controllers verlangt `RuntimeDirectoryMode=0700`, danach steht der Ordner auf 711 — erklärt (der Controller setzt ihn selbst), heißt aber: **aus einem Dateimodus lässt sich nicht auf die aufgespielte Fassung schließen**. | am 30.10.2026 von einem anderen Strang gemessen |
| **U18** | **Die Oberfläche prüft erst, mit wem sie spricht, nachdem sie den Anmeldebeweis geschickt hat.** Der Kettenpfad für die Vertrauensliste verlangt eine Sitzung (`login/trust.go:34` über `h.Live`), also läuft `verifyAPI` erst nach `loginFinish`. **Kein Passwort geht hinaus** (berichtigt am 20.11.2026; hier stand „Das ist kein Leck", hinaus geht aber ein Prüfwert zum Offline-Raten, siehe U19 im Stand vom 20.11.): das Passwort verlässt den Browser nie — `contracts/proof.js` leitet im Worker einen Schlüssel ab und schickt eine Unterschrift über die Bytes der Client-Bescheinigung, an Nonce und Zweck gebunden; ein abgefangener Beweis gilt für diese eine Bescheinigung und diesen einen Nonce. Die Argon2-Parameter der ungeprüften Gegenstelle hält `proof.validateKDF` gegen den Vertrag, bevor abgeleitet wird. Bleibt eine **Frage an den Entwurf**: ist „erst beweisen, dann prüfen, wem" so gewollt? | am 30.10.2026 von einem anderen Strang gemessen |

**Das sind 18 Sachen.**

---

## 4. Nie gemessen — die blinden Flecken

Zehn Tage, dieselben Leute, dieselbe Hardware. Das Folgende ist **nicht** offen im Sinne von
„noch nicht gebaut" — es ist nie angesehen worden. Keine Zahl, keine Vermutung.

- **Ein Fremder.** Niemand außer Thomas und den Sitzungen hat CirroDesk je installiert. Jede
  Anleitung ist von denen geprüft, die wussten, was gemeint war.
- **Mehrere Benutzer gleichzeitig.** Ein zweiter Mensch ist seit Punkt 73 anlegbar. Dass ein an
  api-1 angelegter Benutzer sich an api-2 anmelden kann, steht dort ausdrücklich als **nicht
  gemessen**. Zwei Menschen gleichzeitig am Schreibtisch: nie.
- **Datenmengen.** Die echte Anlage hat **einen** Benutzer mit **einem** Schlüssel, **null**
  Stores und zwei Apps. Die Vertragsgrenzen liegen drei Größenordnungen darüber (U1). Eine
  große Datei, ein voller App-Ordner, ein Katalog mit hundert Einträgen: nie.
- **Lange Laufzeit.** Die verteilte Anlage läuft seit dem 23.10.2026. Kein Dauerlauf, keine
  Messung des Speicherverbrauchs über Tage, kein Wachstum von Protokoll oder Platte über Zeit.
- **Ein Neustart der ganzen Anlage.** Gemessen sind Teilausfälle: eine Maschine aus, ein Dienst
  gestoppt, zwei von drei Datenbankknoten weg. **Alle sechs gleichzeitig kalt hochfahren** —
  die Lage, in der Galera über `gvwstate.dat` entscheidet, ob es von selbst wiederkommt — ist
  nie gefahren.
- **Eine volle Platte.** `ErrDisk` ist gebaut und im Ernstfall nie gelaufen. Was ein Verwalter
  sieht, wenn `/var/lib/cd` voll ist, weiß niemand.
- **Ein Upgrade von Fassung zu Fassung.** Es gibt 0.2.0, 0.2.1 und 0.2.2. Dass eine laufende
  Anlage von einer auf die nächste kommt, ist nie durchgelaufen — die Runde endet am ersten
  Knoten (S8).
- **Eine zweite echte App im Repo.** Auf der Anlage läuft eine Uhr. Was eine *andere* App
  braucht, ist nicht gemessen, weil es keine gibt; `cd/portversuch` startet `sleep infinity`.
- **MAC-Fehlversuche.** CirroDesk zeichnet sie **nirgends** auf. „Null Fehlversuche" heißt „nichts
  gesehen", nicht „nichts passiert". Die Schwelle 3 in Frage 23 steht darum unter Vorbehalt.
- **Ein Knoten mit `Delegate=yes`.** Ob `PIDsLimit = 512` im Betrieb trägt, ist erst dort
  messbar. Folge laut Punkt 72: 512 reißen bei rund 53 Terminal-Sitzungen — unter den 64, die
  ein Browser öffnen darf.
- **Andere Hardware, andere Distribution.** Alles läuft auf Debian 13 auf einem Proxmox-Wirt.
  Ein anderer Wirt, ein Blech ohne Virtualisierung, ein anderes podman mit anderer
  `containers.conf` (dort ist der Prozessdeckel eine andere Zahl): nie.
- **Der Weg über ein echtes, öffentliches Zertifikat.** Siehe S10. Es ist der erste Schirm,
  den ein Fremder sieht.
- **Die Einzel-VM 208 ist absichtlich abgeräumt.** Die Messungen der Punkte 72 und 95, die auf
  ihr entstanden, sind auf dieser Maschine **nicht wiederholbar**. Wer sie nachfahren will,
  braucht eine neue Maschine.

---

## 5. Was nur Thomas entscheiden kann

Hier steht nichts Neues — nur, welche der Zeilen oben keinem Agenten gehören.

- **Der Release-Schlüssel** (S3): Stick oder Datei. Wird es der Stick, kommt S4 dazu, und das
  ist eine Änderung in `shared/`.
- **Der Laden** (S1): eigener Store-Schlüssel oder ein CirroDesk-Store, und wer ihn betreibt.
- **Ein Push nach ulh-`main`** (A20): erreicht per Auto-Update sofort alle ulh-Nutzer.
- **P10** (U5): das Tor vor jeder Vertragsergänzung — und damit vor S4, S13, U6, U7 und A13.
- **Verhaltensänderungen für fremde Anlagen:** `noexec` auf `/data` (A15), Digest statt Tag und
  wer ihn anhebt (A16), `wsrep_dirty_reads` (A19), die stehende Zustimmung (S8).
- **Ein öffentlicher Name** für die Messung aus S10.

---

## 6. Vermutet, nicht geprüft

- **Die Gruppen sind ein Urteil**, keine Messung. „Sperrt" heißt: ich sehe keinen Weg, wie ein
  Fremder CirroDesk damit sinnvoll benutzt. Wer anders urteilt, verschiebt eine Zeile.
- **Keine Zahl in Stunden oder Tagen.** Die Spalte „Was es braucht" sagt nur: bauen, messen
  oder entscheiden. Schätzungen wären erfunden.
- **Zehn Einträge habe ich nicht selbst gemessen** (A8a, A8b, A8c, A19a, A28a, S14, S15,
  U16, U17, U18). Sie kommen als Meldungen anderer Stränge vom 30.10.2026, übernommen und
  nicht nachgeprüft.
- **Eine „Container-Verdoppelung" wurde gemeldet, ohne Einzelheiten.** Sie steht hier
  darum nicht als eigener Eintrag.
- **Die 108 enthalten Doppelungen**, und die Zahl der eigenen Einträge (64) ist von Hand
  zusammengeführt. Wer anders schneidet, kommt auf eine andere Zahl.
- **Die Übernahmen aus `bis-zur-veroeffentlichung.md` sind vom 18.10.2026.** Was ich am
  30.10. selbst nachgesehen habe, steht in der Quellenspalte mit Datum; der Rest ist
  übernommen und kann seitdem gefallen sein — so wie H1, H2, H3, H7 und H8 oben.
- **Die Zählung der Sprachschlüssel** ist am 30.10. über die fünf Dateien gezählt; die 233
  deutschen Zeichenketten sind eine Musterzählung vom 18.10., kein Abgleich.
- **Den Code hinter den meisten Einträgen der Gruppe 3 habe ich nicht angesehen.** Sie stehen
  dort, weil ihre Quelle sie so hinterlässt.
