# Werkzeug cd-store

Gehört zur API (Sitzung API 1). Verträge: V5, V6 (`shared/README.md`).

Aufbau: `main.go` ist der Einstiegspunkt von `cd-store`, die Logik liegt in `classes/` (Regeln:
`CLAUDE.md` im Stamm, Abschnitt „Aufbau“).

## Aufgabe

Apps packen und verschlüsseln, Kataloge und Test-Lizenzen signieren, Release-Dateien packen und
prüfen, damit jeder einen eigenen Store betreiben kann. Releases signiert es nur zum Testen, mit
einer Schlüsseldatei. Der echte Release-Schlüssel von CirroDesk liegt auf einem Hardware-Stick, nie auf
einem Server (Entwurf 4.8); wie der Stick signiert, wird vor dem ersten Release festgelegt.

- `cd-store pack` schreibt Pakete mit den Vorgaben von Go `archive/tar` (wie in `packui.json`).
- `cd-store catalog` schreibt für jede Version `ui`: `store.PackageUI` über das unverschlüsselte
  Paket, bevor eine Kauf-App verschlüsselt wird. `minCd` übernimmt es aus dem Manifest in den
  Katalogeintrag.
- Kataloge, Lizenzen und Releases signiert es mit ihrem Zweck (`sign.PurposeCatalog`,
  `sign.PurposeLicense`, `sign.PurposeRelease`). Ein neues Feld darin gibt es nur mit einem neuen
  Zweck (`shared/README.md`, Regel „Signierte Dokumente, die bleiben“; bis zum ersten cd-Release
  ändert sich `release/v1` an Ort und Stelle, ebenda).
- `cd-store release` verlangt `-programs` mit den fünf Programmnummern neben der Release-Nummer
  (Frage 31).

## Fertig, wenn

`cd-store` erzeugt einen Test-Store, aus dem sich eine Kauf-App freischalten lässt.
