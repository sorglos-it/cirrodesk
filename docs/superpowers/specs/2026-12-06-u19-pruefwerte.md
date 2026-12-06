# CirroDesk – Abwägung U19: Passwort-Prüfwerte in der Vertrauensliste

**Stand:** 06.12.2026 · **Status:** entschieden am 06.12.2026 vom Koordinator: **B + A**, C bis G abgelehnt
mit den Gründen unten. Gebaut im selben Zweig: die Regel in `apps/web/public/assets/js/auth/password.js`
(nur beim Setzen eines Passworts, nie bei der Anmeldung) und die berichtigten Sätze in Entwurf 4.5
und `shared/README.md`. Beim Bauen gefunden: Das Webinterface hat **keinen Weg, TOTP einzuschalten**
(die Aktionen `cd.desktop/api/totp-*` ruft keine Oberfläche). Der TOTP-Hinweis aus B.2 kommt deshalb
erst mit dieser Oberfläche, in einem eigenen PR (Entscheidung des Koordinators, 06.12.2026).
**Befund:** `docs/was-fehlt.md`, „Neu beim Entscheiden gefunden (20.11.2026)“, U19.
**Bezug:** Entscheidung zu U18 vom 20.11.2026 („erst beweisen, dann prüfen, wem“), Protokoll des
Entwurfs `2026-09-19-ngc-kern-design.md`, Abschnitt 6; Passwortschlüssel dort in Abschnitt 4.5.

---

## 0. Das Ergebnis in fünf Sätzen

1. Der Befund stimmt und ist größer als beschrieben: Jede Sitzung bekommt mit `GET /api/v1/trust?from=1`
   **alle** Fassungen seit der Einrichtung, also die öffentlichen Passwortschlüssel jedes Kontos, auch
   die alten, und dazu die Unterschriften aller Fassungen. Jede dieser Unterschriften ist selbst ein
   Prüfwert für das Passwort ihres Unterzeichners.
2. Ein Rateversuch kostet ein Argon2id mit den echten Parametern (64 MiB, t=3, p=1): **gemessen 225–236 ms
   auf einem Kern, 42,6 Versuche/s mit 32 Kernen** auf einer voll ausgelasteten Maschine. Online lässt
   die Sperre rechnerisch etwa 12 Versuche je Stunde und Name zu; offline sind es hier rund 153 000.
3. Herausfiltern geht nicht: Die Unterschriften decken die ganzen Bytes jeder Fassung, und jeder Browser
   prüft die Kette selbst ab seinem Anker — das ist der Kern der U18-Entscheidung.
4. Eine echte Behebung (Festlegungen statt Schlüssel in der Liste, oder ein serverseitiges Geheimnis
   über eine OPRF) ist eine große Vertragsänderung mit neuer Kryptografie in Go und im Browser, und sie
   hilft bestehenden Anlagen nicht, weil die alten Fassungen die alten Prüfwerte für immer tragen.
5. **Empfehlung:** so lassen und das Raten aussichtslos machen — eine Passwortregel im Browser an den
   zwei Stellen, die einen Passwortschlüssel erzeugen, der Hinweis auf TOTP neben dem auf Passkeys, und
   die Sätze im Entwurf, die heute etwas anderes versprechen, berichtigen (Abschnitt 4).

---

## 1. Der Angriff genau

### 1.1 Was offenliegt

| Was | Wo | Wer bekommt es |
|---|---|---|
| Öffentlicher Passwortschlüssel (`pub`, 32 Byte Ed25519) und KDF (`kdf`: Salz, m, t, p) jedes Passwortkontos | `shared/proof/proof.go:113` (`UserKey`), in jeder Fassung `trust.List.Users[].Keys` | jede Sitzung, über `apps/server-api/classes/login/trust.go:31` (nur `h.Live`, keine Rolle) |
| Dasselbe für **alte** Schlüssel: jede Fassung seit Nummer 1 | `state.Chain` (`apps/server-api/classes/state/trust.go:594`) gibt ab jedem `from >= 1` aus | jede Sitzung, `from=1` |
| Unterschrift jeder Fassung (`Signed.Proof.Sig`) | `shared/trust/trust.go:314` (`verifySigner`): unterschrieben mit einem Schlüssel der Fassung davor | jede Sitzung |
| Salz und Parameter für einen Namen | `login/start`, `shared/session/session.go:376` (`Challenge`) | jeder, ohne Sitzung (erfundene Antwort für unbekannte Namen) |
| Anmeldebeweis (Unterschrift über die Client-Bescheinigung) | `web/auth/login.js`, U18 | die Gegenstelle der Anmeldung, auch eine ungeprüfte |

