# Der Vertrauensanker außerhalb der Datenbank (A29)

Stand 06.12.2026. Entschieden am 20.11.2026 (Entscheidungsprotokoll des Entwurfs, Zeile A29).

## Worum es geht

Neben der Datenbank liegt auf jedem Server `/etc/cd/trust-anchor.json` (`config.AnchorFile`):
Fassung und Hash einer Fassung der Vertrauensliste. Liegt die Datei da, öffnet die API nur eine
Kette, die bei dieser Fassung beginnt (`state.anchorFor`). Wer nur die Datenbank schreiben kann,
dreht die Liste damit nicht unbemerkt zurück und schneidet sie nicht oben ab.

Bis A29 legte die Datei nur die Kopplung eines Controllers an. Ein API-Server ohne Controller
daneben hatte keinen Anker, auch ein beigetretener nicht (Labor 24.10.2026: api-1 und api-2 ohne
Datei, die Liste auf Fassung 3; `docs/proxmox-sechs.md`, Befund 6).

## Was eine API jetzt tut

| Schritt | Wann | Was mit der Datei geschieht | Code |
|---|---|---|---|
| E | von Hand, nach einer Rücksicherung der Datenbank | `cd-api anchor` (nur root): prüft die Liste der Datenbank von Fassung 1 an und setzt den Anker auf ihre neueste Fassung; fehlt die Datei, legt er sie an | `main.go` `anchorRun`, `state.ResetAnchor` |
| B | Ersteinrichtung, wenn sie bis zum Ende durchkam | legt sie an oder setzt sie auf die gespeicherte Fassung 1 | `state.ResealAnchor`, gerufen in `setup.take` |
| C | `cd-api -join`, nach den gemeinsamen Schlüsseln | legt sie aus dem Anker des Beitrittscodes an; eine Datei, die schon weiter ist, bleibt, und die Konsole sagt es (mit `cd-api anchor` als Weg, falls sie von einer früheren Anlage stammt) | `join.anchorFromCode` über `config.AdvanceAnchor` |
| D | jede neue Fassung, die die API selbst speichert **oder** beim Auffrischen liest | rückt nur vor, nie zurück, nur über eine Datei, die schon da ist; bei gleicher Nummer bleibt sie, auch mit anderem Hash | `state.advanceAnchor` über `config.AdvanceAnchor`, `state.refreshFrom` |

