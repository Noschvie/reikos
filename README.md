# reikos

Reisekosten nach österreichischen Regeln: Reise anlegen, genehmigen, Belege erfassen, einreichen. Ein einziges Programm in Go mit einer SQLite-Datei.

**Stand: Prototyp, nur für Testdaten.** Es gibt noch keine Anmeldung. Wer die Adresse erreicht, kann alles sehen, genehmigen und löschen. Nicht ins Internet stellen.

## Starten mit Docker

```sh
cp .env.example .env
mkdir -p volumes/daten
docker compose up -d --build
```

Danach läuft die Anwendung unter `http://<server>:8080`. Der erste Bau dauert ein paar Minuten und braucht Internet.

- Der Ordner `volumes/daten` muss dem Benutzer aus `.env` gehören (`USER_ID`, `GROUP_ID`, vorbelegt mit 1000). Sonst startet der Container nicht.
- `PORT` ändert den Port. `BEISPIELE=nein` startet ohne die erfundenen Reisen und ohne den Knopf „Beispielbeleg hinzufügen“.
- Neu beginnen: `docker compose down`, den Inhalt von `volumes/daten` löschen, wieder starten.
- Sichern: `docker compose stop`, den Ordner `volumes/daten` kopieren, `docker compose start`.

## Entwickeln

Nötig ist Go 1.27, ein C-Compiler nicht.

```sh
go run ./cmd/reikos -beispiele   # http://127.0.0.1:8080
go vet ./... && go test ./...
```

| Ordner | Aufgabe |
|---|---|
| `internal/regeln` | Taggeld, Nächtigungsgeld, Kilometergeld. Sätze mit Gültigkeitsdatum in `saetze.json` |
| `internal/reise` | Ablauf und Prüfungen, Schnittstelle `Speicher` |
| `internal/sqlite` | Speicherung, Datenbankversionen |
| `internal/web` | Oberfläche (HTML vom Server, wenig JavaScript ohne Framework) |
| `internal/beispiel` | Erfundene Reisen und Belege |

Gerechnet wird nur auf dem Server, in ganzen Cent. Die Berechnung wird mit dem Antrag gespeichert: Neue Sätze ändern bestehende Reisen nicht.

## Was gerechnet wird

- **Taggeld Inland:** 30 €. Dauert die Reise über 3 Stunden, zählt je Kalendertag jede angefangene Stunde ein Zwölftel, höchstens zwölf. Je gestelltem Mittag- oder Abendessen minus 15 €, nie unter null.
- **Taggeld Ausland:** bisher nur Deutschland, 35,30 €. Ein gestelltes Essen kürzt nicht, bei zwei bleibt ein Drittel.
- **Nächtigungsgeld:** 17 €, Deutschland 27,90 €. Entfällt bei Hotelrechnung oder gestelltem Quartier.
- **Kilometergeld:** 0,50 € für Pkw.

## Vereinfacht oder noch nicht enthalten

Die Regeln sind nicht von einer Personalverrechnung geprüft.

- Auslandsreisen ohne Grenzübertritt: Der Auslandssatz gilt für die ganze Reise, der Inlandsanteil fehlt. Eine Reise hat genau ein Zielland.
- Nur Kalendertage, keine 24-Stunden-Methode.
- Die Kürzung um 15 € je Essen gilt auch an angebrochenen Tagen voll. Das ist eine Annahme.
- Jeder Wechsel des Kalendertags zählt als Nacht.
- Höchstens 30 Reisetage, daher keine Kürzung ab dem 31. Tag.
- Kein steuerpflichtiger Anteil, keine Vorsteuer aus Taggeldern, keine Jahresgrenze und keine Mitfahrenden beim Kilometergeld.
- Keine Prüfung, ob das Ziel weit genug vom Dienstort entfernt ist.
- Die Adresse für die A1-Bescheinigung wird nur gespeichert, nicht weitergeleitet.
- Nach dem Absenden ist eine Reise nicht mehr änderbar. Ablehnen, Prüfen, Buchen, Export und Vorschüsse fehlen.
- Vier Zielorte und drei Projekte sind fest eingetragen (`internal/reise/reise.go`).
- Belegbeträge werden von Hand eingegeben und nicht mit dem Bild verglichen.

## Fremde Bestandteile

Die Schrift Geist steht unter der SIL Open Font License (`internal/web/static/GEIST-LIZENZ.txt`), der SQLite-Treiber `modernc.org/sqlite` unter einer BSD-Lizenz. Farben und Maße orientieren sich am Aussehen von TasmoFleet, Code wurde nicht übernommen.
