package backup

import "fmt"

// readme is LIESMICH.txt of a controller's run: what is in it, what it does
// not hold, and the way back without the web interface (design A22, section 5).
func readme(run, node, program string, mariadb bool) string {
	db := ""
	if mariadb {
		db = "   Auf diesem Datenbankknoten danach MariaDB aus mariadb.cdb: MariaDB gestoppt,\n" +
			"   Datenordner leer - das Kommando prüft beides.\n"
	}
	return fmt.Sprintf(`CirroDesk-Sicherung %s des Knotens %s, geschrieben von %s.

Was hier liegt (inhalt.json nennt jeden Teil):
- state.cdb: die Datenbank dieses Controllers.
- app-<app>.cdb: die Daten jeder installierten App (ihr Datenordner).
- mariadb.cdb: nur auf einem Datenbankknoten.

Schlüssel: Jede .cdb-Datei ist verschlüsselt und gegen Änderung geschützt. Der
Schlüssel kommt aus dem dbKey dieses Rechners in /etc/cd/controller.json. Ohne
diese Datei öffnet sich keine Sicherung - sie gehört getrennt verwahrt.

Grenzen:
- Die App-Daten werden bei laufendem Dienst gesichert, Datei für Datei. Eine App
  mit eigener Datenbank im Datenordner kann darum in einem Zustand gesichert
  sein, den sie nie hatte, und startet zurückgeholt womöglich nicht oder ohne
  ihre letzten Änderungen.
- Podmans Container-Lager wird nicht gesichert. Auf einer neuen Maschine ist die
  App danach in der Oberfläche erneut zu aktivieren: das Abbild kommt nicht mit.
- Eine deaktivierte App wird mitgesichert. Lassen sich ihre Daten nicht
  entsperren, fehlt sie in diesem Lauf, und die Meldung des Laufs nennt sie.
  Einzeln zurückholen lassen sich ihre Daten erst, wenn sie wieder aktiviert
  ist; mit der ganzen Maschine kommen sie immer zurück.

Daten einer App zurückholen: in der Oberfläche, Fenster „Sicherung“.

Ganze Maschine zurück, ohne Oberfläche:
1. Die alte /etc/cd/controller.json hinlegen, dann CirroDesk installieren.
2. Diesen Ordner nach /var/backups/cd/controller/ kopieren.
3. Bei gestopptem Controller:  cd-controller restore %s
%s4. Controller starten.
`, run, node, program, run, db)
}
