# Verträge

Hier stehen die Schnittstellen zwischen Webinterface, API, Controller und Datenbank. Sie gehören
dem Koordinator. Wer einen Vertrag ändern will, fragt ihn; alle vier Teile erfahren jede Änderung
sofort. Dieses Verzeichnis steht unter MIT (siehe `LICENSE`), CirroDesk selbst unter AGPL-3.0.

Noch kein Vertrag ist die Wiederherstellung (Codes, Zurücksetzen durch einen Admin, Notfallbefehl):
Sie kommt als Vertragsänderung nach der Freigabe der Verträge und vor den Plänen 1 bis 4.

| Vertrag | Inhalt | Pakete | Testdaten |
|---|---|---|---|
| Grundlagen | Kodierung und signierte Umschläge, für alle Verträge | `enc`, `sign` | `sign.json`, `json.json` |
| V1 | Webinterface ↔ API | `session`, `wire`, `noisep`, `proof`, `task`, `core` | `session.json`, `wire.json`, `noise.json`, `proof.json`, `proof_kdf.json`, `task.json`, `core.json`, `uiproof.json` |
| V2 | API ↔ Controller | `tunnel`, `session`, `wire`, `noisep`, `task`, `core` | `tunnel.json`, `wire.json`, `noise.json`, `task.json`, `core.json` |
| V3 | Controller ↔ Dienst im Container | `service` | `service/echo.sh` |
| V4 | API und Controller ↔ Datenbank | `dbapi`, `dbapi/memstore`, `dbapi/dbtest` | – (Konformitätstests) |
| V5 | App-Paket, Katalog, Lizenz, Updates | `store` | `store.json`, `pack.json`, `ui.json`, `packui.json`, `release/` |
| V6 | Konfiguration, Pfade, ulh | `config`, `ulh.md` | `config/*.json`, `release/`, `tls/`, `url.json`, `ulh/` |
| V7 | Vertrauensliste, Ende zu Ende | `trust`, `trust/trusttest`, `noisep`, `proof` | `trust.json`, `noise.json`, `url.json` |
| V8 | Format der Sicherung (A22): Dateien `.cdb`, Inhaltsliste `inhalt.json`, Kern-App `cd.backup` | `backup`, `core` | `backup.json`, `core-backup.json` |

## Regeln

- **Signaturen decken immer die genauen Bytes** eines Dokuments ab (`sign.Envelope`, `trust.Signed`).
  Nie neu erzeugtes JSON prüfen, sondern die empfangene Nutzlast. Erst die Unterschrift prüfen,
  dann die Nutzlast lesen; bei der Vertrauensliste erst den Hash des Ankers bzw. den Beweis der
  neuen Fassung (`trust.Open`, `trust.Advance`).
- **Umschläge von außen** liest `sign.ParseEnvelope` (Lizenzen, Kataloge, Releases), einzelne
  Fassungen der Vertrauensliste `trust.ParseSigned` und ganze Ketten `session.ParseTrustChain`.
  `store.VerifyCatalog`, `store.VerifyLicense`, `store.VerifyRelease`, `trust.Open` und
  `trust.Advance` erwarten so gelesene Werte; steckt ein Umschlag in einem größeren Dokument (im
  Kopf einer Übertragung, `core.ReadTransfer`, oder in einem UI-Beweis, `core.ParseUIProof`),
  prüft dessen Parser seine Form (`sign.Envelope.Validate`).
- **Jede Signatur hat einen Zweck** (`sign.Purpose…`). Eine Unterschrift für eine Sache gilt nie für
  eine andere.
- **Jede Eingabe von außen** läuft durch die `Parse…`- oder `Verify…`-Funktion des Vertrags, nie
  direkt durch `json.Unmarshal` (im Browser nie direkt durch `JSON.parse`). JSON ist dabei immer
  strikt, siehe „Striktes JSON“.
- **Grenzen gelten immer**, auch wenn die Gegenstelle zu CirroDesk gehört. Jede Grenze aus den Go-Paketen
  (`Max…`, `Min…`, die Budgets und die Regeln in `Validate`) setzt das JavaScript des Webinterface
  genauso durch, auch die, für die es keine eigenen Testdaten gibt (etwa `trust.MaxAuto`,
  `trust.MaxOrigins`, `trust.MaxRoot`, die Grenzen für Passkey-Beweise `proof.MaxPublic`,
  `proof.MaxSig`, `proof.MaxRSABits`, `proof.MaxAuthData`, `proof.MaxClientData`, `proof.MaxRPID`). Dazu gehören
  die Regeln der Vertrauensliste (`trust.List.Validate`): Keine Rolle ist zugleich `passkeyOnly` und
  `passwordToo`; wer in einer Rolle mit `passkeyOnly` ist, hat keinen Passwortschlüssel, und wer in
  einer Rolle mit `passwordToo` ist, hat einen Passkey und einen Passwortschlüssel. Einzeilige
  Texte für Menschen (Namen, Titel, Meldungen, auch `message` eines CLOSE) prüft `wire.ValidText`
  (`store.ValidText` ist dieselbe Regel): 1 Byte bis zur Grenze des Feldes, druckbares UTF-8, ohne
  Steuerzeichen und Zeilenumbrüche. Beschreibungen und Hinweise (`description`, `notes`) sind
  gültiges UTF-8 bis zu ihrer Grenze; die Shell zeigt alles nur als Text.
- **Druckbar** heißt, was die Unicode-Tabellen von Go sagen (Unicode 17.0 mit Go 1.27):
  Buchstaben, kombinierende Zeichen, Zahlzeichen, Satzzeichen, Symbole und das Leerzeichen U+0020.
  In JavaScript muss jeder Codepunkt (nicht jede UTF-16-Einheit) auf
  `/^[\p{L}\p{M}\p{N}\p{P}\p{S} ]$/u` passen, und die Länge zählt UTF-8-Bytes. Einen Codepunkt,
  den die Tabellen des Prüfers nicht kennen, zählt er als nicht druckbar; U+FDD0 ist nie druckbar.
  Ein Prüfer mit älteren Tabellen lehnt also manchen Text ab, den Go annimmt: Wer Texte schreibt,
  die andere prüfen, nimmt nur lange zugewiesene Zeichen. Neue Unicode-Tabellen in Go sind eine
  Vertragsänderung (`TestValidText` in `shared/wire` hält sie an).
- **Selbst rechnen:** Prüfsummen, Manifeste, UI-Prüfsummen und Fingerabdrücke, die die Shell selbst
  ausrechnen kann, nimmt sie nie aus Antworten der API, wenn sie sie unterschreibt oder den Admin
  vergleichen lässt: Prüfsumme, Manifest und UI-Prüfsumme (`store.PackageUI`) eines Pakets, das sie
  hochlädt (`core.UploadResult` dient nur dem Abgleich), die Fingerabdrücke wartender Controller
  (`tunnel.Fingerprint` ihres Schlüssels) und API-Server (`tunnel.JoinFingerprint`). Ein Paket liest
  sie dafür wie `store.Walk`, also in jeder Form, die Go `archive/tar` liest, auch mit PAX-Köpfen
  und langen GNU-Namen; `packui.json` zeigt nur die USTAR-Pakete von `cd-store pack`. Was sie nicht
  lesen kann, lehnt sie ab. Rechnet sie anders als Go, scheitert nur die Aktivierung: Eine
  UI-Prüfsumme, die nicht zum Paket passt, lehnt der Controller ab (`E_VERIFY`). Außerdem:
  - `sha256` eines Updates per Klick darf aus der Zeile von `cd.store/updates` kommen: Der
    Controller installiert nur eine Datei, die zur unterschriebenen Aufgabe und zum signierten
    Release oder Katalogeintrag passt; ein falscher Wert lässt das Update also nur scheitern.
  - Die Werte eines neuen API-Servers kommen aus `core.PendingAPI`: Der Admin vergleicht
    `tunnel.JoinFingerprint`, den die Shell über genau diese Werte rechnet, mit der Ausgabe von ulh.
    Seine Adresse ist eine Tunnel-Adresse nach `trust.ValidTunnelURL` (sonst lehnt
    `trust.List.Validate` die Fassung ab); die Shell zeigt sie Zeichen für Zeichen.
  - Schlüssel für Dauerfreigaben kommen nie von der API: Store-Schlüssel aus der geprüften
    Vertrauensliste der Shell, der Release-Schlüssel aus Fassung 1 (dem per MAC geprüften Angebot
    der Ersteinrichtung) oder aus den bestehenden Dauerfreigaben. `key` in `core.UpdateInfo` dient
    nur Anzeige und Abgleich.
- **TLS intern:** Jede TLS-Strecke zwischen CirroDesk-Teilen prüft ihre Gegenseite; eine Prüfung
  abzuschalten ist verboten. API-Server weisen sich mit dem Fingerabdruck ihres TLS-Schlüssels aus
  (`trust.Node.TLS`, `trust.TLSPin`; in Go `tunnel.PinnedTLS`, im Skript `testdata/tls/pin.sh`),
  MariaDB-Knoten mit einem Zertifikat der CA der Installation (`config.DB.CA`,
  `config.DB.TLSConfig`). Auf dem Tunnel und dem WebSocket der Sitzung prüft Noise beide Enden; das
  TLS darum trägt sie nur durch Firewalls und Proxys und wird trotzdem geprüft. Abschalten heißt:
  eine Verbindung ohne Prüfung. Einen Fingerabdruck prüft Go nur mit `InsecureSkipVerify` zusammen
  mit `VerifyConnection`; beides setzt `tunnel.PinnedTLS`, sonst steht `InsecureSkipVerify`
  nirgends.