**Warum die Unterschriften zählen.** Ed25519 ist deterministisch. Wer ein Passwort rät, leitet daraus
den privaten Schlüssel ab, unterschreibt die bekannte Nachricht `sign.Message(purpose, payload)` und
vergleicht mit der Unterschrift in der Kette — oder prüft sie mit dem abgeleiteten öffentlichen Schlüssel.
Dafür braucht er den Schlüssel aus der Liste gar nicht. Unterzeichner sind die Admins (jede Änderung)
und jeder Benutzer, der seine eigenen Schlüssel ändert (`onlyOwnKeys`, `trust.go:304`), etwa beim
Hinzufügen eines Passkeys; er unterschreibt mit seinem **gültigen** Passwortschlüssel.

Das Salz aus `login/start` allein ist kein Prüfwert: Ohne `pub` oder eine Unterschrift kann niemand
einen geratenen Schlüssel vergleichen. Der Login-Weg ohne Sitzung bleibt also dicht.

### 1.2 Wer angreifen kann

- **Jeder angemeldete Benutzer**, jede Rolle, auch ohne Admin-Recht. Es reicht ein Konto, das ein
  Admin einem Familienmitglied, Gast oder Mitarbeiter gegeben hat.
- Wer eine Sitzung übernimmt (gestohlenes Gerät, ein Fehler im Webinterface).
- Eine ungeprüfte Gegenstelle bei der Anmeldung bekommt den Beweis des einen Benutzers, der sich gerade
  anmeldet (U18, am 20.11. als gewollt entschieden; Apache leitet nur an Knoten der Liste weiter).
- Nicht U19, aber dieselbe Klasse: Wer die Datenbank, eine Sicherung oder einen Controller-Rechner liest,
  hat die Liste ebenfalls. Das ist der übliche Fall „Passwort-Hashes in der Datenbank“ und hier
  hinzunehmen, denn API und Controller brauchen die Schlüssel zum Prüfen.

### 1.3 Ablauf

1. Anmelden, `GET /api/v1/trust?from=1` holen (ein Aufruf, `session.MaxChain` begrenzt die Antwort).
2. Je Passwortkonto `kdf` und `pub` ablesen, dazu je Fassung die Unterschrift und ihren Unterzeichner.
3. Offline je Kandidat: NFC, `Argon2id(Kandidat, Salz, t, m, p, 32)`, Ed25519-Schlüssel aus dem Seed,
   mit `pub` vergleichen. Keine Sperre, kein Protokoll, kein Netz.

### 1.4 Was ein Treffer bringt

| Konto | Folge eines geratenen Passworts |
|---|---|
| nur Passwort, ohne TOTP | Anmeldung als dieser Benutzer. Ist er Admin: neue Fassungen der Liste über seine Sitzung (`cd.users/api/trust` verlangt Admin, `shared/core/core.go:143`), Root auf jedem Controller, der ihn zulässt — die ganze Anlage. |
| Passwort mit TOTP | Anmeldung scheitert an TOTP (das Geheimnis liegt verschlüsselt in der Datenbank, nicht in der Liste). Bleibt: das Passwort ist bekannt (Wiederverwendung anderswo) und ein Faktor gefallen. |
| Passkey und Passwort (`passwordToo`) | Anmeldung braucht den Passkey zusätzlich; sonst wie oben. |
| nur Passkey | nicht betroffen. |
| altes Passwort (Schlüssel nicht mehr in der neuesten Fassung) | keine Anmeldung mehr, nur Wiederverwendung. |

Nicht geprüft: ob es außer der Anmeldung einen Weg gibt, auf dem allein die Unterschrift des
Passwortschlüssels genügt, also TOTP nicht greift. Nach Entwurf 4.5 zeichnet die API das
Sitzungszertifikat erst nach TOTP; der Weg über `cd.users/api/trust` braucht eine Admin-Sitzung.

### 1.5 Kosten je Versuch, gemessen

