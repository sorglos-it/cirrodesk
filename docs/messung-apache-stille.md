# Wie lange lebt eine stille Leitung hinter Apache? (U50)

Auftrag (Koordinator, 07.12.2026): Sitzungen der Shell sollen Stille hinter Apache überleben.
Erscheinung: Eine Shell, in der niemand tippt und die nichts ausgibt, wird nach einer Weile
beendet. Gemessen am 07.12.2026 in der CI, auf einem frischen Runner je Version, mit dem Skript
`tools/apache-stille.sh` (die Zahlen unten sind dessen Ausgabe).

Das Skript schreibt `/etc/hosts`, `/etc/cd/` und die Apache-Sites und hält `apache2` an. Auf einem
echten CirroDesk-Server wäre die Weboberfläche danach weg; darum bricht es ohne Schalter sofort mit
Code 2 ab und rührt nichts an. Aufruf nur auf einem Wegwerf-Rechner (einem CI-Läufer), vom Stamm des
Repos:

```sh
CD_THROWAWAY=1 OUT=/tmp/apache-stille bash tools/apache-stille.sh
```

## Erwartungen, aufgeschrieben VOR der Messung

- E1: Apache gibt eine weitergereichte WebSocket-Verbindung, auf der in beiden Richtungen kein
  Byte läuft, nach `timeout=65` des Members der Vorlage auf. Falsifiziert, wenn sie länger lebt.
- E2: Ein WebSocket-Ping der API alle 30 s hält sie darüber hinaus am Leben. Falsifiziert, wenn
  sie trotzdem endet.

## Aufbau der Messung

- Runner `ubuntu-24.04` (Apache 2.4.58) und `ubuntu-22.04` (Apache 2.4.52), `apache2` aus der
  Distribution, `Timeout 300`, wie sie es setzt.
- Die Webseite ist die ausgelieferte `apps/web/templates/apache-vhost.conf` mit den Schritten
  ihres Kopfes; die Balancer-Datei schreibt `apache.Render` aus der echten Vorlage
  (`apache-apis.conf.tmpl`), TLS 1.3 zur API gegen `api-trust.pem`, `upgrade=websocket`.
- Die API ist eine Attrappe: ein TLS-1.3-Server mit einem WebSocket, der jede Nachricht
  zurückschickt und auf Wunsch (`ping=`) alle n Sekunden einen WebSocket-Ping schickt
  (coder/websocket aus `vendor/`). Die Gegenstelle liest die ganze Zeit (sie beantwortet Pings),
  schweigt eine bestimmte Zeit, schickt dann eine Nachricht und wartet auf das Echo.
- Vereinfacht, ohne Einfluss auf eine Leerlauf-Uhr: kein php-fpm, das Web-Zertifikat ist RSA 2048
  statt 4096, ein Kopf (`ServerTokens`) fehlt.

## Messung

Zeiten in Sekunden: so lange hat die Leitung gelebt, ehe die Gegenstelle das Ende sah.

| Fall | Ubuntu 24.04, Apache 2.4.58 | Ubuntu 22.04, Apache 2.4.52 |
|---|---|---|
| Schweigen 70 s, kein Ping | lebt, Echo nach 70,06 | **endet nach 65,06** |
| Schweigen 310 s, kein Ping | **endet nach 300,10** | **endet nach 65,05** |
| Schweigen 310 s, Ping alle 30 s | lebt, Echo nach 310,01 | lebt, Echo nach 310,00 |
| `Timeout 3`, Member `timeout=10`, Schweigen 20 s | endet nach 10,01 | endet nach 3,00 |
| `Timeout 10`, Member `timeout=3`, Schweigen 20 s | endet nach 10,01 | endet nach 3,00 |
| `Timeout 3`, Member `timeout=3`, Schweigen 20 s | endet nach 3,00 | endet nach 3,00 |
| `Timeout 3`, Member `timeout=3`, Ping alle 1 s, 8 s | lebt | lebt |
| `Timeout 3`, Member `timeout=3`, Ping alle 2,5 s, 8 s | lebt | lebt |

Gelesen:

- **M1 (E1, nur für eine Version richtig):** Die Grenze hängt von der Version ab. Apache 2.4.52
  nimmt den **kleineren** Wert von `Timeout` und `timeout=` des Members, bei der Vorlage also
  65 s. Apache 2.4.58 nimmt den **größeren**, bei Debian und Ubuntu also `Timeout 300`: Die
  Leitung hielt dort 70 s und endete nach 300 s. Der Kommentar bei `link.WriteWait` stand auf der
  älteren Lesart und ist berichtigt.
- **M2 (E2):** Ein Ping alle 30 s hält die Leitung auf beiden Versionen bis zum Ende der
  Messung (310 s). E2 gilt.
- **M3:** Bei gleichen Zahlen (3 s und 3 s) ist es gleich, welche Regel die Version hat. Darauf
  baut der dauerhafte Fall `TestAQuietLinkBehindApacheLivesOnlyWithAPing` in
  `apps/server-api/classes/link`: Eine stille Leitung endet nach 3 s, eine mit Ping alle 1 s
  lebt, durch einen echten Apache, und die Konfiguration kommt aus `apache.Render`.

## Folgerung für den Ping

- Abstand unter 65 s (2.4.52, die kleinere Grenze), mit Platz für mehrere Pings in der Frist, damit
  ein verlorener Ping nicht reicht: 20 s (`link.PingInterval`).
- Nicht 10, 15, 25, 30, 50, 90 und 120 s: Das sind Längen, für die auf dem Weg schon eine Uhr
  läuft (Handshake und `CloseDrain`, `FirstFrameTimeout` und `tunnel.PingInterval`, `GrantWait`,
  `CallTimeout`, `controllers.IdleTimeout`, `link.WriteWait`). Zwei Uhren gleicher Länge laufen
  einander nach. (Mit U34 kommen 15 s auf den Weg des Relays; auch das ist eine andere Länge.)
- Bleibt das Pong aus, gilt die Leitung nicht vor `link.WriteWait` (120 s) als tot.
- Ping und Pong sind keine Tätigkeit der Sitzung: `idleTimeout` (1800 s) rechnet allein mit
  Anfragen der Person und läuft weiter (Fall `TestPingsDoNotKeepASessionPastItsIdleTime`).

## Nicht gemessen

- Debian selbst. Gemessen sind Ubuntu 22.04 und 24.04; die Einstellung `Timeout 300` ist dieselbe.
  Der gewählte Abstand liegt unter beiden gemessenen Grenzen, die Folgerung hängt daran nicht.
- Pongs eines Browsers mit Tab im Hintergrund oder eines Telefons im Ruhezustand.
- Andere Apache-Versionen als 2.4.52 und 2.4.58. Die Regel des Tunnels ist den Quelltexten
  der 2.4.x (`ap_proxy_tunnel_create`, `mod_proxy_http.c`) entnommen; ab welcher Unterversion
  genau sie gilt, wurde nicht bestimmt.