- **Adressen** haben eine Grammatik und genau eine Schreibweise, denn sie landen in
  Konfigurationen anderer Programme (Apache, Datenbanktreiber) und im Browser. Alle Arten bauen
  auf demselben `<host>` und `<port>` auf:
  - Tunnel-Adresse einer API `wss://<host>:<port>/tunnel` (`trust.ValidTunnelURL`:
    `trust.Node.URL`, Kopplungs- und Beitrittscodes, `tunnel.JoinRequest`, `url` in `api.json`,
    `apis` in `controller.json`);
  - ihre Adresse hinter Apache `https://<host>:<port>` (`trust.WebURL` leitet sie ab,
    `trust.ValidWebURL`: `apis` in `web.json`);
  - Datenbankknoten `<host>:<port>` (`trust.ValidHostPort`);
  - Herkunft für Passkeys `https://<host>`, mit `:<port>` nur, wenn der Port nicht 443 ist, sonst
    nichts (`trust.ValidOrigin`: `rp.origins` der Vertrauensliste und in `web.json`, `proof.RP`),
    denn genau so und nicht mehr schreibt der Browser die Herkunft in die `clientData`, und
    `proof.Verify` vergleicht sie als Text: Ein Eintrag, den ein Browser nie schreibt, passt auf
    nichts und sperrt alle aus, statt laut zu scheitern;
  - Stores `https://<host>[:<port>][/<pfad>]` (`trust.ValidStoreURL`: `trust.Store.URL`,
    `storeUrl`), Pfadsegmente aus `A-Z a-z 0-9 . _ ~ -` (nicht `.` oder `..`, kein `/` am Ende),
    keine Abfrage;
  - Pakete, Release-Dateien und der Shop-Link eines Katalogs `https://<host>[:<port>]`, dazu
    wahlweise Pfad und Abfrage aus druckbarem ASCII ohne `"` `'` `<` `>` `\` und `#`
    (`store.ValidDownloadURL`, es ruft `trust.ValidHost` bzw. `trust.ValidHostPort`); eine
    Abfrage bleibt hier erlaubt, weil Stores Download-Links signieren. Wer von einer solchen
    Adresse lädt, prüft sie davor mit `store.ValidDownloadURL` ganz, Pfad und Abfrage
    eingeschlossen, auch wenn ein geprüfter Katalog oder ein geprüftes Release sie trug. Statt
    einer Adresse darf dort ein Pfad neben dem Katalog stehen (`store.ValidPath`). Der Vertrag
    ist POSIX; Windows ist nicht zugesagt: `store.ValidPath` ist für POSIX-Pfade sicher, für
    Windows-Pfade nicht.

  `<host>` ist überall derselbe (`trust.ValidHost`): ein DNS-Name in Kleinbuchstaben (Labels aus
  `a-z`, `0-9` und `-`, je 1 bis 63 Zeichen, ohne `-` am Anfang oder Ende, das letzte nicht nur
  aus Ziffern, zusammen höchstens 253), eine IPv4-Adresse ohne führende Nullen oder eine
  IPv6-Adresse in eckigen Klammern in der Form von RFC 5952 (Kleinbuchstaben, Nullen
  zusammengefasst, ohne Zone, nicht IPv4-gemappt). `<port>` ist 1 bis 65535 ohne führende Null.
  Nirgends stehen Zugangsdaten, nirgends ein Anker; alles ist ASCII. Höchstens 256 Byte; nur
  Pakete, Release-Dateien und Shop-Link dürfen 512 Byte haben, weil ein signierter Download-Link
  sein Token in der Abfrage trägt. `trust.ValidHostPort` begrenzt nur Host und Port (zusammen bis
  259 Byte), deshalb setzt `config.MaxField` die Grenze für einen Datenbankknoten.
  Testdaten: `url.json`; die ulh-Skripte prüfen Hosts wie `testdata/ulh/host.sh`.
- **Signierte Dokumente, die bleiben:** Release, Katalog und Lizenz bekommen ein neues Feld nur mit
  einem neuen Zweck (`release/v2` usw.) an einem eigenen Ort; in der Übergangszeit signiert der
  Herausgeber beide Fassungen, jeder Leser nimmt die neueste, die er kennt. Ausnahme `release/v1`:
  Bis zum ersten cd-Release wird es an Ort und Stelle geändert, weil cd-v1 nirgends läuft (0.2.x
  spricht ngc, jede Anlage wird neu aufgesetzt, Protokoll 15./19.11.); so kam `programs` hinein
  (Frage 31). Danach gilt die Regel mit `release/v2`. Ein neues Feld im
  Manifest braucht `minCd` (im Manifest und im Katalog) mindestens bei der CirroDesk-Version, die es
  liest: Eine Version, deren `minCd` neuer ist als die CirroDesk-Version des Knotens, bietet die API
  nicht an, und der Controller installiert sie nicht (`store.SupportsMinCD`; eine CirroDesk-Version,
  die keine Release-Version ist, etwa `0.0.0-dev`, gilt als älter als jedes `minCd`). Die
  Vertrauensliste ist eine einzige Kette: ein neues Format nur mit einer neuen Vertragsnummer,
  sobald alle Controller sie in `hello` nennen; ein Controller, der dabei fehlte, spielt erst
  sein Update ein und liest dann weiter. Das ui-tar ändert sich nie; eine andere Form wäre eine
  neue Aktion.
- **Geheimnisse** in Konfigurationen sind `config.Secret` (Schlüssel) und `config.SecretText`
  (Passwörter). Den Wert geben nur `Bytes()` bzw. `Text()`; fmt, `log/slog` und `json.Marshal`
  zeigen `[secret]`. Eine Konfigurationsdatei schreibt Go nur mit `config.SaveController`,
  `config.SaveAnchor` oder `config.SaveWeb`, nie mit `json.Marshal`. Ein Passwort, das wörtlich
  `[secret]` lautet, lehnt `config` ab.
- **Rollen und Softwareteile:** Ein Server hat Rollen (`tunnel.RoleWeb`, `tunnel.RoleAPI`,
  `tunnel.RoleDB`, `tunnel.RoleServices`: `web`, `api`, `db`, `services`). Softwareteile sind
  `cd-web`, `cd-api` und `cd-controller` (`trust.AutoWeb`, `trust.AutoAPI`,
  `trust.AutoController`). Release-Dateien und `tunnel.Status.Components` nennen Softwareteile,
  Update-Ziele ebenso (dazu `system` und Apps); welche Softwareteile ein Server mit seinen Rollen
  braucht, sagt `tunnel.Components`. Ein Release trägt eine eigene Release-Nummer
  (`store.Release.Version`), die über allen Programmen steht, die es ausliefert, und nicht aus
  der Nummer eines von ihnen kommt (Frage 31 in `docs/thomas-entscheidet.md`). Daneben
  nennt `programs` (`store.Release.Programs`) die fünf Programmnummern, genau eine je Programm
  (`cd-web`, `cd-api`, `cd-store`, `cd-db`, `cd-controller`, je `store.ValidVersion`), jede aus
  der `VERSION` ihres Teils. Der Update-Weg hängt weiter an der Release-Nummer:
  `tools/build-release.sh` stempelt sie in jedes Programm, API und Controller vergleichen mit ihr.
  Einen Teil zu überspringen, dessen Programmnummer gleich blieb, ist nicht gebaut (Frage 31 (c)).
  Die Release-Datei von `cd-api`
  und `cd-controller` ist ein tar mit genau den Programmen aus `store.ReleaseFiles`; `cd-db`
  fährt in dem von `cd-api` mit (S9). Gelesen wird sie nur über `store.WalkRelease`, von
  `cd-store contents` wie vom Controller.
- **Testdaten**: `shared/testdata/` ist die gemeinsame Wahrheit (Tabelle unten). Go-Tests
  schreiben sie mit dem Schalter `-update`, gezielt mit `-run` auf den Test, der die Datei erzeugt.
  `proof.json` enthält zufällige Schlüssel und entsteht nur bei einer Vertragsänderung neu. Das
  Webinterface prüft sich in `apps/web/tests/` dagegen. Eine geänderte Datei ist eine
  Vertragsänderung.
- **Vertragsfassungen:** Zwischen Browser und API steht die Nummer der Fassung im Pfad, heute
  überall `/api/v1/…` (`session.Path…`, auch die WebSocket-Leitung `session.PathSocket`). Neue
  oder geänderte Felder kommen nur mit einer neuen Nummer, denn striktes JSON lehnt unbekannte
  Felder ab. Diese Regel gilt ab der ersten Veröffentlichung einer Nummer: Solange eine Fassung
  noch nirgends läuft, ändert eine Vertragsänderung sie an Ort und Stelle. Die API bedient die
  aktuelle und die vorige Nummer nebeneinander, jede unter ihren eigenen Pfaden; eine alte Shell
  spricht weiter `/api/v1/…`, bis sie aktualisiert ist. Das passt
  zur Reihenfolge der Updates (Datenbank → API → Controller → Webinterface, Entwurf 4.8): Das
  Webinterface ist nie neuer als die API. Im Tunnel nennt `tunnel.Hello` die Fassung (`contract`,
  heute `tunnel.Contract` = 1); die neuere Seite spricht die Fassung der älteren, und beide liegen
  höchstens eine Fassung auseinander.
- **Nachrichten vor der Einigung** bleiben über alle Nummern gleich: `hello` (`tunnel.Hello`),
  `tunnel.PairRequest`, `tunnel.JoinRequest`, `tunnel.PairCode` und `tunnel.JoinCode`. Mit ihnen
  erfahren die Seiten erst, welche Fassung die andere spricht. Eine Änderung daran bekommt einen
  neuen Nachrichtentyp bzw. ein neues Präfix (etwa `cd-pair2:`).
- **Kopplungs- und Beitrittscodes** gelten für genau eine Kopplung bzw. einen Beitritt und
  höchstens `tunnel.PairLifetime` (3600 Sekunden, eine Stunde; Frage 18 in
  `docs/thomas-entscheidet.md`). Jeder Aufruf der Kern-Aktionen `pair-code` und `join-code` gibt
  einen neuen Code aus; ältere bleiben bis zu ihrer Frist gültig, damit mehrere Server zugleich
  aufgenommen werden können. Wer einen Code verpasst hat, holt sich einen neuen, statt dass einer
  länger gilt.
- **Sprache**: Code und Kommentare Englisch, Meldungen für Benutzer Deutsch (`wire.Code.Message`).

## Testdaten