Gemessen am 06.12.2026 mit `proof.DeriveKey` aus dem Vertrag (Go 1.27.4, vendored
`golang.org/x/crypto/argon2`), Standardwerte `m=65536 KiB, t=3, p=1`. Maschine: AMD Ryzen Threadripper
3990X, 64 Kerne, 128 GiB, **CPU-Last 100 % durch andere Sitzungen** — die Zahlen sind deshalb eine
Untergrenze dessen, was ein Angreifer auf derselben Hardware schafft. Programm im Anhang.

| Arbeiter | Versuche | Zeit | Versuche/s | ms je Versuch und Arbeiter |
|---:|---:|---:|---:|---:|
| 1 | 10 | 2,362 s | 4,2 | 236 |
| 1 | 10 | 2,251 s | 4,4 | 225 |
| 4 | 24 | 2,196 s | 10,9 | 366 |
| 8 | 48 | 2,568 s | 18,7 | 428 |
| 16 | 96 | 3,460 s | 27,7 | 577 |
| 32 | 192 | 4,509 s | 42,6 | 752 |

Der Browser braucht für dieselbe Ableitung etwa eine Sekunde (`web/auth/argon2-worker.js`, JavaScript);
ein Angreifer nimmt nativen Code. **Nicht gemessen:** Grafikkarten und ein unbelasteter Rechner.

**Zum Vergleich online:** Die Sperre (`apps/server-api/classes/lock/lock.go:23`) lässt zwei Fehlversuche
frei und verdoppelt dann die Wartezeit von 1 s bis 300 s. Im Dauerzustand sind das rechnerisch etwa
12 Versuche je Stunde und Name. Offline sind es hier 42,6 × 3600 ≈ 153 000 je Stunde, gut 10⁴-mal mehr.

**Was das heißt** (Raumgröße geteilt durch Rate; die Rate 10⁴/s ist eine **Annahme** für einen
Angreifer mit mehreren Rechnern oder Grafikkarten, nicht gemessen):

| Passwort | Kandidaten | bei 42,6/s (gemessen) | bei 10⁴/s (Annahme) |
|---|---:|---:|---:|
| unter den 10⁶ häufigsten | 10⁶ | 6,5 Stunden | 100 s |
| 8 zufällige Kleinbuchstaben | 2,1 · 10¹¹ | 156 Jahre | 242 Tage |
| 4 zufällige Wörter aus 7776 | 3,7 · 10¹⁵ | 2,7 Mio. Jahre | 11 600 Jahre |
| 12 zufällige Kleinbuchstaben | 9,5 · 10¹⁶ | 71 Mio. Jahre | 300 000 Jahre |

Gefährdet sind also **schwache und häufige Passwörter**, nicht gute. Heute verlangt das Webinterface
nichts: `web/auth/setup.js:87-88` prüft beim ersten Admin nur „leer“ und „verschieden“, `web/apps/users.js:855`
beim neuen Benutzer nichts. Ein Admin mit dem Passwort `a` ist möglich.

### 1.6 Warum man die Prüfwerte nicht einfach weglassen kann

- Jede Fassung ist über ihre ganzen Bytes unterschrieben (`trust.Signed`). Eine Fassung ohne `pub`
  wäre eine andere Fassung und ließe sich nicht mehr prüfen.
- Jeder Browser prüft die Kette ab seinem Anker selbst (`verifyAPI` nach `loginFinish`) und findet darin
  den API-Knoten, mit dem er spricht. Das ist die Grundlage der U18-Entscheidung und gilt für jede Rolle.
- Wer seine eigenen Schlüssel ändert (Passkey hinzufügen), baut die nächste Fassung im Browser aus der
  ganzen Liste und unterschreibt sie; dazu braucht er alle Bytes.
- Die Unterschriften der Kette sind Prüfwerte, auch wenn kein `pub` dabei wäre (1.1).

---

## 2. Optionen

### A. So lassen und nur aufschreiben

Entwurf und Vertrag sagen klar: Der öffentliche Passwortschlüssel ist für jeden Angemeldeten lesbar und
taugt zum Offline-Raten.

- **Vertrag, Liste, Anmeldung, bestehende Anlagen:** unverändert.
- **Sicherheit:** keine Verbesserung; schwache Passwörter bleiben in Stunden ratbar.
- **Stabilität:** kein Risiko.

### B. Raten aussichtslos machen: Passwortregel und Hinweise (ohne Vertrag)