C und D schreiben über `config.AdvanceAnchor`, dieselbe Regel, nach der die Kopplung des
Controllers den Anker schreibt (#284). D ist strenger: Bei gleicher Nummer und anderem Hash
ersetzt der Beitrittscode die Datei (er ist das Wort des Admins), eine API nicht (dort könnte es
nur der Hash einer Abzweigung sein).

Ein Auffrischen legt die Datei nie an. Sonst stünde sie hinter einem Lastverteiler auf manchen
APIs und auf anderen nicht, je nachdem, wer zuerst eine neue Fassung las.

Scheitert das Schreiben, scheitert nichts anderes: Die Fassung bleibt gespeichert, der Beitritt
bleibt gültig. Gesagt wird es im Log, mit dem Weg dorthin (`cd-api anchor`).

## Warum der Rückweg zuerst kam

Eine Rücksicherung einer älteren Datenbank sieht für die API aus wie ein Angriff: Der Anker
nennt eine Fassung, die die Datenbank nicht mehr hat. Jede Anmeldung antwortet `E_NOT_SET_UP`,
und die Ersteinrichtung, auf die das verweist, scheitert an der Fassung 1, die noch in der
Datenbank steht. Ohne E wäre das mit B–D auf jedem API-Server eine Wand gewesen
(`login.TestAnOlderDatabaseIsAWallUntilRootResetsTheAnchor` zeigt sie und den Weg hindurch).

## Nach einer Rücksicherung der Datenbank

Auf **jedem** API-Server, als root:

```
cd-api anchor
systemctl restart cd-api
```

- `cd-api anchor` druckt, was vorher und nachher galt, und schreibt dieselbe Zeile ins Journal
  (`journalctl -t cd-api`).
- Der Neustart ist nötig: Eine laufende API hält die Liste im Speicher und liest die Datei erst
  beim nächsten Start.
- Hält die Liste der Datenbank der Prüfung nicht stand (Unterschrift, Lücke, Anlagenkennung)
  oder steht keine darin, bleibt der Anker, wie er war, und der Befehl endet mit 1. Ist die
  Datenbank leer, ist die Ersteinrichtung der Weg; sie setzt den Anker selbst (B).

`cd-api anchor` gibt niemandem ein neues Recht: Wer ihn aufrufen darf, ist root und kann die
Datei ohnehin löschen, was die API als „kein Anker" liest. Der Schritt sorgt dafür, dass der
Anker sofort wieder steht, auf einer geprüften Fassung, und dass es im Journal steht.

## Was außerhalb der API dazu gehört

- **ulh, `cd-api.sh`:** Die Unit muss `/etc/cd` schreiben dürfen (`ReadWritePaths`), sonst
  scheitern B und D im laufenden Dienst, und nur die Logzeile sagt es (`docs/erstlauf.md`,
  Station 1). Auf dem Zweig `cd-kette` steht dort `${CD_ETC}`
  (`docs/installation-kleines-system.md:325`); beim Nutzer kommt es mit dem ersten cd-Release an.
  C läuft im Installationsskript als root und braucht das nicht.
- **Controller:** Seit #284 schreibt die Kopplung ihren Anker über `config.AdvanceAnchor`, nur
  vorwärts, wenn neben der Ankerdatei `api.json` liegt (eine API auf derselben Maschine);
  sonst überschreibt sie und sagt es auf stderr
  (`apps/server-controller/classes/node/main.go`, `pair`). Vorher konnte sie den Anker einer
  API auf derselben Maschine zurücksetzen.
- **Eine Maschine für alles:** Weil B die Datei jetzt anlegt, zeigt `index.php` nach der
  Ersteinrichtung sofort die Anmeldung, auch bevor ein Controller gekoppelt ist (vorher erst
  nach der Kopplung; `docs/installation-kleines-system.md:451-457`). An einer Maschine gemessen
  ist das nicht.

## Wie gemessen

`go test` der Pakete `apps/server-api/`, `classes/state`, `classes/setup`, `classes/join`,
`classes/login`, `classes/journal`, Windows, 06.12.2026. Neue Fälle, jeder mit einem Mutanten,
der rot wird:

- B: `setup.TestTheSetupMakesTheAnchor` (Mutant: die alte Schranke „nur über eine Datei, die da
  ist" zurück).
- C: `join.TestRunJoinsAndFetchesTheKeys` (Mutant: Aufruf weg),
  `join.TestTheAnchorOfTheCodeOnlyMovesForward`, sechs Lagen (Mutant: „nur vorwärts" weg, rot
  in „a newer pin"; Mutant: Rückgabe ist der Code statt der Datei, rot in „a newer pin"),
  `join.TestRunSaysWhenTheAnchorIsAhead` (Mutant: Hinweis weg; Gegenprobe: Hinweis immer, rot
  in `TestRunJoinsAndFetchesTheKeys`).
- D: `state.TestTheAnchorFollowsWhatAnotherAPIWrote`, mit Gegenprobe ohne Datei (Mutant: das
  Vorrücken im Auffrischen weg). `state.TestTheAnchorIsNeverLowered` (Mutant: die strengere
  Prüfung vor `config.AdvanceAnchor` weg, rot bei gleicher Nummer). Ohne Fall: dass
  `config.AdvanceAnchor` statt `config.SaveAnchor` die Datei kurz vor dem Schreiben noch einmal
  liest und eine inzwischen weitergerückte nicht zurücksetzt; das bräuchte einen Eingriff
  zwischen Lesen und Schreiben, den der Code nicht hat.
- E: `state.TestResetAnchorPinsOnlyAListThatVerifies`,
  `login.TestAnOlderDatabaseIsAWallUntilRootResetsTheAnchor`, `main.TestAnchorIsForRootAlone`,
  `journal.TestNoticeWritesOneEntry` (unter Windows übersprungen, läuft auf Linux).

Nicht gemessen: an einer echten Anlage, und `cd-api anchor` als root mit echtem journald.