| Datei | Inhalt | Erzeugt von |
|---|---|---|
| `sign.json` | ein signierter Umschlag | `sign`: `TestVectors` |
| `json.json` | Prüfdokument mit jeder Feldart (`schema`), sein Budget (`size`, `items`, `totals`) und gültige und ungültige Fälle (`cases`, das Dokument als base64url) | `enc`: `TestJSONVectors` |
| `proof.json`, `proof_kdf.json` | Beweise mit Passkey und Passwortschlüssel, gültige und ungültige; Argon2id, auch für ein Passwort, das in NFD getippt wurde (`typed`; `password` ist dessen NFC) | `proof`: `TestProofVectors`, `TestKDFVectors` |
| `trust.json` | Ketten von Fassungen ab einem Anker, gültige und ungültige, darunter Fassungen mit Adressen, die die Grammatik brechen | `trust`: `TestVectors` |
| `url.json` | Hosts und Adressen: `hosts`, `hostPort`, `tunnel` (bei gültigen die Adresse hinter Apache nach `trust.WebURL`), `web`, `origins`, `store`, je gültig oder nicht | `trust`: `TestURLVectors` |
| `ulh/` | `host.sh` (von Hand) prüft Hosts wie die ulh-Skripte, getestet von `TestHostScript` | von Hand |
| `session.json` | Client- und API-Zertifikat, dazu abgelehnte (`apiRejects`, `clientRejects`); `login`: `key` (`config.API.ChallengeKey` der Installation), `totpShare`, `maxLifetime`, `built` (Antworten von `session.Challenge`: für `carol` aus `trust`, erfunden für drei unbekannte Namen, `mallory` zweimal – nur `nonce` und `now` dürfen sich unterscheiden) und `cases` (Antworten für `session.ParseLoginChallenge`, gültige und ungültige: die gültige nennt beide Passkeys von `carol` mit `credId` und `kid`, dazu ihr `kdf`; abgelehnt werden unter anderem ein Eintrag ohne `kid`, mit falscher Länge, ohne base64url, doppelt, mit unbekanntem Feld daneben, dazu ein `rp.id`, das kein DNS-Name ist, `now` von 0 und `maxLifetime` von 0); `setup`: Einmal-Code, getippte Formen (`typed`), Angebote (`offers`, darunter eines, dessen Knotenadresse keine Tunnel-Adresse ist) und Anfragen (`requests`) der Ersteinrichtung, gültige und ungültige | `session`: `TestVectors` |
| `task.json` | Root-Aufgabe (`deactivate`) und erneute Bestätigung | `task`: `TestVectors` |
| `totp.json` | RFC 6238, Anhang B, HMAC-SHA1, Schlüssel `12345678901234567890`: sechs Zeitpunkte mit Zeitschritt, achtstelligem Code der RFC und dessen letzten sechs Ziffern | von Hand (RFC); geprüft von `login`: `TestMatchStepKnowsTheVectorsOfRFC6238` |
| `wire.json` | `frames`, `badFrames`, `grants`, `opens`, `closes`, `e2e` (innere Nachrichten), `controls` (`wire.ControlAllowed`), `messages` (deutscher Text je Code, `Code.Message`) | `wire`: `TestVectors` |
| `noise.json` | ein Ende-zu-Ende-Handschlag mit festen Schlüsseln und Transportnachrichten; `prologues`: je ein OPEN mit seinen `params`- und `task`-Bytes (base64url, leer, wenn das Feld fehlt), Prolog und Nachricht 1 | `noisep`: `TestVectors` |
| `tunnel.json` | Kopplungscode (mit `tls`) mit MAC und Fingerabdruck, `pairCheck` (`tunnel.PairCode.Check`), `join` (Beitrittscode und Anfrage mit `node`, `tls`, `url`, MAC nach `tunnel.JoinMAC` und `fingerprint` nach `tunnel.JoinFingerprint`), `tlsPin` (Fingerabdruck von `tls/api.pem`) | `tunnel`: `TestVectors` |
| `tls/` | `api.pem`: TLS-Zertifikat von `api-1` aus `trust.json`; `pin.sh` (von Hand) rechnet den Fingerabdruck wie `trust.TLSPin`, geprüft von `TestTLSPinScript` | `tunnel`: `TestVectors` |
| `core.json` | ein Beispiel-Ergebnis je Kern-Aktion mit Ergebnis (auch `cd.desktop/ui-proof` und `cd.users/pending-api`; Kopplungs- und Beitrittscode sind echte Codes zur Fassung „genesis“ aus `trust.json`, `cd.store/catalog` ein echter Katalog des globalen Stores; `cd.users/nodes` ein Controller, ein fehlender API-Server mit `kind` und `since` und ein MariaDB-Knoten mit `kind` `db`, dessen `node` `<host>:<port>` ist (`trust.ValidHostPort`, alle anderen `wire.ValidName`), `entry` in `cd.desktop/apps` die erste Seite, `cd.store/updates` mit einer Zeile `needsgrants`), dazu `notice`; unter `empty` die elf Ergebnisse, die Listen sind, leer, wie `core.EncodeResult` sie schickt (`[]`) | `core`: `TestExamples` |
| `backup.json` | Dateien `.cdb` (`files`: Geheimnis, Schlüsselkennung, Kopf, IV, Klartext, Datei, je hex) und eine Inhaltsliste (`index`) mit Geheimnis | `backup`: `TestVectors` |
| `core-backup.json` | ein Beispiel je Aktion von `cd.backup` mit Ergebnis, dazu die Parameter von `restore-app` | `core`: `TestBackupExamples` |
| `uiproof.json` | UI-Beweise gegen eine Vertrauensliste (`trust`): je Fall App, Version, Beweis, die UI-Prüfsumme, die er belegt, und ob er gilt | `core`: `TestUIProofVectors` |
| `store.json`, `pack.json` | Katalog (mit `ui` je Version), Lizenz und Release, je mit abgelehnten: `catalogRejects` (darunter sieben Adressen, die die Grammatik brechen), `licenseRejects` (darunter eine Lizenz für eine andere App), `releaseRejects`; dazu die Werte zum Prüfen (`store`, `installation`, `installKey`, `licenseApp`, `catalogLastSeq`, `releaseLastSeq`); Verschlüsselung der Kauf-Apps | `store`: `TestVectors`, `TestPackVectors` |
| `packui.json` | Pakete, wie `cd-store pack` sie schreibt, mit dem ui-tar von `store.PackageUI` und dessen SHA-256 | `store`: `TestPackageUIVectors` |
| `ui.json` | ui-tars, gültige und ungültige (Regeln im Kommentar von `store/ui.go`); bei gültigen unter `files` die Dateien, die `store.WalkUI` liefert. Fälle mit Daten bis `store.MaxUIFile`, `store.MaxUITotal` oder mit `store.MaxEntries` Einträgen stehen nicht darin | `store`: `TestUIVectors` |
| `release/` | signiertes Release mit Release-Schlüssel als PEM und einer Datei; `verify.sh` (von Hand) prüft wie die ulh-Skripte die Datei eines Teils (`verify.sh <Verzeichnis> <Teil> <Arch>`), `TestReleaseScript` in 31 Fällen | `store`: `TestReleaseScriptVector` |
| `config/*.json` | Beispiel-Konfigurationen | von Hand |
| `service/echo.sh` | Beispiel-Dienst | von Hand |

## Striktes JSON

Go liest JSON von außen mit `enc.DecodeStrict`, immer über ein `enc.Budget`. Das Webinterface lehnt
genau dieselben Dokumente ab; `JSON.parse` allein reicht dafür nicht. Die Testdaten dafür stehen in
`json.json`. Einzige Ausnahme ist `clientData` eines Passkey-Beweises: Das schreibt der Browser,
und WebAuthn erlaubt darin weitere Felder; `proof.Verify` liest davon nur `type`, `challenge`,
`origin` und `crossOrigin`.

1. Genau ein JSON-Wert. Leerraum davor und danach ist erlaubt (Leerzeichen, Tab, CR, LF), sonst
   nichts, auch kein BOM.
2. Höchstens die Bytegrenze des Dokuments (Tabelle unten).
3. Feldnamen genau wie im Vertrag, auch in Groß- und Kleinschreibung; unbekannte Felder werden
   abgelehnt.
4. Kein Feldname doppelt, in keiner Tiefe, auch nicht in rohen Werten. Verglichen wird nach dem
   Auflösen der Escapes: `"a"` und `"\u0061"` sind derselbe Name.
5. Nur gültiges UTF-8, auch kein einzelnes Surrogat als Escape (`"\ud800"`).
6. Rohe Werte (`json.RawMessage`, etwa `params`) bleiben Byte für Byte erhalten.
7. Alle Zahlenfelder der Verträge sind ganze Zahlen und stehen nur als Ziffern da: `1.0`, `0.0`,
   `1e2` und `10E0` werden abgelehnt. Vorzeichenlose Felder (`uint…`) lehnen jedes Minus ab, auch
   `-0`. Es gilt der Wertebereich des Go-Typs. Nie eine Zahl, wo Text oder `true`/`false` steht,
   und umgekehrt.
8. Bytes (`enc.Bytes`) sind base64url ohne `=`: nur `A-Z a-z 0-9 - _`, also auch kein CR, LF,
   Leerzeichen oder Tab; die unbenutzten Bits am Ende sind 0. Ebenso die IDs, die `trust.ValidID`
   prüft (16 Byte: Benutzer, Installation), und Schlüssel-IDs (16 Byte, `sign.KeyID`; geprüft in
   `proof.Proof.Validate` und `sign.ParseEnvelope`). Andere IDs haben eigene Regeln: Knoten und
   Stores `wire.ValidName`, Apps `wire.ValidAppID`, Einträge im Protokoll `core.ValidLogID` (Hex aus
   Kleinbuchstaben).

Vorher prüft das Budget in einem Durchgang, der nichts aufbaut:

9. Listen nur an den Pfaden, die das Budget nennt, je mit höchstens so vielen Elementen; ebenso
   Objekte, die Go als Map liest (Zahl der Einträge). Ein Pfad verbindet die Feldnamen von außen
   nach innen mit `/`, `*` steht für jedes Element: `users/*/keys`. `0` erlaubt nur eine leere
   Liste. Dazu kann ein Budget einen dieser Pfade über das ganze Dokument begrenzen
   (`enc.Budget.Totals`): alle Listen (Maps) an diesem Pfad zusammen, etwa die Versionen aller Apps
   eines Katalogs (Tabelle, „insgesamt“).
10. Jedes andere Objekt ist eine Struktur: höchstens 64 Felder (`enc.MaxMembers`), jeder Name
    höchstens 64 Byte nach dem Auflösen der Escapes (`enc.MaxName`), ohne `/` und nicht `*`.
11. In rohen Werten zählt nichts, und die Namen sind frei (doppelt dürfen sie nicht sein, Regel 4);
    12 bis 14 gelten auch dort. Ein roher Wert hat immer eine eigene kleine Größengrenze.
12. Höchstens 32 Ebenen (`enc.MaxDepth`); der äußerste Wert ist Ebene 1.
13. Keine Zahl, deren genauer Wert dem Betrag nach größer ist als 2^53−1 (`enc.MaxSafeInteger`):
    `9007199254740991` und `9007199254740991.0` gehen, `9007199254740992`, `9007199254740991.4`
    und `1e16` nicht. Es zählt der Wert der Ziffern: Ein `Number` in JavaScript rundet
    `9007199254740991.4` auf 2^53−1 und darf deshalb nicht der Prüfer sein.