1. **Passwortregel im Browser** an den beiden Stellen, die einen Passwortschlüssel erzeugen:
   `web/auth/setup.js` (erster Admin) und `web/apps/users.js` (neuer Benutzer). Vorschlag: mindestens
   **12 Zeichen** (Unicode-Codepunkte nach NFC, so wie abgeleitet wird) und nicht gleich dem
   Anmeldenamen. Die API kann das nicht prüfen, sie sieht das Passwort nie — die Regel schützt den, der
   sie befolgt, und wer sie mit einem veränderten Browser umgeht, schadet nur dem eigenen Konto.
   Bezugsgröße: NIST SP 800-63B-4 verlangt nach meinem Stand mindestens 15 Zeichen für ein Passwort als
   einzigen Faktor und 8 mit zweitem Faktor; 12 liegt dazwischen, weil TOTP hier zuschaltbar ist und
   nicht Pflicht.
2. **Hinweis auf TOTP** für Passwortkonten ohne TOTP, neben dem schon vorhandenen Hinweis auf Passkeys
   (`boot.passkeyhint`). Kein Zwang.
3. **Entwurf berichtigen:** 4.5 sagt „die API kennt nur dessen öffentlichen Teil“ — richtig ist: jede
   Sitzung kennt ihn, und er ist ein Prüfwert wie ein Passwort-Hash. Dazu im Vertrag
   (`shared/README.md`, Abschnitt zum Passwortschlüssel) ein Satz mit derselben Aussage.

- **Vertrag:** nur ein erklärender Satz, keine Form ändert sich. **Liste:** unverändert.
  **Anmeldung:** unverändert. **Bestehende Anlagen:** schon gesetzte schwache Passwörter bleiben; die
  Regel greift für jeden neuen Schlüssel. Ein Passwortwechsel für sich selbst existiert noch nicht;
  wer ihn baut, nimmt die Regel mit.
- **Sicherheit:** schneidet genau den gefährdeten Teil ab (Tabelle 1.5). Gute Passwörter waren schon
  sicher.
- **Stabilität:** nur Webinterface, nur neue Eingaben. Ein bestehendes Konto kann sich weiter anmelden.
- **Aufwand:** klein (zwei Prüfungen, Meldungen, Fälle in `apps/web/tests`).

### C. Prüfwerte nur an Berechtigte (Kette nur für Admins)

- **Folgen:** Ein Browser ohne Admin-Rolle könnte nicht mehr prüfen, mit welcher API er spricht — das
  nimmt der U18-Entscheidung ihren Grund. Benutzer könnten keinen eigenen Passkey mehr eintragen
  (dafür bauen sie die nächste Fassung). Admins sähen weiter alles, aber ein Admin kann ohnehin jedes
  Konto ändern.
- **Sicherheit:** schützt vor Nicht-Admins. **Stabilität:** bricht zwei gebaute Abläufe.
- **Ergebnis:** nicht empfohlen.

### D. Getrennte Liste: Festlegung statt Schlüssel in der Vertrauensliste

Die Liste trägt je Passwortschlüssel nur `commit = SHA-256(r ‖ pub)` mit einem zufälligen `r` (≥ 128 Bit);
`pub` und `r` liegen in einem Schlüsselblatt, das nur API und Controller bekommen. Die Schlüssel-ID
käme aus der Festlegung (heute ist sie `SHA-256(pub)[:16]` und damit selbst ein Prüfwert).

- **Vertrag:** neue Form von `proof.UserKey` und `trust.Signed` (der Unterzeichner muss `pub` und `r`
  mitliefern, sonst kann der Browser die Kette nicht prüfen), neue Prüfvektoren, Go und JavaScript.
- **Liste:** neue Fassungsform; Controller brauchen das Schlüsselblatt zusätzlich.
- **Anmeldung:** unverändert in der Form, aber die API prüft gegen das Schlüsselblatt.
- **Bestehende Anlagen:** Die alten Fassungen tragen `pub` für immer und werden ab `from=1` ausgeliefert.
  Hilft also erst nach einem Passwortwechsel aller Benutzer **und** einem neuen Anker aller Browser.
- **Sicherheit, Rest:** Unterzeichner bleiben ratbar (ihre Unterschriften und `pub` gehen mit der
  Fassung hinaus): alle Admins und jeder, der einen Passkey einträgt.
- **Ergebnis:** großer Umbau mit großem Rest. Nicht empfohlen.

