# reikos

[![License: AGPL-3.0-or-later](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue)](LICENSE)

Reisekosten nach österreichischen Regeln: Reise anlegen, genehmigen, Belege erfassen, einreichen, prüfen. Ein Programm in Go mit PostgreSQL, Anmeldung über LDAP.

**Stand: Prototyp, nur für Testdaten im internen Netz.** Passwörter und Belege werden ohne HTTPS unverschlüsselt übertragen.

## Starten mit Docker

```sh
cp .env.example .env      # danach TEST_PASSWORD, LDAP_SECRET und DB_PASSWORD eintragen
mkdir -p volumes/db volumes/ldap
docker compose up -d --build
docker compose ps
```

Danach läuft die Anwendung unter `http://<server>:8080`. Der erste Start dauert ein paar Minuten und braucht Internet.

Zwei Testbenutzer sind vorbereitet, beide mit dem Passwort aus `TEST_PASSWORD`:

| Benutzername | Rechte |
|---|---|
| `reisender` | Eigene Reisen anlegen, Belege erfassen, einreichen. Sieht keine fremden Reisen |
| `abrechner` | Zusätzlich alle Reisen der anderen sehen, genehmigen, ablehnen, prüfen und zurückgeben. Nie die eigenen (Vier-Augen-Prinzip) |

Für beide gleichzeitig ein zweites Browserprofil oder ein privates Fenster verwenden. **Zuerst als `reisender` anmelden:** Dabei entstehen drei erfundene Reisen. `BEISPIELE=nein` in der `.env` schaltet das ab.

- Die Ordner unter `volumes` müssen dem Benutzer aus `.env` gehören (`USER_ID`, `GROUP_ID`, vorbelegt mit 1000).
- `TEST_PASSWORD` ändern: Wert in der `.env` ändern, dann `docker compose down` und `docker compose up -d`. `LDAP_SECRET` und `DB_PASSWORD` nach dem ersten Start nicht mehr ändern.
- Scheitert der Start an `ldap` oder `ldap-users`, zeigt `docker compose logs ldap ldap-users` den Grund. Meist ist `TEST_PASSWORD` zu kurz oder besteht nur aus Ziffern.
- Neu beginnen: `docker compose down`, `mv volumes volumes-alt`, `mkdir -p volumes/db volumes/ldap`, wieder starten.
- Sichern: `docker compose exec db pg_dump -U reikos reikos > sicherung.sql`. Den Ordner `volumes/db` nicht im laufenden Betrieb kopieren.

### Testablauf

1. **`reisender`:** **Neue Reise**, Zweck eintragen, im Tagesplan ein Essen anhaken, **Zur Genehmigung senden**.
2. **`abrechner`:** unter **Prüfen** die Reise öffnen, **Genehmigen**.
3. **`reisender`:** Reise öffnen, einen Beleg hinzufügen, **Abrechnung einreichen**. Belege lassen sich danach nicht mehr ändern oder löschen.
4. **`abrechner`:** Reise öffnen, eine Bemerkung schreiben, **Zurückgeben**.
5. **`reisender`:** Die Bemerkung steht oben. Beleg ändern, noch einmal einreichen.
6. **`abrechner`:** **Prüfung abschließen**. Unter **Verlauf** stehen alle Schritte mit Person und Zeit.
7. **`abrechner`:** Selbst eine Reise anlegen. Die Schaltfläche zum Genehmigen fehlt.

## Anmeldung

Die Rolle kommt aus den LDAP-Gruppen (`LDAP_GRUPPE_REISENDE`, `LDAP_GRUPPE_ABRECHNER`) und wird bei jeder Anmeldung neu gelesen. Wer in keiner der beiden Gruppen ist, kommt nicht hinein. Konten hängen an der festen Kennung im Verzeichnis (`entryUUID`), nicht an Name oder E-Mail-Adresse. Eine Sitzung gilt 12 Stunden. Nach zehn Fehlversuchen ist ein Benutzername bis zu fünf Minuten gesperrt.

Für ein anderes Verzeichnis die Werte `LDAP_…` in der `compose.yml` anpassen und `ldaps://` verwenden. Läuft reikos hinter HTTPS, zusätzlich `HTTPS: ja` setzen, dann überträgt der Browser das Sitzungscookie nur verschlüsselt. Ein weiterer Weg wie OIDC schließt in `internal/anmeldung` an `Starte` an.

## Entwickeln

Nötig ist Go 1.27. Die Tests brauchen ein PostgreSQL und legen darin eigene Schemas an:

```sh
docker run -d --rm --name reikos-test -p 127.0.0.1:5433:5432 -e POSTGRES_PASSWORD=test postgres:18
export TEST_DATENBANK='postgres://postgres:test@127.0.0.1:5433/postgres?sslmode=disable'
go vet ./... && go test ./...
```

Der Test gegen ein echtes LDAP läuft nur, wenn `TEST_LDAP_URL` gesetzt ist, auf GitHub immer.

| Ordner | Aufgabe |
|---|---|
| `internal/regeln` | Taggeld, Nächtigungsgeld, Kilometergeld. Sätze mit Gültigkeitsdatum in `saetze.json` |
| `internal/reise` | Ablauf, Rechte und Prüfungen, Schnittstelle `Speicher` |
| `internal/anmeldung` | LDAP, Sitzungen, Sperre nach Fehlversuchen |
| `internal/postgres` | Speicherung. Migrationen in `schritte/`, sie laufen beim Start |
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
- Nach dem Absenden ist eine Reise nicht mehr änderbar. Buchen, Auszahlen, Export und Vorschüsse fehlen.
- Vier Zielorte und drei Projekte sind fest eingetragen (`internal/reise/reise.go`).
- Eine geänderte Gruppe im Verzeichnis wirkt erst bei der nächsten Anmeldung. Ein gesperrtes Konto bleibt bis zum Ende der Sitzung angemeldet.
- Keine Verwaltung, keine Vertretung, keine Benachrichtigung per E-Mail.
- Belegbeträge werden von Hand eingegeben und nicht mit dem Bild verglichen.

## Fremde Bestandteile

Die Schrift Geist steht unter der SIL Open Font License (`internal/web/static/GEIST-LIZENZ.txt`), die Go-Module `pgx` und `go-ldap` unter der MIT-Lizenz. Farben und Maße orientieren sich am Aussehen von TasmoFleet, Code wurde nicht übernommen.

## Lizenz

Copyright (C) 2027 Noschvie

This program is free software: you can redistribute it and/or modify it under the terms of the GNU Affero General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the [GNU Affero General Public License](LICENSE) for more details.

SPDX-License-Identifier: `AGPL-3.0-or-later`

Die AGPL verlangt, dass alle, die eine geänderte Version über das Netz nutzen, deren Quellcode bekommen können. Der Link „Quellcode“ in der Fußzeile zeigt auf dieses Repository (`internal/web/vorlagen/rahmen.html`). Wer eine eigene Version betreibt, passt ihn an.