14. Nirgends `null`. Wer JSON schreibt, lässt ein leeres Feld weg. Ergebnisse der API kodiert
    `core.EncodeResult`: Eine leere Liste als Ergebnis ist `[]`, nie `null` (Beispiele unter
    `empty` in `core.json`), und optionale Felder mit Nullwert (`""`, 0, `false`) fehlen.

| Dokument | Go | Bytes | Listen und Maps (Pfad: höchstens) |
|---|---|---|---|
| Fassung der Vertrauensliste (Nutzlast) | `trust.Parse` | `sign.MaxPayload` (4 MiB) | `users` 10000, `users/*/roles` 256, `users/*/keys` 16, `roles` 256, `roles/*/black` 256, `roles/*/white` 256, `nodes` 256, `nodes/*/rootUsers` 256, `nodes/*/rootRoles` 256, `stores` 64, `auto` 64, `rp/origins` 8 |
| Fassung samt Beweis (`trust.Signed`), etwa an `cd.users/api/trust` | `trust.ParseSigned` | base64url von `sign.MaxPayload` Byte + 64 KiB | keine |
| Anmeldung, Ersteinrichtung | `session.ParseLoginStart`, `session.ParseLoginFinish`, `session.ParseSetup` | `session.MaxRequest` (64 KiB) | keine |
| Antwort von `POST /api/v1/login/start` | `session.ParseLoginChallenge` | `session.MaxRequest` | `passkeys` 16 (`session.MaxPasskeys`), `rp/origins` 8 |
| Angebot der Ersteinrichtung | `session.ParseSetupOffer` | `session.MaxSetupOffer` (128 KiB), darin `info` höchstens `session.MaxRequest` | `info`: `nodes` 16 (`session.MaxSetupNodes`) |
| Client- und API-Zertifikat | `session.VerifyClient`, `session.VerifyAPI` | `session.MaxCert` (4096) | keine |
| Antwort von `GET /api/v1/trust` | `session.ParseTrustChain` | `session.MaxChain` (32 MiB) | `versions` 64 |
| Steuernachricht `trust` | `session.ParseTrustHint` | 64 | keine |
| Aufgabe | `task.Verify` | `task.MaxTask` (16 KiB) | `params` roh |
| OPEN des Browsers | `wire.ParseOpen` | `wire.MaxBrowserOpen` (16 KiB) | `params` roh, höchstens `wire.MaxParams` (8 KiB) |
| CLOSE, auch im Ende des Controllers | `wire.ParseClose`, `wire.ParseE2E` | `wire.MaxClosePayload` (4096) | keine |
| Steuernachricht | `wire.ParseControl` | `wire.MaxPayload` (65514) | `b` roh |
| Steuernachricht `hello` | `tunnel.ParseHello` | `tunnel.MaxHello` (4096) | `roles` 4 |
| Steuernachricht `status` | `tunnel.ParseStatus` | `wire.MaxPayload` | `apps` 256 (`tunnel.MaxStatusApps`), `components` 3 (Map) |
| Steuernachricht `notify` | `core.ParseNotice` | `core.MaxNotice` (1024) | keine |
| Antwort von `cd.store/controller/license` (`core.LicenseResult`) | `core.ParseLicenseResult` | `core.MaxLicenseResult` (1024) | keine |
| Antwort von `cd.store/controller/uninstall` (`core.UninstallResult`) | `core.ParseUninstallResult` | `core.MaxUninstallResult` (64) | keine |
| Steuernachricht `update` | `store.ParseUpdateReport` | 4096 | keine |
| OPEN im Tunnel | `tunnel.ParseOpen` | `wire.MaxOpenPayload` (40 KiB) | keine |
| Kopplungs- und Beitrittscode | `tunnel.ParsePairCode`, `tunnel.ParseJoinCode` | `tunnel.MaxPairCode` (1024, der ganze Code) | keine |
| Kopplungs- und Beitrittsanfrage | `tunnel.ParsePairRequest`, `tunnel.ParseJoinRequest` | `tunnel.MaxPairRequest` (4096) | keine |
| Parameter einer Kern-Aktion | `core.ParseParams` | `wire.MaxParams` (8 KiB) | `rights` 1000, `grants` 2 |
| Kopf einer Übertragung | `core.ReadTransfer` | `core.MaxTransferHeader` (8 MiB) | keine |
| UI-Beweis | `core.ParseUIProof` | `wire.MaxCallResult` (8 MiB) | keine |
| Umschlag (`sign.Envelope`) um Lizenz, Katalog oder Release | `sign.ParseEnvelope` | base64url von `maxPayload` Byte + 1 KiB (`maxPayload` höchstens `sign.MaxPayload`; für Lizenzen `store.MaxLicense`) | keine |
| Katalog | `store.VerifyCatalog` | `sign.MaxPayload` | `apps` 10000, `apps/*/versions` 100, `apps/*/versions/*/needs` 2; insgesamt `apps/*/versions` 30000 (`store.MaxCatalogVersions`) |
| Lizenz | `store.VerifyLicense` | `store.MaxLicense` (8 KiB) | keine |
| Release | `store.VerifyRelease` | `sign.MaxPayload` | `files` 16 |
| Archiv eines Programmteils (`cd-api-<arch>.tar`, `cd-controller-<arch>.tar`) | `store.WalkRelease` | 1 Byte bis `store.MaxProgram` (256 MiB) je Programm | genau die Namen aus `store.ReleaseFiles`: `cd-api`, `cd-store`, `cd-db` bzw. `cd-controller`, je einmal, gewöhnliche Dateien ohne `./`, Ordner, Links und Sparse-Dateien |
| Manifest | `store.ParseManifest` | `store.MaxManifest` (64 KiB) | `actions` 64, `services` 16, `services/*/command` 32, `needs` 2 |
| `web.json` | `config.LoadWeb` | `config.MaxConfig` (1 MiB) | `apis` 16 (Objekte mit `url` und `tls`), `rp/origins` 8 |
| `api.json` | `config.LoadAPI` | `config.MaxConfig` | `db/nodes` 16 |
| `controller.json` | `config.LoadController` | `config.MaxConfig` | `apis` 16, `roles` 4, `migrate/nodes` 16 |
| `trust-anchor.json` | `config.LoadAnchor` | `config.MaxConfig` | keine |

Antworten der API, für die Go keinen Parser hat (etwa `session.LoginResult` und die Ergebnisse in
`core.json` außer dem UI-Beweis und `core.LicenseResult`), liest das Webinterface nach den Regeln 1,
3 bis 8 und 12 bis 14; ein Ergebnis hat höchstens `wire.MaxCallResult` Byte.

## Vor dem WebSocket

Bis zum WebSocket spricht die Shell HTTPS mit JSON (`Content-Type: application/json`, sonst
`E_PROTOCOL`); jede Antwort trägt `Cache-Control: no-store`. Fehler haben den Status
`session.HTTPStatus(code)` und als Inhalt das CLOSE-JSON `wire.Error(code)`.

| Pfad | Methode | Inhalt | Antwort | Fehler |
|---|---|---|---|---|
| `/api/v1/setup` | GET | – | 200 `session.SetupOffer` | 404 `E_NOTFOUND`, sobald es einen Admin gibt |
| `/api/v1/setup` | POST | `session.Setup` | 204 | 403 `E_VERIFY`, 404 `E_NOTFOUND`, 429 `E_LOCKED` |
| `/api/v1/login/start` | POST | `session.LoginStart` | 200 `session.LoginChallenge`, auch für unbekannte Namen | 429 `E_LOCKED`, 503 `E_NOT_SET_UP` (Anlage nie eingerichtet) |
| `/api/v1/login/finish` | POST | `session.LoginFinish` | 200 `session.LoginResult` und das Cookie | 401 `E_LOGIN`, 429 `E_LOCKED`, 503 `E_NOT_SET_UP` |
| `/api/v1/logout` | POST | – | 204, Cookie gelöscht | 401 `E_LOGIN` |
| `/api/v1/trust?from=N` | GET | – | 200 `session.TrustChain` ab N; 204, wenn N eins nach der neuesten ist | 401 `E_LOGIN`, 404 `E_NOTFOUND` (N größer) |
| `/api/v1/ws` | GET (Upgrade) | – | 101, Unterprotokoll `cd.v1` | 401 `E_LOGIN` |

Überall zusätzlich 400 `E_PROTOCOL` (kaputte Anfrage, `from` nicht nach `session.ParseFrom`), 413
`E_TOOLARGE` (mehr als `session.MaxRequest`), 500 `E_INTERNAL`, 503 `E_UNREACHABLE` (Datenbank nicht
erreichbar), 503 `E_BUSY` (Datenbank oder Schritt gerade belegt, ab 1.3, P9).

- **Anmelde-Antwort** (`session.LoginChallenge`, gelesen mit `session.ParseLoginChallenge`): Nonce,
  Zeit, Höchstdauer, Installation, Benutzer, `kdf` fürs Passwort, `totp`, `passwordToo`, `rp` und
  unter `passkeys` je Passkey zwei Werte: `credId` für `allowCredentials` des Browsers und
  `kid`, die Schlüsselkennung (`sign.KeyID`) für `kid` im Beweis (`proof.Proof.KeyID`). Beide
  stehen dabei, weil der Browser bei der Anmeldung noch keine Vertrauensliste hat und die
  Zuordnung Credential-ID → Schlüsselkennung sonst nirgends findet. Ohne Passkey bleibt die Liste
  leer; sonst hat jeder Eintrag (`session.PasskeyRef`) eine Credential-ID von 1 bis
  `proof.MaxCredID` (1023) Byte und eine Schlüsselkennung nach `proof.ValidKeyID` (base64url von 16
  Byte), keine steht zweimal, höchstens `session.MaxPasskeys` (16) Einträge. `rp.id` ist ein
  DNS-Name nach `proof.ValidRPID` (höchstens `proof.MaxRPID` = 253 Byte, Kleinbuchstaben, ohne
  Schema, Port und Pfad) – der Browser reicht ihn an `navigator.credentials.get` weiter, also nie
  freier Text. Testdaten: `login` in `session.json`.
- Die API baut die Antwort mit `session.Challenge` (Eingaben in `session.ChallengeInput`, Fehler
  `session.ErrChallenge`): Für einen bekannten Benutzer steht alles in der Vertrauensliste
  (Passkeys, `kdf` seines Passwortschlüssels, `passwordToo` aus seinen Rollen, `rp`); nur `totp`
  kommt aus der Datenbank (`dbapi.User.TOTP`) und wird übergeben. Einen unbekannten Namen
  beantwortet sie erfunden, denn eine Antwort anderer Form verriete, welche Benutzer es gibt.