### E. Serverseitiges Geheimnis (OPRF, wie OPAQUE)

Der Browser leitet nicht mehr aus dem Passwort allein ab, sondern aus `OPRF_k(Passwort)`; `k` kennen
nur die API-Server, der Browser fragt blind an. Dann ist jeder Prüfwert offline wertlos — `pub`,
Unterschriften, U18-Beweise — und jedes Raten wird ein Online-Versuch unter der Sperre.

- **Vertrag:** neuer Ablauf vor dem Ableiten (eine Runde mehr in `login/start`), neue Kryptografie:
  Go hat sie nicht in der Standardbibliothek (vendored ist nur `filippo.io/edwards25519`, kein
  ristretto255/OPRF), das Webinterface auch nicht (Web Crypto bietet keine Punktarithmetik). Beides wäre
  ein neues Fremdmodul mit Anfrage beim Koordinator, oder selbst gebaut — das verbietet `CLAUDE.md`.
- **Anmeldung:** jede Passwortanmeldung braucht eine erreichbare API mit `k`. Mehrere API-Server teilen
  `k` (wie heute den Challenge-Schlüssel). **Geht `k` verloren, kann sich kein Passwortkonto mehr
  anmelden** — ein neuer Ausfallpunkt, der bis in den Recovery-Modus reicht.
- **Bestehende Anlagen:** Umstieg ginge beim nächsten Anmelden (neuer Schlüssel, mit dem alten
  unterschrieben, `onlyOwnKeys`), aber ohne Passwortwechsel bleibt der alte `pub` **desselben**
  Passworts in der Geschichte — gleiches Problem wie bei D.
- **Ergebnis:** die einzige vollständige Behebung, aber Stabilität und Aufwand sprechen jetzt dagegen.

### F. Teurere Ableitung (höhere Argon2-Parameter)

- Linearer Gewinn: m=256 MiB macht jeden Versuch etwa viermal teurer, auch für den Browser (dann etwa
  vier Sekunden je Anmeldung, auf Telefonen 256 MiB Arbeitsspeicher). Der Vertrag erlaubt es schon
  (`MaxMemKiB = 1 GiB`), bestehende Schlüssel behalten ihre Parameter.
- Verschiebt die Tabelle 1.5 um den Faktor 4; ein Passwort unter den 10⁶ häufigsten fällt dann in
  einem Tag statt in 6,5 Stunden. **Nicht empfohlen** (Leistung für wenig Sicherheit).

### G. TOTP für Passwort-Admins erzwingen

- Ein Treffer auf ein Admin-Passwort brächte dann keine Anmeldung mehr.
- **Bestehende Anlagen:** Ein Admin ohne TOTP wäre nach dem Update ausgesperrt, solange es keinen
  Weg gibt, TOTP vor der ersten Anmeldung einzurichten. **Nicht empfohlen** (Stabilität); der Hinweis
  aus B.2 leistet den ungefährlichen Teil davon.

---

## 3. Bewertung nach der Rangfolge

| Option | Stabilität | Sicherheit | Leistung | Vertrag | bestehende Anlagen |
|---|---|---|---|---|---|
| A so lassen | ✓ | – | ✓ | – | – |
| **B Regel + Hinweise** | ✓ | schließt die schwachen Passwörter aus | ✓ | ein Satz | ab dem nächsten neuen Schlüssel |
| C Kette nur für Admins | bricht U18-Prüfung und Passkey-Eintrag | gegen Nicht-Admins | ✓ | ja | sofort |
| D Festlegung + Schlüsselblatt | großer Umbau | Rest: alle Unterzeichner | ✓ | groß | erst nach Wechsel aller Passwörter und Anker |
| E OPRF | neuer Ausfallpunkt `k` | vollständig | eine Runde mehr | groß, neues Fremdmodul | wie D |
| F teurere Ableitung | ✓ | Faktor 4 | Anmeldung ×4 | – | nur neue Schlüssel |
| G TOTP erzwingen | sperrt Admins ohne TOTP aus | für Admins vollständig | ✓ | – | Bruch |

---

## 4. Empfehlung