- Die erfundenen Werte leitet sie fest aus dem Namen und `config.API.ChallengeKey` ab (HMAC-SHA256,
  Label `session.ChallengeKeyLabel`; alle API-Knoten teilen den Schlüssel), damit derselbe Name
  immer dieselbe Antwort bekommt, solange die Vertrauensliste steht. Gewürfelte Werte verrieten den
  Unterschied schon beim zweiten Versuch. Eigener Schlüssel und nicht `secretKey`: Ein Wechsel des
  Datenbankschlüssels würfelte jede erfundene Antwort neu, während echte gleich blieben – wer
  davor und danach fragt, hätte alle Namen sortiert.
- Die Form zieht sie aus der Liste: wie viele Benutzer nur Passkeys, nur ein Passwort oder beides
  haben, wie viele Passkeys diese halten, Längen echter Credential-IDs und die Parameter eines
  echten `kdf`. Feste Quoten wären in jeder Installation falsch, die nicht dem Durchschnitt
  entspricht. Für `totp` weiß die Liste nichts; der Anteil der Benutzer mit TOTP kommt als
  `TOTPShare` (Prozent) vom Aufrufer, der ihn in der Datenbank zählt und merken darf.
- Beide Wege tun dieselbe Arbeit: Die erfundene Antwort entsteht immer und wird für einen bekannten
  Benutzer verworfen, die Namenssuche bricht nie früher ab. Sonst verrieten Laufzeit und Speicher,
  was die Antwort verschweigt, und ein unbekannter Name kostete mehr als ein bekannter – auf einem
  Pfad, für den sich noch niemand angemeldet hat.
- `E_LOGIN` steht für jede fehlgeschlagene Anmeldung gleich (unbekannter Name, falscher Beweis oder
  TOTP-Code, fehlender Passwortbeweis, verbrauchte oder abgelaufene Nonce) und für eine fehlende
  oder abgelaufene Sitzung. `E_LOCKED` kommt mit `Retry-After` in Sekunden. Die Sperre gilt je
  Anmeldename, auch für Namen, die es nicht gibt, damit auch `E_LOCKED` nie verrät, ob ein Benutzer
  existiert.
- **TOTP** (RFC 6238, SHA1, 6 Ziffern, 30 s, dazu je ein Zeitschritt davor und danach): Jeder
  Zeitschritt gilt je Benutzer nur einmal, bei der Anmeldung wie bei `cd.desktop/totp-confirm`
  und `totp-off`. Die API merkt sich den Schritt, zu dem der Code gehört (nicht den von jetzt),
  mit `dbapi.OnceTOTP` (Wert: Benutzer-ID und Schritt als 8 Byte big endian) bis zum Ende des
  Fensters, in dem er gilt, `(Schritt + 2) · 30`. Ein schon benutzter Code ist ein falscher
  Code: gleiche Antwort, gleiche Sperre. Prüfwerte: `totp.json`.
- **Benutzerzeile** (`dbapi.User`): Nichts wird ganz aus einem früheren `UserGet` zurückgeschrieben,
  sonst setzte ein gleichzeitiger Schreiber das TOTP zurück. Die Anmeldung schreibt mit
  `dbapi.Store.UserLogin` alles außer TOTP. TOTP ändert nur `dbapi.Store.UserSetTOTP` und nur von
  dem Wert aus, den der Aufrufer gelesen hat (sonst `dbapi.ErrUsed`). Bleibt: Eine Anmeldung, die
  die Zeile vor dem Einschalten las, kommt noch ohne Code durch; das ist kein verlorenes Update.
- Cookie `cd_session` (`session.CookieName`): base64url von 32 Zufallsbytes, dazu
  `Path=/api/; Secure; HttpOnly; SameSite=Strict` (`session.CookieAttributes`), ohne `Domain` und
  ohne `Max-Age`; die Datenbank kennt nur `session.TokenHash` der 32 Bytes. Abmelden löscht es mit
  `Max-Age=0`. Die API beendet eine Sitzung nach `IdleTimeout` ohne Nutzung oder nach
  `SessionLifetime` (`config.API`).
- Jede API bedient jede Sitzung: Der private Schlüssel zu `dh` des API-Zertifikats liegt
  verschlüsselt in der Datenbank (`dbapi.Session`). Nach einem Ausfall verbindet sich die Shell mit
  denselben Schlüsseln neu.
- **Ersteinrichtung:** Die Shell fragt zuerst den Einmal-Code ab (`session.NormalizeSetupCode`:
  Leerzeichen, Tabs und `-` egal, Kleinbuchstaben erlaubt) und prüft damit das Angebot
  (`session.ParseSetupOffer`: erst der MAC `session.OfferMAC` über die genauen Bytes von `info`,
  dann `info` nach den Regeln der Vertrauensliste: Knoten nach `trust.ValidAPINode`, nach ID
  sortiert und ohne doppelte ID, der Store nach `trust.ValidStore`). Daraus baut sie Fassung 1: der
  Admin, die API-Knoten aus `info.nodes`, wahlweise der globale Store aus `info.store`,
  Dauerfreigaben nur für `cd-web`, `cd-api`, `cd-controller` mit `info.releaseKey` und für
  `system`. Sie schickt sie mit `session.SetupMAC` über die genauen Bytes der Nutzlast; die API
  prüft sie mit `session.VerifySetup`. Der Code selbst geht nie über die Leitung.

## Kanäle

Die genauen Regeln stehen in den Paketbeschreibungen von `wire`, `noisep` und `tunnel`; hier die
Kurzfassung.

### Leitungen und Frames

- **Leitungen:** Sitzung (Browser ↔ API: `/api/v1/ws`, Unterprotokoll `cd.v1`, Prolog
  `cd/session/v1`) und Tunnel (Controller ↔ API: `/tunnel?key=` mit dem Fingerabdruck des
  Controller-Schlüssels, `cd.tunnel.v1`, Prolog `cd/tunnel/v1`), beide mit
  Noise_KK_25519_AESGCM_SHA256 (`noisep`). Die erste binäre WebSocket-Nachricht ist
  Noise-Nachricht 1 von Browser bzw. Controller, die zweite Nachricht 2 der API; beide ohne
  Nutzlast, genau 48 Byte (`wire.HandshakeSize`). Danach ist jede binäre Nachricht genau eine
  Noise-Transportnachricht mit genau einem Frame. Eine Textnachricht, ein kaputter Frame oder ein
  Entschlüsselungsfehler beenden die Leitung. Ausgeführt wird erst etwas, wenn die erste
  Transportnachricht des Initiators entschlüsselt ist. Beide laufen in TLS, das nur durch Firewalls
  und Proxys trägt; die Echtheit prüft Noise. Geprüft wird das TLS trotzdem (Regel „TLS intern“):
  Der Browser prüft das Zertifikat des Webservers, Apache und der Controller das der API gegen
  ihren Fingerabdruck.
- **Ping:** Auf jeder Sitzung schickt die API einen WebSocket-Ping (RFC 6455, 5.5.2, ohne Nutzlast),
  wenn sie 20 Sekunden (`link.PingInterval`) lang nichts geschrieben hat und gerade nichts schreibt;
  die Gegenstelle antwortet mit Pong, was jeder Browser von selbst tut. Ping und Pong sind
  Steuerrahmen der WebSocket-Schicht und keine Nachrichten im Sinn dieser Liste: kein Noise, kein
  Frame, kein Kanal, und sie zählen nicht als Tätigkeit der Sitzung (`idleTimeout`). Sie halten die
  Leitung gegen Apache wach, der eine stille weitergereichte Verbindung je nach Version nach dem
  kleineren (2.4.52) oder dem größeren (2.4.58) Wert von `Timeout` und `timeout=` der Vorlage (65 s)
  aufgibt. Bleibt das Pong aus, beendet die API die Leitung nicht früher als nach `link.WriteWait`.
  Lässt sich ein Ping gar nicht schreiben, weil der Browser seit mindestens 20 Sekunden nichts mehr
  abnimmt, schließt die WebSocket-Bibliothek die Leitung nach ihrer festen Frist von 5 Sekunden. Der
  Tunnel der Controller hat sein eigenes `ping` auf dem Steuerkanal und bekommt keinen
  WebSocket-Ping.
- **Frames:** 1 Byte Typ, 4 Byte Kanal (Big Endian), dann die Nutzlast; zusammen höchstens
  `wire.MaxFrame` (65519) Byte. OPEN (1): JSON, 1 Byte bis `wire.MaxOpenPayload`. DATA (2): Daten.
  EOF (3): leer. CLOSE (4): `wire.Close` als JSON, 1 Byte bis `wire.MaxClosePayload`. GRANT (5):
  genau 4 oder 52 Byte, erst die Freigabe (uint32, Big Endian, 1 bis `wire.MaxWindow`), dann
  nichts oder Noise-Nachricht 2. Auf Kanal 0 gibt es nur DATA.

### Steuerkanal 0

Kanal 0 ist immer offen und trägt Steuernachrichten (`wire.Control`: Typ `t`, Inhalt `b`). Wer was
schicken darf, sagt `wire.ControlAllowed`; alles andere beendet die Leitung.

| Leitung | Absender | erlaubt |
|---|---|---|
| Sitzung | API | `trust` (`session.TrustHint`), `notify` (`core.Notice`), `bye` |
| Sitzung | Browser | `bye` |
| Tunnel | API | `hello` (`tunnel.Hello`), `bye` |
| Tunnel | Controller | `hello`, `status` (`tunnel.Status`), `update` (`store.UpdateReport`), `notify`, `bye` |

Im Tunnel schicken beide zuerst `hello`; das `hello` des Controllers nennt in `node` den Knoten,
dessen Noise-Schlüssel den Tunnel aufgebaut hat (leer, solange der Controller nicht in der
Vertrauensliste steht). Nennt er einen anderen, beendet die API den Tunnel. Nach `bye` schließt der
Absender die Leitung. `trust` ist nur ein Hinweis: Die Fassungen holt die Shell mit
`GET /api/v1/trust?from=N` (`session.TrustChain`, seitenweise mit `more`); ein Controller bekommt
sie über den Kanal `cd.users/controller/trust`.

Die Kette geht an **jede Sitzung**, gleich welcher Rolle, ab jeder Nummer bis zurück zu Fassung 1:
Jeder Browser prüft sie selbst ab seinem Anker (U18). Damit sieht jede Sitzung `pub` und `kdf`
aller Passwortschlüssel (`proof.UserKey`), auch der alten, und die Unterschrift jeder Fassung.
Jeder dieser Werte ist ein Prüfwert, mit dem sich das Passwort offline raten lässt: Ein
geratenes Passwort ergibt über `proof.DeriveKey` einen Schlüssel, der zu `pub` passt oder nicht,
und Ed25519 unterschreibt deterministisch. Eine Sperre greift dabei nicht. Schutz gibt nur ein
Passwort, das sich nicht raten lässt (das Webinterface verlangt beim Setzen mindestens 12
Codepunkte nach NFC, nicht gleich dem Anmeldenamen), ein Passkey statt des Passworts oder TOTP:
Dessen Geheimnis steht nicht in der Liste, also hält es eine Anmeldung mit geratenem Passwort
noch auf. Abwägung: `docs/superpowers/specs/2026-12-06-u19-pruefwerte.md`.

### Öffnen, Schließen, Freigabe

- **Öffnen:** nur der Browser (Sitzung) bzw. die API (Tunnel), mit einer freien Nummer ab 1.
  Ablauf: OPEN (sein `window` ist die erste Freigabe des Öffners) → erste GRANT der Gegenseite
  (angenommen; Freigabe mindestens `wire.MinWindow`, 4 KiB) oder CLOSE mit Fehler → DATA in beide
  Richtungen → EOF von jeder Seite, die nichts mehr schickt → CLOSE von der Seite, die den Kanal
  angenommen hat. Jede Seite darf jederzeit mit einem Fehler schließen; nach ihrem CLOSE schickt sie
  nichts mehr auf dem Kanal.
- **Schließen:** Jedes CLOSE wird mit CLOSE beantwortet, außer man hat selbst schon eines geschickt.
  Eine Nummer ist erst wieder frei, wenn ein CLOSE für sie gesendet und eines empfangen ist. Was
  nach dem eigenen CLOSE noch für den Kanal ankommt, wird ohne Antwort verworfen; ein CLOSE der
  Gegenseite darunter zählt trotzdem als empfangen. Protokollfehler sind: ein Frame für eine
  Nummer, die weder offen ist noch schließt, ein OPEN für eine offene Nummer und ein OPEN von der
  Seite, die keine Kanäle öffnet. Die Antwort ist CLOSE `E_PROTOCOL` für diese Nummer.
- **Codes:** Ein CLOSE mit `status` `error` nennt einen Code (`wire.Code`): `E_`, dann Gruppen aus
  `A-Z` und `0-9`, getrennt durch je ein `_`, höchstens `wire.MaxCode` (32) Byte. Die Liste wächst
  mit späteren Fassungen, und API, Controller und Webinterface werden einzeln aktualisiert. Ein
  Leser nimmt darum einen Code dieser Form an, den er nicht kennt, und behandelt ihn als
  unbekannten Fehler: Der Kanal endet mit einem Fehler, nur der Grund ist unbekannt
  (`wire.Code.Message` ist leer, die Shell sagt „Beendet aus einem Grund, den diese Version nicht
  kennt.“). Die API gibt ihn unverändert weiter. Abgelehnt wird nur ein Code, der die Form bricht.
  Felder bleiben streng (Regel 3 unter „Striktes JSON“). Gilt ab Vertragsfassung 1.3 (P10).
  Einen neuen Code sendet eine Seite erst, wenn alle Teile P10 haben.
- **Ende eines Dienstes** (V3, `service.Result`): Exit 0 ist `ok`. Der Exit-Code
  `service.ExitIdle` (123) ist für **jede** App reserviert und heißt „Ende wegen Leerlauf“: Der
  Dienst hat sich beendet, weil zu lange nichts kam oder ging. Daraus wird `E_IDLE` („Nach langer
  Untätigkeit beendet.“, ohne `exitCode`), kein Absturz. Jeder andere Exit 1 bis 255 ist `E_EXIT`
  mit `exitCode`, ein abgelaufenes Zeitlimit `E_TIMEOUT`, ein Dienst, der nicht startet,
  `E_UNREACHABLE`, einer, dessen App ein anderer Schritt hält, `E_BUSY` (U52). Eine App, die die
  Codes ihrer Shell durchreicht, bildet deren eigenes 123 auf einen anderen Fehler ab (das Terminal
  auf 1). Die Shell zeigt `E_IDLE` nur als Text. Gilt ab Vertragsfassung 1.3 (P8).
- **Belegt** (`E_BUSY`, „Gerade belegt. Bitte in einem Moment erneut versuchen.“): Ein Schritt
  traf auf eine gehaltene Sperre – die Frist der API lief ab (`dbwait.ErrBusy`), der Speicher hat
  seine Wiederholungen bei einem Konflikt verbraucht (`dbapi.ErrBusy`, der Treiberfehler bleibt in
  der Kette), eine andere API hält den Schritt (`state.ErrBusy`) oder auf diesem Rechner hält ein
  anderer Schritt die App oder die Sicherung, wenn sie aktiviert, abgeschaltet, entfernt, gesichert
  oder zurückgesichert werden soll (als CLOSE, ohne `Retry-After`, U48). Ein voller
  Sicherungsordner bleibt `E_LIMIT`; ein App-Kanal zu einer gehaltenen App wartet bis zu 12 s
  auf die Sperre; ist sie dann noch gehalten, endet er Ende zu Ende mit `E_BUSY` (U52, U55).
  Nichts ist kaputt; dieselbe Anfrage gelingt meist einen Moment später.
  Vor dem WebSocket 503 mit `Retry-After` in Sekunden.
  `Retry-After` trägt nur `E_BUSY` (und `E_LOCKED`), nie `E_UNREACHABLE`; die Shell liest am Code,
  ob belegt ist, und am Header nur die Wartezeit, wenn er da ist. Gilt ab Vertragsfassung 1.3 (P9).
- **Grenzen:** Eine Nummer zählt, bis sie wieder frei ist, auch beim Schließen: höchstens
  `wire.MaxSessionChannels` (64) je Sitzung und `wire.MaxTunnelChannels` (1024) je Tunnel. Ein
  Frame, der darüber führen würde (ein OPEN oder ein Frame, dessen CLOSE `E_PROTOCOL` eine Nummer zu
  viel ergäbe), beendet die Leitung. Der Öffner zählt deshalb selbst mit und öffnet nie über die
  Grenze. Ist der Tunnel zum Ziel-Controller voll, antwortet die API dem Browser mit CLOSE
  `E_LIMIT`, statt weiterzuleiten.
- **Freigabe:** je Strecke und Richtung, gezählt in Bytes der DATA-Nutzlast (auf
  Ende-zu-Ende-Kanälen samt 16 Byte Noise-Prüfwert). `window` im OPEN (`wire.MinWindow` bis
  `wire.MaxWindow`) und jede GRANT kommen hinzu; offen sein darf höchstens `wire.MaxWindow` (1 MiB).
  Mehr DATA als freigegeben oder eine GRANT, die darüber führte, schließen den Kanal mit CLOSE
  `E_PROTOCOL`. EOF, CLOSE, GRANT und Kanal 0 zählen nicht.
- **API als Vermittler:** Sie legt das OPEN des Browsers unverändert in das Feld `open` von
  `tunnel.Open`, dazu ihre eigene Freigabe (`window`) und das Client-Zertifikat mit dem Beweis des
  Benutzers (`client`, `proof`). DATA und EOF gibt sie unverändert und eins zu eins weiter
  (Ausnahme: `transfer` mit Aufgabe, unten unter „Kern-Apps und Aufgaben“), CLOSE mit demselben
  Code. Die Freigabe führt sie je Strecke selbst und gibt dem Controller nie mehr frei, als sie
  halten kann, bis der Browser es abnimmt. Ihre erste GRANT an den Browser schickt sie erst nach
  der ersten GRANT des Controllers (oder sie gibt dessen CLOSE weiter); kommt die erste GRANT des
  Controllers nicht binnen einer festen Frist, beendet die API den Kanal mit `E_TIMEOUT`. Auf
  Ende-zu-Ende-Kanälen kopiert sie Noise-Nachricht 2 aus dessen GRANT hinein.
- **Beim Controller:** `tunnel.VerifyOpen` prüft das OPEN samt Client-Zertifikat
  (`session.VerifyClient`). Der Benutzer eines Kanals ist nur `Opened.Session.Cert().User`; das OPEN
  selbst binden nur der Prolog (Ende zu Ende) und die Unterschrift der Aufgabe. Eine Rolle mit
  `passwordToo` setzt die API bei der Anmeldung durch; an Controller geht kein Passwortbeweis, sie
  verlassen sich auf den Passkey-Beweis, den `session.VerifyClient` für solche Benutzer verlangt.
  Das Client-Zertifikat beweist den Benutzer nur zusammen mit dem Ende-zu-Ende-Handschlag
  (Schlüssel `dh`) oder einer Aufgabe (Schlüssel `sig`): Die API hält Zertifikat und Beweis jeder
  Sitzung und kann jedes anhängen. Auf Kanälen ohne beides berechtigt und protokolliert der
  Controller nicht nach ihm; die Kanäle ohne Benutzer (`core.WithoutUser`) tragen gar keins.

### Ende zu Ende

Alle Apps außer den Kern-Apps (`wire.CoreApp`) sprechen Ende zu Ende: Noise_KK zwischen Shell und
Controller, mit dem Schlüssel `dh` des Client-Zertifikats und dem Noise-Schlüssel des Controllers
aus der Vertrauensliste. Die Shell findet den Controller in `core.DesktopApp` (Feld `node`).

- **Prolog** (`noisep.E2EPrologue`):
  `cd/e2e/v1` 0x00 Controller-ID 0x00 App 0x00 Dienst 0x00 Aktion 0x00 SHA-256(params)
  SHA-256(task), beide Hashes als 32 rohe Byte. params und task sind die Werte der Felder `params`
  und `task` genau so, wie sie im OPEN stehen, jeweils von `{` bis `}`; fehlt ein Feld, wird der
  leere Text gehasht. Der Controller nimmt sie aus `Opened.Open.Params` und
  `Opened.Open.TaskBytes()`. Ein OPEN mit Aufgabe hat keine `params`; dann binden die Bytes der
  Aufgabe deren Parameter (`service.Call`).
- **Handschlag:** Nachricht 1 steht im OPEN (`e2e`), Nachricht 2 in der ersten GRANT der Seite, die
  den Kanal angenommen hat (diese GRANT hat dann 52 Byte). Fehlt der Handschlag dort oder steht
  einer in einer anderen GRANT, ist das `E_PROTOCOL`.