**B, zusammen mit dem Aufschreiben aus A.** Das ist der einzige Weg, der nichts Gebautes bricht und den
tatsächlich gefährdeten Teil abschneidet. Was ein Angemeldeter danach noch raten kann, sind Passwörter
von mindestens 12 Zeichen. Gut gewählte davon hält nach Tabelle 1.5 auch ein großer Angreifer aus; ein
12 Zeichen langes Allerweltspasswort hält die Regel nicht ab, dafür sind TOTP und Passkey da.

**Bauumfang (Welle 2, ein Strang, Web und Doku):**

1. `apps/web/public/assets/js/auth/setup.js` und `apps/web/public/assets/js/apps/users.js`: Passwortregel
   (mindestens 12 Codepunkte nach NFC, nicht gleich dem Anmeldenamen), deutsche Meldungen in
   `shell/lang.js`, Fälle in `apps/web/tests` für beide Formulare (zu kurz, gleich dem Namen, genau 12,
   Zeichen außerhalb von ASCII). Die Regel steht an einer Stelle (`contracts/proof.js` oder eine kleine
   eigene Funktion), beide Formulare fragen sie.
2. Hinweis auf TOTP für Passwortkonten ohne TOTP, neben `boot.passkeyhint`.
3. Entwurf 4.5 und `shared/README.md` (Abschnitt Passwortschlüssel): der berichtigte Satz aus B.3;
   `docs/was-fehlt.md` U19 auf „entschieden“ (macht der Koordinator).

**Für das Protokoll (Vorschlag):** „U19: Der öffentliche Passwortschlüssel und jede Unterschrift der
Vertrauensliste sind für jede Sitzung lesbar und taugen zum Offline-Raten (gemessen 4,3 Versuche/s je
Kern, 42,6/s mit 32 Kernen). So gewollt: Herausfiltern geht nicht, weil jeder Browser die Kette selbst
prüft (U18); Festlegungen oder eine OPRF wären große Vertragsänderungen mit neuer Kryptografie und
einem neuen Ausfallpunkt und hülfen bestehenden Anlagen nicht, weil die alten Fassungen die Prüfwerte
behalten (Stabilität vor Sicherheit). Stattdessen verlangt das Webinterface Passwörter ab 12 Zeichen
und rät zu TOTP und Passkeys.“

**Wieder vorlegen,** wenn eine dieser Bedingungen eintritt: Anlagen mit vielen fremden Konten (Gäste,
Kunden) werden ein Ziel; ein Passwortwechsel und ein Ankerwechsel für alle Browser kommen ohnehin; ein
geprüftes OPRF-Modul für Go und Browser steht zur Verfügung. Dann ist E der Weg, nicht D.

---

## 5. Was nicht geprüft ist

- Grafikkarten-Raten und ein unbelasteter Rechner (1.5).
- Ob es neben der Anmeldung einen Pfad gibt, auf dem die Unterschrift des Passwortschlüssels allein
  genügt und TOTP nicht greift (1.4).
- Ob andere Kanäle als die Kette den Sitzungen Beweise fremder Benutzer zeigen (Aufgaben,
  Bestätigungen, Protokoll). Die Kette allein reicht für den Angriff; weitere Quellen ändern die
  Empfehlung nicht.

---

## Anhang: Messprogramm

Im Modul des Repos ausgeführt (`go run` aus einem Ordner, der mit `_` beginnt, danach gelöscht):

```go
package main

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/sorglos-it/cirrodesk/shared/proof"
)

func main() {
	k := proof.KDF{Alg: proof.KDFArgon2id, Salt: make([]byte, proof.SaltSize),
		MemKiB: proof.DefaultMemKiB, Time: proof.DefaultTime, Par: proof.DefaultPar}
	fmt.Println("cpus", runtime.NumCPU(), "params m", k.MemKiB, "t", k.Time, "p", k.Par)
	for _, w := range []int{1, 1, 4, 8, 16, 32} {
		per := 6
		if w == 1 {
			per = 10
		}
		var wg sync.WaitGroup
		start := time.Now()
		for i := 0; i < w; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				for j := 0; j < per; j++ {
					proof.DeriveKey([]byte(fmt.Sprintf("guess-%d-%d", i, j)), k)
				}
			}(i)
		}
		wg.Wait()
		d := time.Since(start)
		n := w * per
		fmt.Printf("workers %2d: %3d guesses in %v -> %.1f guesses/s, %.0f ms per guess per worker\n",
			w, n, d.Round(time.Millisecond), float64(n)/d.Seconds(), d.Seconds()*1000/float64(per))
	}
}
```