- **Innere Nachrichten:** Jede DATA-Nutzlast ist eine Noise-Transportnachricht; ihr Klartext beginnt
  mit einem Byte (`wire.E2E`, `wire.ParseE2E`): 1 = Daten (`wire.E2EData`, höchstens
  `wire.MaxE2EPlaintext` Byte samt diesem), 2 = Ende (`wire.E2EEnd`; von der Shell leer, vom
  Controller mit dem Ergebnis als CLOSE-JSON).
- **Ablauf:** Sofort nach Nachricht 2 schickt die Shell ihre erste innere Nachricht: Daten, leer,
  wenn noch keine Eingabe da ist, oder Eingabe und Ende. Der Controller startet den Dienst erst,
  wenn diese Nachricht entschlüsselt ist, und wartet darauf höchstens `wire.E2EFirstTimeout` (30)
  Sekunden. Ende von der Shell heißt „keine Eingabe mehr“; die Ausgabe des Controllers läuft danach
  weiter. Nach ihrem eigenen Ende schickt eine Seite keine innere Nachricht mehr (sonst
  `E_PROTOCOL`).
- **Abgeschnitten:** Kommt EOF oder CLOSE des Kanals vor dem Ende der Gegenseite, sind die Daten
  abgeschnitten: Fehler. EOF und CLOSE beenden nur den Transport.

### Kern-Apps und Aufgaben

- **Kern-Apps** (`cd.desktop`, `cd.users`, `cd.store`) haben keinen eigenen
  Ende-zu-Ende-Austausch; ihre DATA laufen ohne zweite Verschlüsselung in der Noise-Sitzung der
  Leitung. Wie Daten fließen, sagt `core.Action` (`Flow`, `MaxIn`):
  - `call` (`core.FlowCall`): Parameter im OPEN oder in der Aufgabe; der Öffner schickt sofort EOF.
    Das Ergebnis sind alle DATA bis zum EOF der Gegenseite. Aktionen ohne Ergebnis antworten `{}`.
    Beispiele: `core.json`.
  - `cd.store/refresh` (nur Admin, keine Parameter) ruft jeden Store sofort ab und antwortet wie
    `cd.store/sources` mit dem Stand danach. Die API ruft höchstens einmal je Minute ab; ein zweiter
    Aufruf in dieser Zeit bekommt den letzten Stand.
  - `in` (`core.FlowIn`): Der Öffner schickt höchstens `MaxIn` Byte, dann EOF; Ergebnis wie bei
    `call`.
  - `out` (`core.FlowOut`): Die API schickt Daten statt eines Ergebnisses; bei `ui` ein ui-tar in
    der einen Form, die der Kommentar in `store/ui.go` festlegt: `store.UIWriter` schreibt sie,
    `store.WalkUI` liest sie, alles andere wird abgelehnt.
  - `transfer` (`core.FlowTransfer`): API → Controller, ein Kopf `core.Transfer`
    (`core.WriteTransfer`, `core.ReadTransfer`), danach genau `size` Byte; Ergebnis wie bei `call`.
- **Wer öffnet:** Die Shell öffnet alle Aktionen des Dienstes `api` (mit Aufgabe nur, wo
  `task.Check` sie verlangt) und die Root-Aufgaben des Dienstes `controller` (`activate`,
  `deactivate`, `uninstall`, `delete-data`, `install`, `migrate`), diese immer mit Aufgabe
  (`core.ShellOpens`); `stage`, `license` und `cd.users/controller/trust` öffnet nur die API,
  ohne Benutzer, und lehnt ein OPEN der Shell dafür mit `E_FORBIDDEN` ab.
- **Entfernen läuft zu Ende** (`deactivate`, `uninstall`, `delete-data`): Hält der Controller die
  App, läuft das Entfernen zu Ende, auch wenn sein Kanal vorher endet, und spätestens nach
  `core.RemoveWait` (20 min) ist es vorbei. Wird es erst nach dem Ende des Kanals fertig oder
  bleibt es dann an einem Schritt stehen, sagt der Controller das den Verwaltern mit einer Notiz
  (`notify`, Feld `app`). Die Aktion noch einmal auszulösen bringt die Übersicht der API in Ordnung
  und setzt fort, wo das Entfernen stehen blieb (U46). Die API wartet auf die Antwort bis
  `core.RemoveWait` und einen kleinen Rand, auch wenn die Sitzung inzwischen endete, und schreibt
  danach Zeile und Protokoll mit einer eigenen Frist (U49).
- **`transfer` mit Aufgabe** (`activate`): Die Shell schickt nach der ersten GRANT sofort EOF und
  keine DATA (sonst `E_PROTOCOL`). Die API schreibt auf der Tunnel-Strecke selbst den Kopf
  `core.Transfer` und die Datei, dann EOF; dort gilt `MaxIn`. Ergebnis und CLOSE des Controllers
  gehen wie sonst zurück.
- **App-Kanäle:** Das Ergebnis ist die Ausgabe des Controllers bis zu seinem Ende (`wire.E2EEnd`).
- **Ergebnis nur mit Erfolg:** Ein Ergebnis gilt nur, wenn der Kanal mit CLOSE `ok` endet, auf
  Ende-zu-Ende-Kanälen mit einem Ende des Controllers mit `ok`. Sonst verwirft der Empfänger, was
  kam.
- **Grenze für Ergebnisse:** höchstens `wire.MaxCallResult` (8 MiB) für jedes Ergebnis nach Art von
  `call`, bei Kern-Apps wie bei Apps:
  - gemeint sind `call`, `in` und `transfer` der Kern-Aktionen und jede App-Aktion, die kein
    Datenstrom ist (ohne `stream` im Manifest);
  - wer mehr zu schicken hätte, beendet mit `E_TOOLARGE` (auf Ende-zu-Ende-Kanälen im Ende des
    Controllers);
  - durchsetzen muss es der Empfänger, der bei mehr den Kanal mit `E_TOOLARGE` schließt: die API
    für das Ergebnis eines Controllers auf einem Kern-App-Kanal, bevor sie es weitergibt; die Shell
    für die Ergebnisse der API und auf jedem Ende-zu-Ende-Kanal, dessen Klartext die API nicht
    sieht.
- **Grenze für Eingaben:** Was der Öffner bei `in` und was die API bei `transfer` schickt, begrenzt
  `MaxIn` (`core.Action`); der Empfänger schließt bei mehr ebenso mit `E_TOOLARGE`:
  - die API bei `cd.store/api/upload` (bis `store.MaxPackage`, 4 GiB), `cd.users/api/trust` und
    `cd.store/api/license`;
  - der Controller bei `cd.store/controller/activate` und `cd.store/controller/stage`
    (`transfer`) und bei `cd.users/controller/trust` und `cd.store/controller/license`.
- **Zeilen des Protokolls** (`cd.users/log`, `core.LogEntry`): `user` ist leer, `system`
  (`core.LogUserSystem`: ein Eintrag, den niemand bestellt hat), `-` oder eine Benutzer-ID. `app` ist
  leer, `-` oder eine App-ID. `action` und `node` sind leer, `-` oder ein Name. `result` ist `ok`,
  `-` oder ein Code in der Form, die der Vertrag für den Code im CLOSE nennt („Öffnen, Schließen,
  Freigabe“, P10), bekannt oder nicht. `-` (`core.LogDropped`) steht, wo die API einen Wert außerhalb
  der Grammatik verworfen hat; es ist weder ID noch Name noch Code und mit keinem echten Wert zu
  verwechseln. Die Shell nimmt alle diese Zeilen an und zeigt sie als Text. Eine Seite mit einer
  Zeile außerhalb dieser Grammatik lehnt sie als Ganzes ab; das gilt auch für eine unbekannte Art
  (`kind`), die Liste der Arten ist geschlossen.
- **Aufgaben:** Ein OPEN mit Aufgabe (`task`) hat keine eigenen Parameter; es gelten die der
  Aufgabe. Ob ein Kanal eine Aufgabe braucht, root ist oder kritisch, entscheidet `task.Check` mit
  einer Regel aus geprüften Daten, nie aus dem OPEN: `core.RuleFor` für Kern-Aktionen (ohne
  Parameter ist `activate` oder `uninstall` ein Fehler, denn ihre Parameter entscheiden),
  `store.RuleFor` aus dem Manifest einer App (root, wenn das Manifest `root` verlangt). Die API
  prüft eine Aufgabe, bevor sie sie an einen Controller weiterleitet, mit dem Ziel-Controller als
  `task.Input.Node`. Wer prüft, merkt sich die ID der Aufgabe bis zu ihrem Ablauf
  (`dbapi.OnceTask`).
- **Vertrauensliste an Controller:** Kanal `cd.users/controller/trust` (`in`). Die API schickt eine
  `session.TrustChain`; der Controller prüft sie (`session.ParseTrustChain`, `trust.Advance`) und
  antwortet mit `core.TrustResult` (seine neueste geprüfte Fassung) oder schließt mit `E_VERIFY`.
- **Ohne Benutzer** (`tunnel.Open` ohne `client` und `proof`, mit einem OPEN der API) öffnet die
  API nur, was `core.WithoutUser` nennt: `cd.users/controller/trust`,
  `cd.store/controller/stage`, `cd.store/controller/install`, `cd.store/controller/migrate` und
  `cd.store/controller/license`. `install` ohne Benutzer führt
  der Controller nur aus, wenn `core.Unattended` zustimmt: Es gibt eine Dauerfreigabe für das Ziel
  und den Schlüssel, der die Datei signiert hat, und die Version ist neuer als die installierte; ist
  nichts installiert, nie. Bei `system` gibt es keinen Versionsvergleich. Es zählen nur die
  signierten Dateien: Version und SHA-256 nimmt der Controller aus dem geprüften Release oder
  Katalogeintrag der Datei (dessen `seq` er geprüft hat) und lehnt Parameter ab, die davon
  abweichen, denn die Parameter eines Kanals ohne Benutzer sind nicht unterschrieben.
  `core.Unattended` sieht weder die Zeile der App noch den Katalog: Ein Ja heißt Dauerfreigabe
  und Version, nie schon die Erlaubnis zu installieren. Store und Rechte einer App prüft der
  Controller daneben selbst (`dbapi.App.Store`, `store.Granted`).
- **Lizenzen auf Controllern:** Die Lizenz einer Kauf-App kommt beim Aktivieren und bei Updates
  im Kopf der Übertragung (`core.Transfer`), eine erneuerte über `cd.store/controller/license`
  (`in`, Parameter `app`, Inhalt der Umschlag der Lizenz, Ergebnis `core.LicenseResult`).
  - Der Controller prüft sie mit `store.VerifyLicenseFor`: Unterschrift des Stores, aus dem die
    App aktiviert wurde, die Installation seiner Vertrauensliste, die App und die Form. Nur die
    API prüft, ob der Inhaltsschlüssel für den Schlüssel der Installation verpackt ist (sie allein
    kann ihn auspacken), und die Zahl der Benutzer.
  - Er behält je App die neueste (`issued`). Ist sie nach `store.License.State` abgelaufen (Ablauf
    plus Übergangsfrist), stoppt er die Dienste der App, startet keine mehr (auch nicht nach einem
    Neustart), lehnt Kanäle zu ihr mit `E_LICENSE` ab und meldet `unlicensed`. Kommt eine gültige,
    startet er sie wieder. Die Daten bleiben.
  - Die API schickt die neueste Lizenz jeder Kauf-App an jeden Controller, auf dem die App läuft:
    nach jeder neuen Lizenz und nach jedem Tunnelaufbau.
- **Oberflächen:** Eine App-Oberfläche führt die Shell erst aus, wenn ihr ui-tar zu einer
  signierten Prüfsumme passt. Die Prüfsumme ist SHA-256 des kanonischen ui-tar (`store.PackageUI`:
  die Dateien unter `ui/` in der Reihenfolge des Pakets, mit `store.UIWriter` geschrieben, ohne
  Ordner). Sie steht im Katalog je Version (`ui`, vom Store signiert) und in `activate` (`ui`, vom
  Admin signiert); der Controller vergleicht sie beim Aktivieren und Installieren. Den Beweis holt
  die Shell mit `cd.desktop/ui-proof` (`core.UIProof`) und prüft ihn wie `core.VerifyUIProof`;
  dann lädt sie `cd.desktop/ui` ganz, vergleicht SHA-256 und liest es erst danach nach den Regeln
  von `store.WalkUI`. Geprüfte Prüfsummen merkt sie sich je App und Version, Kataloge je Store und
  `seq`. Nach jeder neuen Fassung der Vertrauensliste prüft sie die Beweise neu, vor allem die
  hochgeladener Apps: Ein Store oder der Schlüssel eines Admins kann darin fehlen. Die erste Seite
  nennt `core.DesktopApp.Entry` (aus `ui.entry` des Manifests); sie ist nicht signiert und wählt
  nur unter den Dateien des geprüften ui-tar; eine Seite, die dort fehlt, startet die Shell nicht.
  - Für eine Store-App bürgt jeder Store der Vertrauensliste, dessen geprüfter Katalog App, Version
    und Prüfsumme führt. Grenze: Eine übernommene API kann zusammen mit einem feindlichen Store, den
    der Admin eingetragen hat, einer App eines anderen Stores eine fremde Oberfläche unterschieben.
    Stores trägt man deshalb nur ein, wenn man ihnen so weit traut wie der Software von dort.
  - Welche signierte Version einer Oberfläche die Shell ausführt, entscheidet die API: etwa eine
    ältere, die ein Store oder Admin einmal signiert hat, oder die Version, zu der ein Controller
    nach einem gescheiterten Update zurückgekehrt ist. Eine Oberfläche, die niemand für diese App
    signiert hat, kann sie der Shell nicht unterschieben.
  - Der Beweis einer hochgeladenen App gilt ohne Zeitprüfung, aber nur, solange Schlüssel und
    Root-Recht des Admins, der sie aktiviert hat, in der Vertrauensliste stehen. Nach einem Wechsel
    dieses Schlüssels muss die App neu aktiviert werden.
  - Eine Oberfläche bleibt klein: höchstens `store.MaxUIFile` (16 MiB) je Datei und
    `store.MaxUITotal` (64 MiB) im ganzen ui-tar, während ein Paket bis `store.MaxPackage` (4 GiB)
    haben darf. Das bleibt mit Absicht so: Die Shell hält jede geöffnete Oberfläche ganz im
    Speicher und hasht sie in einem Zug; acht Apps mit je 16 MiB kosten den Browser 209 MiB, mit
    je 64 MiB 1089 MiB (Messung M2, `docs/messungen-m1-m3.md`).
- **Migrationen** (`cd.store/controller/migrate`, P7 (a)): Parameter wie `install` mit `target`
  `cd-api`, `version` und `sha256` der bereitgelegten Datei. Nur ein Controller mit Rolle `db`
  (`config.Controller.Migrate`) führt sie aus, mit denselben Wänden wie `install` (ohne Benutzer
  nur mit Dauerfreigabe für `cd-api` und den Schlüssel, der die Datei signiert hat), aber ohne
  Versionsvergleich: `cd-api` muss auf einem Datenbankserver nicht installiert sein. Er packt
  `cd-api` aus dem bereitgelegten Release-Archiv aus (dasselbe Auspacken wie `install`, mit der
  SHA-256 des ganzen Archivs gegen die signierte Zeile in derselben Lesung), startet es ohne
  Shell als `cd-api migrate -node <Knoten>`, löscht danach alles Ausgepackte und gibt den Zugang
  `migrate` nur über die Standardeingabe (`config.MarshalMigrate`, gelesen mit
  `config.ParseMigrate`). Die API mit `dbapi.LockUpdate`
  schickt `migrate` vor jeder Installation von `cd-api`; scheitert sie, wird keine API angefasst.
- **Updates per Klick, Dauerfreigaben:** `cd.store/updates` hat eine Zeile je Ziel und Controller
  (`core.UpdateInfo`). Ein Update per Klick ist je Controller eine Root-Aufgabe `install` mit
  `target`, `version` = `available` und `sha256` der Zeile (gesetzt, sobald `state` `downloaded`
  ist; bei `system` nur `target`). Bei MariaDB kommt vor dem ersten `install` von `cd-api` die
  Root-Aufgabe `migrate` an den Knoten der Zeile mit `migrate: true` (die bereitgelegte `cd-api`
  auf dem Migrationsknoten, mit deren `version` und `sha256`), `install` erst, wenn sie mit `ok`
  endete. Ist kein Migrationsknoten verbunden, stehen die Zeilen von `cd-api` auf `needsmigration`
  (`core.UpdateNeedsMigration`): kein Update per Klick. Eine Dauerfreigabe für einen CirroDesk-Teil nennt den Release-Schlüssel
  aus Fassung 1 (bei der Ersteinrichtung aus `session.SetupInfo`) oder aus den bestehenden
  Dauerfreigaben, für eine App den Schlüssel ihres Stores aus der geprüften Vertrauensliste; `key`
  der Zeile dient nur Anzeige und Abgleich (Regel „Selbst rechnen“). Controller prüfen Releases nur
  mit ihrem eigenen Release-Schlüssel. Gespeichert ist je Ziel nur die Einstellung (Modus und
  Zeitfenster, `core.UpdateSetting` unter `dbapi.SettingUpdate`); die Zeilen rechnet die API aus.
  Ein Update bekommt nie mehr Rechte als die App beim Aktivieren (`store.Granted` mit
  `dbapi.App.Grants`) und kommt nur aus dem Katalog ihres Stores (`dbapi.App.Store`). Verlangt eine
  neue Version mehr, steht ihre Zeile auf `needsgrants` (`store.UpdateNeedsGrants`): kein Update
  per Klick, keins automatisch; der Admin aktiviert die neue Version mit den neuen Rechten
  (`activate`, `grants` = die `needs` aus dem geprüften Katalog). Diese `needs` im Katalog sind
  nur eine Kopie für Anzeige und Angebot und nie die Grundlage: Was eine App darf, prüfen API
  (beim Aktivieren) und Controller (beim Installieren) mit `store.Granted` gegen die `needs` im
  Manifest des Pakets.

### Sicherung (V8)

Entwurf: `docs/superpowers/specs/2026-12-06-sicherung-oberflaeche.md`. Jeder Rechner sichert sich
selbst: der Controller nach `/var/backups/cd/controller/<Lauf>/`, eine API mit SQLite nach
`/var/backups/cd/api/<Lauf>/`. Ein Lauf heißt nach seiner Startzeit in UTC
(`backup.RunLayout`, `2026-12-06T121000Z`); der Name ist nie ein Pfad (`backup.ValidRun`).

- **Datei eines Teils** (`backup.FileOf`: `state.cdb`, `mariadb.cdb`, `api.cdb`,
  `app-<App-ID>.cdb`): `CDBACKUP`, 2 Byte Länge des Kopfs (big endian), Kopf als JSON
  (`backup.Header`: `version` 1, `node` nach `wire.ValidName`, `part` = `state`, `mariadb`, `api`
  oder `app:<App-ID>`, `run`, bei Apps `appVersion`, `iv` 16 Byte base64url), Geheimtext
  (AES-256-CTR), am Ende 32 Byte HMAC-SHA256 über alles davor.
- **Schlüssel:** `backup.Derive` per HKDF-SHA256 aus dem Geheimnis des Rechners (Controller: `dbKey`,
  API: Schlüssel ihrer SQLite; mindestens 32 Byte), ohne Salz: `cd/backup/v1/enc` und
  `cd/backup/v1/mac` je 32 Byte, `cd/backup/v1/id` 8 Byte als Schlüsselkennung (hex). Kein Schlüssel
  verlässt den Rechner.
- **Lesen in zwei Durchgängen** (`backup.Open`): erst die Marke über die ganze Datei (`hmac.Equal`),
  dann vergleicht der Aufrufer jedes Feld des Kopfs mit der Anfrage (`Header.Same`), dann
  entschlüsseln mit erneut gerechneter Marke. Weicht sie ab (`backup.ErrChanged`), verwirft der
  Aufrufer alles, was der zweite Durchgang geliefert hat.
- **Inhaltsliste** `inhalt.json`: `{"index": <backup.Index>, "mac": "<hex>"}`, Marke über die Bytes
  von `index` wie gespeichert, mit dem Präfix `CDINDEX\x00`. Sie wird als Letztes geschrieben
  (temporär, dann umbenannt). Nur ein Lauf mit gültiger Liste unter den Schlüsseln dieses Rechners
  ist vollständig; nur solche zählen Liste und Aufbewahrung. Je App stehen `uid`, `gid`, `subuid`,
  `subgid` darin, damit ein neuer Rechner die Besitzer umschreiben kann.
- **Kern-App `cd.backup`**, nur Rolle `admin`: `controller/backup`, `controller/list` und
  `controller/restore-app` (Parameter `core.RestoreAppParams`) sind Root-Aufgaben,
  `restore-app` ist immer kritisch (`core.Critical`); `api/backup` und `api/list` für die SQLite der
  API. `backup` antwortet sofort mit `core.BackupStarted`; wie der Auftrag endet, sagt `list`
  (`core.BackupList`).

## Prüfen

```bash
go test ./shared/...
tools/check.sh
```
