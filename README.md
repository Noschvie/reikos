# reikos

[![License: PolyForm Noncommercial 1.0.0](https://img.shields.io/badge/License-PolyForm--Noncommercial--1.0.0-blue)](LICENSE)

Reisekosten nach österreichischen Regeln: Reise anlegen, genehmigen, Belege erfassen, einreichen, prüfen. Ein Programm in Go mit PostgreSQL, Anmeldung über LDAP.

**Stand: Prototyp, nur für Testdaten im internen Netz.** Passwörter und Belege werden ohne HTTPS unverschlüsselt übertragen.

## Starten mit Docker

```sh
cp .env.example .env      # danach TEST_PASSWORD, LDAP_SECRET und DB_PASSWORD eintragen
mkdir -p volumes/db volumes/ldap
docker compose up -d
docker compose ps
```

Danach läuft die Anwendung unter `http://<server>:8080`. Der erste Start dauert ein paar Minuten und braucht Internet.

Zwei Testbenutzer sind vorbereitet, beide mit dem Passwort aus `TEST_PASSWORD`:

| Benutzername | Rechte |
|---|---|
| `reisender` | Eigene Reisen anlegen, Belege erfassen, einreichen. Sieht keine fremden Reisen |
| `abrechner` | Zusätzlich alle Reisen der anderen sehen, genehmigen, ablehnen, prüfen, steuerlich einstufen und zurückgeben. Nie die eigenen (Vier-Augen-Prinzip) |

Für beide gleichzeitig ein zweites Browserprofil oder ein privates Fenster verwenden. **Zuerst als `reisender` anmelden:** Dabei entstehen drei erfundene Reisen. `BEISPIELE=nein` in der `.env` schaltet das ab.

- Die Ordner unter `volumes` müssen dem Benutzer aus `.env` gehören (`USER_ID`, `GROUP_ID`, vorbelegt mit 1000).
- `TEST_PASSWORD` ändern: Wert in der `.env` ändern, dann `docker compose down` und `docker compose up -d`. `LDAP_SECRET` und `DB_PASSWORD` nach dem ersten Start nicht mehr ändern.
- Scheitert der Start an `ldap` oder `ldap-users`, zeigt `docker compose logs ldap ldap-users` den Grund. Meist ist `TEST_PASSWORD` zu kurz oder besteht nur aus Ziffern.
- Neu beginnen: `docker compose down`, `mv volumes volumes-alt`, `mkdir -p volumes/db volumes/ldap`, wieder starten.
- Sichern: `docker compose exec -T db pg_dump -U reikos reikos > sicherung.sql`. Den Ordner `volumes/db` nicht im laufenden Betrieb kopieren.

### Aktualisieren, Fassung wählen, zurückgehen

GitHub baut nach jeder Änderung auf `main` ein Image, sobald alle Tests bestanden sind: [ghcr.io/noschvie/reikos](https://github.com/Noschvie/reikos/pkgs/container/reikos), für Intel/AMD (amd64). `IMAGE_TAG` in der `.env` wählt die Fassung:

| `IMAGE_TAG` | Fassung |
|---|---|
| `latest` (vorbelegt) oder `main` | Aktueller Stand von `main` |
| `sha-` und die ersten sieben Zeichen des Commits, z. B. `sha-1a2b3c4` | Genau dieser Commit |

**Aktualisieren** oder nach einer Änderung von `IMAGE_TAG`:

```sh
git pull                  # compose.yml kann sich mit ändern
docker compose pull
docker compose up -d
```

**Einen Branch vor dem Mergen testen:** auf GitHub unter **Actions > Image > Run workflow** den Branch wählen. Danach am Server sichern, `git fetch` und `git switch <branch>`, den letzten Commit des Branches als `IMAGE_TAG` eintragen und wie oben starten. `latest` bleibt unverändert. Fehlt der Branch in der Auswahl oder scheitert der Start des Workflows, zuerst `main` in den Branch übernehmen.

**Zurückgehen:** nach einem Branch-Test zuerst `git switch main`. Die frühere Fassung als `IMAGE_TAG` eintragen, dann `docker compose pull` und `docker compose up -d`. Hat die neuere Fassung das Datenbankschema erweitert, startet die ältere nicht und meldet „Schema … ist neuer als dieses Programm“. Dann hilft nur die Sicherung von vorher oder ein Neubeginn, siehe oben. Deshalb vor jedem Wechsel sichern.

**Selbst bauen** statt das fertige Image zu laden: in der `.env` die Zeile `COMPOSE_FILE=…` einschalten, dann `docker compose up -d`.

### Testablauf

1. **`reisender`:** **Neue Reise**, Projekt wählen, Zweck eintragen, im Tagesplan ein Essen anhaken, **Zur Genehmigung senden**.
2. **`abrechner`:** Nach der Anmeldung erscheint die **Übersicht**. Unter **Anträge genehmigen** die Reise öffnen, **Genehmigen**.
3. **`reisender`:** Reise öffnen, **Reisedaten anpassen**, die Rückkehr zwei Stunden später eintragen und speichern. Das Taggeld ist neu gerechnet, unter **Verlauf** stehen alter und neuer Wert.
4. **`reisender`:** Einen Beleg hinzufügen, eine Bemerkung schreiben, **Abrechnung einreichen**. Zeiten und Belege lassen sich danach nicht mehr ändern.
5. **`abrechner`:** Reise öffnen. Oben stehen die Bemerkung und was **seit der Genehmigung geändert** wurde. Selbst eine Bemerkung schreiben, **Zurückgeben**.
6. **`reisender`:** Die Bemerkung steht oben. Beleg ändern, noch einmal einreichen. Die Änderung am Beleg steht im Verlauf.
7. **`abrechner`:** **Prüfung abschließen**. Unter **Verlauf** stehen alle Schritte mit Person und Zeit.
8. **`abrechner`:** **Prüfung wieder öffnen**, Grund eintragen, danach **Zurückgeben**.
9. **`reisender`:** Betrag des Belegs ändern, einreichen.
10. **`abrechner`:** Oben steht, was **seit der letzten Prüfung geändert** wurde. **Prüfung abschließen**. Im Verlauf stehen alte und neue Erstattung.
11. **`abrechner`:** Selbst eine Reise anlegen. Die Schaltfläche zum Genehmigen fehlt.

### Übersicht für Abrechner

Sie zeigt nur Reisen der anderen, und nur solche, bei denen noch etwas zu tun ist:

| Liste | Inhalt | Hervorgehoben |
|---|---|---|
| Anträge genehmigen | Der früheste Reisebeginn zuerst | Beginn binnen 7 Tagen oder schon vorbei |
| Abrechnungen prüfen | Die am längsten wartende zuerst, mit Hinweis auf fehlende Belege | Steuerliche Frist am Einsatzort überschritten (5, 15 oder 183 Tage) |
| Noch nicht eingereicht | Genehmigte Reisen, die vorbei sind, die älteste zuerst, mit dem Ende der Einreichfrist | Frist endet binnen 7 Tagen oder ist abgelaufen |

Die Abrechnung muss spätestens 6 Wochen nach dem Ende der Reise eingereicht sein. Der letzte Tag zählt noch dazu. Danach bleibt das Einreichen möglich, die Übersicht weist nur darauf hin. Reisende sehen die Frist unter **Meine Reisen**, sobald die Reise vorbei ist. Alle Reisen samt den erledigten stehen unter **Prüfen**.

### Antrag ändern, zurückziehen, stornieren

1. **`reisender`:** Neue Reise senden, öffnen, **Antrag ändern**, ein anderes Ziel eintragen und speichern. Alter und neuer Wert stehen im Verlauf. Hatte der Abrechner die Reise schon offen, muss er sie neu laden, bevor er genehmigen kann.
2. **`abrechner`:** Mit Begründung **Ablehnen**.
3. **`reisender`:** **Antrag überarbeiten**, etwas ändern, **Erneut senden**. Die Nummer bleibt gleich.
4. **`abrechner`:** Oben steht, was **seit der Ablehnung geändert** wurde.
5. **`reisender`:** **Antrag zurückziehen**. Danach lässt er sich wieder überarbeiten und senden.
6. **`abrechner`:** Den erneut gesendeten Antrag **Genehmigen**.
7. **`reisender`:** **Die Reise findet nicht statt**, Grund eintragen, **Reise stornieren**. Danach ist nichts mehr möglich.

### Projekte pflegen

Abrechner pflegen unter **Projekte** die Liste, aus der alle im Reiseantrag wählen. Ein Projekt hat eine Nummer und einen Namen. Die Nummer ist eindeutig und bleibt fest. Löschen lässt es sich nur, solange keine Reise darauf verweist, egal in welchem Stand. Sonst bleibt das Sperren. Ohne wählbares Projekt ist kein Antrag möglich.

Eine Reise hält die Bezeichnung fest, mit der sie beantragt wurde. Umbenennen und Sperren ändern daran nichts. Auch beim Ändern oder erneuten Senden eines Antrags bleibt das bisherige Projekt wählbar.

1. **`abrechner`:** **Projekte** öffnen, Nummer 3001 und Name Messe eintragen, **Anlegen**.
2. **`reisender`:** **Neue Reise**, Projekt **3001 Messe** wählen, Zweck eintragen und senden.
3. **`abrechner`:** Den Namen in **Messe Linz** ändern und **Speichern**. Auf der Reise steht weiter **3001 Messe**, für neue Reisen gibt es **3001 Messe Linz**.
4. **`abrechner`:** **Sperren**. Das Projekt fehlt im Formular für neue Reisen. **Freigeben** holt es zurück. **Löschen** fehlt, weil es eine Reise dazu gibt.
5. **`abrechner`:** Ein weiteres Projekt anlegen und gleich wieder **Löschen**.

### Auslandsreise testen

Als `reisender` eine **Neue Reise** anlegen:

1. Zielort **Frankfurt** wählen. Das Land springt auf Deutschland, die Felder für den Grenzübertritt erscheinen.
2. Abfahrt 18.1.2027 um 05:00, Rückkehr am selben Tag um 16:30, Verkehrsmittel **Flug**, Abflug 08:00, Landung 15:00. Ergebnis: **33,09 €** (5/12 Österreich 12,50 €, 7/12 Deutschland 20,59 €). Das ist das Flugbeispiel der Lohnsteuerrichtlinien.
3. Abfahrt auf 07:00 ändern, Rückkehr auf 19.1.2027 um 18:10, Verkehrsmittel **Dienstwagen**, Ausreise 11:15, Einreise am 19.1. um 15:00. Ergebnis beim Taggeld: **70,60 €**.
4. Am Montag beide Essen anhaken: Aus 35,30 € werden 11,77 €.
5. **Weiteren Ort hinzufügen:** Zürich, ab 19.1. um 10:00. Der Balken am Dienstag zeigt zwei Länder, das Taggeld wird geteilt.
6. Dasselbe am Handy.

### Private Tage testen

1. **`reisender`:** Neue Reise nach **Graz**, 18.1.2027 um 07:30 bis 24.1.2027 um 15:00, Nächtigung **Pauschale**. Ergebnis: Taggeld **210,00 €**, Nächtigung **102,00 €**.
2. Im Tagesplan am Samstag **Privat** anhaken: Taggeld **180,00 €**, Nächtigung **85,00 €**. Auch der Donnerstag und der Freitag: **120,00 €** und **51,00 €**. Senden.
3. **`abrechner`:** Die Reise öffnen. Die Tage sind im Tagesplan als privat markiert, unter **Steuer und Vorsteuer** stehen die Hinweise dazu. Genehmigen.
4. **`reisender`:** **Reisedaten anpassen**, den Haken am Donnerstag entfernen, speichern. Die Änderung steht im Verlauf.

### Beleg in Fremdwährung testen

Der Server braucht dafür Zugang zu `https://api.frankfurter.dev`.

1. **`reisender`:** In der genehmigten Beispielreise nach Salzburg **Beleg hinzufügen**, Datum 14.12.2026, Währung **USD**, Betrag 120,00, speichern. Darunter stehen der Betrag in Euro, der Kurs und sein Datum.
2. Das Datum auf Sonntag, 13.12.2026 ändern. Es gilt der Kurs vom Freitag, 11.12.
3. **Eigener Kurs** 1,20 eintragen: 120,00 USD ergeben **100,00 €**.
4. Abrechnung einreichen. **`abrechner`:** Unter **Steuer und Vorsteuer** weist ein Hinweis auf den eigenen Kurs hin.

### Beleg mit dem Handy testen

Das Handy muss den Server erreichen, also im selben Netz oder per VPN verbunden sein. Am PC reikos über den Namen oder die IP-Adresse des Servers öffnen, nicht über `localhost`.

1. **`reisender`:** In der genehmigten Beispielreise nach Salzburg **Vom Handy hochladen**.
2. Den QR-Code mit der Kamera des Handys scannen, den Link öffnen, **Foto aufnehmen** oder mit **Foto oder PDF auswählen** eine vorhandene Datei nehmen. Eine Anmeldung ist nicht nötig. Nach wenigen Sekunden erscheint sie am PC.
3. Am PC das Foto anklicken. Noch zählt es nicht zur Erstattung, und **Abrechnung einreichen** wird abgelehnt.
4. Art, Datum und Betrag eintragen, **Beleg speichern**. Aus dem Foto ist ein Beleg geworden.
5. Noch einmal **Vom Handy hochladen**, dann **Fertig, zurück zur Reise**. Am Handy gilt der Code danach nicht mehr.

### Steuer und Vorsteuer testen

In der `.env` eintragen: `ZAHLUNG_TAGGELD=35,00` und `VORSTEUER_TAGGELD=ja`, danach `docker compose up -d`.

1. **`reisender`:** Neue Reise nach **Graz**, 18.1.2027 um 07:30 bis 23.1.2027 um 15:00, **Bahn**, Nächtigung **Pauschale**, am Dienstag das Mittagessen anhaken. Ergebnis: Pauschalen **277,50 €**, davon **27,50 €** steuerpflichtig.
2. **`abrechner`:** genehmigen.
3. **`reisender`:** Beleg hinzufügen, Art **Sonstiges**, 22,00 € zu 10 %. **Weiteren Steuersatz hinzufügen**, 12,00 € zu 20 %. Enthaltene Umsatzsteuer: **4,00 €**.
4. Zweiter Beleg, Art **Treibstoff**, 60,00 €. Die 10,00 € Umsatzsteuer sind nicht abziehbar. Einreichen.
5. **`abrechner`:** Unter **Steuer und Vorsteuer** stehen 15,00 € Vorsteuer aus dem Taggeld, 7,73 € aus dem Nächtigungsgeld und 4,00 € aus Belegen. Ein Hinweis meldet die Grenze von 5 Tagen ab 23.1.
6. Taggeld steuerpflichtig **ab Sa, 23.1.** wählen und speichern: steuerpflichtig **57,50 €**, Vorsteuer aus dem Taggeld **12,27 €**. Der Schritt steht im Verlauf.
7. **Prüfung abschließen**, dann **Auswertung** öffnen, Jänner 2027. Mehr dazu unter [Auswertung testen](#auswertung-testen).

Danach die beiden Werte in der `.env` zurücksetzen. Die Testreise behält ihre Beträge.

### Auswertung testen

1. **`abrechner`:** **Auswertung** öffnen und zum Dezember 2026 blättern. Die Reise nach Linz steht unter **Je Projekt** bei **2041 Kundenportal**.
2. **Ganzes Jahr 2026** wählen. Dazu kommt die Tabelle **Je Monat**.
3. Auf das Projekt klicken. Die Seite zeigt nur noch dieses Projekt, aufgeteilt nach Ersatz, Person und Reise. **Alle Projekte** hebt die Auswahl auf.
4. Auf eine Person klicken: dasselbe für die Person, aufgeteilt nach Projekten.
5. Unter **Projekte** das Projekt umbenennen. In der Auswertung steht die Summe weiter in einer Zeile, mit dem neuen Namen.

### Abrechnung als PDF testen

Ab dem Einreichen gibt es auf der Seite der Reise **Abrechnung als PDF**, für die reisende Person und für Abrechner.

1. **`reisender`:** Die Reise **Linz** vom Dezember 2026 öffnen, **Abrechnung als PDF**. Es erscheint das neutrale Layout.
2. Am Server die erfundene Musterfirma einsetzen: `cp branding.example/* branding/`, dann `docker compose restart reikos`. Dasselbe PDF trägt jetzt Logo, Farbe und Firmendaten.
3. **`reisender`:** In der Reise **Salzburg** ein Foto vom Handy und ein PDF als Belege hinzufügen, einreichen, PDF öffnen. Beide stehen hinten, jeder auf einer eigenen Seite. Oben steht **Noch nicht geprüft**.
4. **`abrechner`:** **Prüfung abschließen**, PDF öffnen. Der Hinweis ist weg, unter **Freigaben** steht die Prüfung.

## Abrechnung als PDF

Die erste Seite zeigt die Reise, die Erstattung mit steuerfreiem und steuerpflichtigem Teil, das Taggeld nach Tagen, die Liste der Belege (bei Fremdwährung mit Betrag laut Beleg und Kurs) und die Freigaben. Dahinter kommen die Belege. Vorsteuer und Bemerkungen stehen nicht darin. Das PDF entsteht bei jedem Aufruf neu und wird nicht gespeichert.

**Firmenauftritt:** Logo, Hausschrift, Farbe und Firmendaten liegen am Server im Ordner `branding`, den Git ignoriert. Was hineingehört, steht in [branding/README.md](branding/README.md). Ohne Dateien gilt ein neutrales Layout.

- Fotos werden auf rund 200 dpi verkleinert, die Originale bleiben in reikos. Von langen PDF erscheinen die ersten 30 Seiten.
- Ein Beleg, der sich nicht lesen lässt (beschädigt oder mit Passwort), fehlt im PDF. An seiner Stelle steht ein Hinweis.

## Belege mit dem Handy

Am PC zeigt die Reise einen QR-Code. Wer ihn scannt, kann ohne Anmeldung Fotos und PDF zu dieser einen Reise hochladen. Betrag und Datum ergänzt die reisende Person am PC, erst dann zählt der Beleg.

- **Der Code erlaubt nur das Hochladen.** Die Seite am Handy zeigt von der Reise nur die Nummer. Er gilt 10 Minuten. Ein neuer Code, **Fertig** oder das Einreichen beenden ihn früher. Abmelden am PC beendet ihn nicht.
- Den Schlüssel im Code speichert reikos nur als Hashwert. Er steht aber in der Adresse und damit im Protokoll eines vorgeschalteten Webservers, falls dieser Adressen mitschreibt.
- **Adresse im Code:** `BASIS_URL` aus der `.env`. Ist sie leer, gilt die Adresse, unter der reikos am PC geöffnet ist.
- Das Handy verkleinert Fotos vor dem Senden auf höchstens 2400 Pixel. Dabei fallen Angaben wie der Aufnahmeort weg. Schlägt das fehl, geht das Original hinaus.
- Je Reise können höchstens 20 Dateien auf ihre Angaben warten. Solange eine wartet, lässt sich die Reise weder einreichen noch stornieren.
- **Für unterwegs** ohne VPN müsste reikos von außen erreichbar sein, und dann nur mit HTTPS.

## Anmeldung

Die Rolle kommt aus den LDAP-Gruppen (`LDAP_GRUPPE_REISENDE`, `LDAP_GRUPPE_ABRECHNER`) und wird bei jeder Anmeldung neu gelesen. Wer in keiner der beiden Gruppen ist, kommt nicht hinein. Konten hängen an der festen Kennung im Verzeichnis (`entryUUID`), nicht an Name oder E-Mail-Adresse. Eine Sitzung gilt 12 Stunden. Nach zehn Fehlversuchen ist ein Benutzername bis zu fünf Minuten gesperrt.

Für ein anderes Verzeichnis die Werte `LDAP_…` in der `compose.yml` anpassen und `ldaps://` verwenden. Läuft reikos hinter HTTPS, zusätzlich `HTTPS: ja` setzen, dann überträgt der Browser das Sitzungscookie nur verschlüsselt. Ein weiterer Weg wie OIDC schließt in `internal/auth` an `Starte` an.

## E-Mails

Wer am Zug ist, bekommt eine E-Mail. Die Adresse kommt aus dem Verzeichnis (Attribut `mail`) und wird bei jeder Anmeldung neu gelesen.

| Anlass | An |
|---|---|
| Antrag gesendet oder erneut gesendet, Abrechnung eingereicht | Abrechner, außer der eigenen Reise. Mit `EMAIL_ABRECHNUNG` nur an dieses Postfach |
| Genehmigt, abgelehnt, zurückgegeben, geprüft, wieder geöffnet | Reisende Person |
| Reise nach EU, EWR, Schweiz oder Vereinigtes Königreich genehmigt | `EMAIL_A1`, mit allen Angaben für die A1-Bescheinigung |
| Bei so einer Reise ändern sich vor ihrem Ende Tage oder Orte, oder sie wird storniert | `EMAIL_A1` |

**In der Testinstanz geht nichts hinaus.** Alle E-Mails landen im Testpostfach unter `http://<server>:8025`, Benutzer `test`, Passwort aus `TEST_PASSWORD`. Ein Neustart leert es. Für einen echten Mailserver die Zeilen `SMTP_…`, `EMAIL_…` und `BASIS_URL` in der `.env` ausfüllen.

- Wer sich noch nie oder seit mehr als 90 Tagen nicht angemeldet hat, bekommt als Abrechner keine E-Mails. Ein gemeinsames Postfach vermeidet das.
- Antwortet der Mailserver nicht, versucht es reikos rund drei Tage lang immer wieder. Was danach liegt oder endgültig abgelehnt wurde, zeigt `docker compose exec db psql -U reikos -c "SELECT an, betreff, fehler FROM emails WHERE naechster IS NULL"`. Jeder Fehlversuch steht auch in `docker compose logs reikos`.
- Nach dem Versand löscht reikos die E-Mail aus der Datenbank.

### E-Mails testen

1. **`reisender`** und **`abrechner`** melden sich einmal an, damit ihre Adressen bekannt sind.
2. **`reisender`:** eine Reise nach München senden. Im Testpostfach erscheint binnen Sekunden „Reise zu genehmigen“ an `abrechner@example.com`.
3. **`abrechner`:** genehmigen. Es kommen „Reise genehmigt“ an `reisender@example.com` und „A1-Bescheinigung nötig“ an `a1@example.com`.
4. **`reisender`:** Rückkehr und Einreise um einen Tag verschieben. Es kommt „A1-Bescheinigung: Angaben geändert“, sofern die Reise noch nicht vorbei ist.

## Löschen nach der Aufbewahrungsfrist

`AUFBEWAHRUNG_JAHRE` in der `.env` legt fest, nach wie vielen Jahren reikos Reisen endgültig löscht. **Leer (vorbelegt) heißt: nie.** Weniger als 7 nimmt das Programm nicht an. Geprüft wird beim Start und danach alle 24 Stunden.

- **Beginn der Frist:** das Ende des Kalenderjahres, in dem die Reise endete. Kam der letzte Eintrag im Verlauf erst in einem späteren Jahr, zählt dieses. Mit 7 Jahren verschwindet eine Reise vom Dezember 2026, geprüft im Jänner 2027, am 1.1.2035.
- **Gelöscht werden** geprüfte, ausbezahlte, stornierte, abgelehnte und zurückgezogene Reisen, jeweils samt Belegen, Dateien vom Handy und Verlauf. Dazu kommen nicht zustellbare E-Mails aus dieser Zeit und Konten, die ebenso lange nicht verwendet wurden und zu keiner Reise mehr gehören.
- **Es bleiben** Reisen, die noch beantragt, genehmigt oder eingereicht sind. Ihre Nummern stehen als Warnung in `docker compose logs reikos`. Auch Projekte bleiben.
- **Sicherungen** und schon heruntergeladene PDF enthalten die Daten weiterhin. Sie brauchen eine eigene Löschregel.

Vor dem Einschalten mit der Buchhaltung klären:

- Unterlagen zu einem anhängigen Abgabenverfahren sind länger aufzubewahren. So lange die Einstellung leeren, für einzelne Reisen geht das nicht.
- Bei abweichendem Wirtschaftsjahr läuft die Frist erst ab dem Ende des Kalenderjahres, in dem das Wirtschaftsjahr endet. Dann ein Jahr mehr eintragen.
- Für geförderte Projekte können längere Fristen gelten.

### Löschen testen

Nur auf einer Testinstanz. Gelöschtes kommt nur aus einer Sicherung zurück.

1. Eine Reise bis **Prüfung abschließen** bringen und ihre Nummer merken, hier `R-2027-003`.
2. Am Server die Reise um zehn Jahre zurückdatieren:
   ```sh
   docker compose exec db psql -U reikos -c "UPDATE reisen SET von = von - interval '10 years', bis = bis - interval '10 years' WHERE nummer = 'R-2027-003'" -c "UPDATE verlauf SET zeit = zeit - interval '10 years' WHERE reise = (SELECT id FROM reisen WHERE nummer = 'R-2027-003')"
   ```
3. In der `.env` `AUFBEWAHRUNG_JAHRE=7` eintragen, `docker compose up -d`.
4. `docker compose logs reikos` meldet `geloescht=1`. Die Reise fehlt in allen Listen, die übrigen sind noch da.
5. `AUFBEWAHRUNG_JAHRE=` wieder leeren, `docker compose up -d`.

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
| `internal/rules` | Taggeld, Nächtigungsgeld, Kilometergeld, Fristen, Umsatzsteuer. Sätze mit Gültigkeitsdatum in `rates.json` |
| `internal/trip` | Ablauf, Rechte und Prüfungen, Schnittstelle `Speicher` |
| `internal/auth` | LDAP, Sitzungen, Sperre nach Fehlversuchen |
| `internal/mail` | Versand des Postausgangs über SMTP |
| `internal/rates` | Wechselkurse der EZB über Frankfurter |
| `internal/postgres` | Speicherung. Migrationen in `migrations/`, sie laufen beim Start |
| `internal/pdf` | Setzt die Abrechnung samt Belegen als PDF, liest den Firmenauftritt |
| `internal/web` | Oberfläche (HTML vom Server, wenig JavaScript ohne Framework) |
| `internal/sample` | Erfundene Reisen und Belege |

Gerechnet wird nur auf dem Server, in ganzen Cent. Die Berechnung wird mit dem Antrag gespeichert: Neue Sätze ändern bestehende Reisen nicht.

Nach der Genehmigung trägt die reisende Person ein, wie die Reise tatsächlich verlaufen ist. Nur dabei wird neu gerechnet, mit den Einstellungen von diesem Tag. Ziel, Zweck und Projekt bleiben wie genehmigt. Der Verlauf hält zu jeder Änderung Person, Zeit, alten und neuen Wert fest, bei Belegen ab dem ersten Einreichen. Ab dem Einreichen stehen die Beträge fest.

Stellt sich nach der Prüfung ein Fehler heraus, öffnet ein Abrechner sie mit Begründung wieder, nie die eigene. Die Abrechnung ist dann wieder in Prüfung und lässt sich auch zurückgeben. Der Verlauf hält die bisher geprüfte und die neue Erstattung fest. Die Auswertung eines schon abgerechneten Monats kann sich dadurch ändern. Ausbezahlte Reisen lassen sich nicht wieder öffnen.

## Auswertung

Abrechner sehen unter **Auswertung** die Summen eines Monats oder eines Jahres: je Ersatz (Taggeld, Nächtigungsgeld, Kilometergeld, Belege), je Projekt, je Person und je Reise. Ein Klick auf ein Projekt oder eine Person schränkt alles darauf ein, beides zusammen geht auch.

- Gezählt werden geprüfte und ausbezahlte Reisen, auch die eigenen. Eine Reise zählt zur Gänze in dem Monat, in dem sie endet.
- Zusammengefasst wird nach der Projektnummer. Angezeigt wird der heutige Name, auch wenn die Reise unter einem früheren beantragt wurde.

## Was gerechnet wird

- **Taggeld Inland:** 30 €. Dauert die Reise über 3 Stunden, zählt jede angefangene Stunde ein Zwölftel, höchstens zwölf je Kalendertag oder je 24 Stunden. Je gestelltem Mittag- oder Abendessen minus 15 €, nie unter null.
- **Taggeld Ausland:** 173 Länder- und Ortssätze. Der Auslandssatz gilt vom Grenzübertritt bei der Ausreise bis zur Einreise, bei Flügen vom Abflug bis zur Landung am inländischen Flughafen. Das Inland bekommt die Zwölftel, die übrig bleiben. Dauert der Aufenthalt im Ausland höchstens 3 Stunden, gilt dafür der Inlandssatz. Ein gestelltes Essen kürzt nicht, bei zwei bleibt ein Drittel.
- **Nächtigungsgeld:** 17 € im Inland, sonst der Satz des Landes, in dem der größte Teil der Nacht liegt. Entfällt bei Hotelrechnung oder gestelltem Quartier.
- **Kilometergeld:** 0,50 € für Pkw.

`TAGGELD_METHODE` in der `.env` legt fest, ob nach Kalendertagen (`kalendertag`, vorbelegt) oder nach 24 Stunden (`24stunden`) gerechnet wird. Die Einstellung gilt für neue Reisen und wenn jemand die Reisedaten anpasst. Das Beispiel Wien–Frankfurt mit dem Auto aus den Lohnsteuerrichtlinien (Montag 7:00 bis Dienstag 18:10, Grenze 11:15 und 15:00) ergibt 70,60 € nach Kalendertagen und 67,07 € nach 24 Stunden.

### Private Tage

Wer eine Dienstreise privat verlängert oder unterbricht, hakt die privaten Tage im Tagesplan an, im Antrag oder nach der Genehmigung. Mindestens ein Tag muss dienstlich sein.

- **Taggeld** gibt es für private Tage keines. Nach 24 Stunden gerechnet laufen die Zeiträume an ihnen nicht weiter.
- **Nächtigungsgeld** entfällt für Nächte, die an einem privaten Tag beginnen.
- **An- und Abreisetag** zählen als dienstlich, außer man hakt sie selbst an.
- **Fristen:** Private Tage zählen nicht zu den 5, 15 und 183 Tagen, wohl aber zur Höchstdauer von 30 Reisetagen.
- **Belege und Kilometer** kürzt reikos nicht. Der Abrechner bekommt einen Hinweis, auch bei Belegen mit dem Datum eines privaten Tages.
- **Überwiegend privat:** Ist mehr als die Hälfte der Werktage zwischen An- und Abreise privat, weist reikos darauf hin. Dann sind Fahrtkosten und das Taggeld für An- und Abreise möglicherweise nicht mehr voll dienstlich.

Die Lohnsteuerrichtlinien regeln solche Reisen nur für Werbungskosten (Rz 281, 295 bis 295d, 314a, 318). Dass dasselbe für den Ersatz durch den Dienstgeber gilt, ist eine Annahme.

### Steuerpflichtiger Anteil

Steuerfrei ist höchstens, was oben steht. Zahlt der Dienstgeber mehr, ist der Rest steuerpflichtig. Verglichen wird je Tag (oder je 24 Stunden) und je Land. Was er zahlt, steht in der `.env` und gilt für neue Reisen und wenn jemand die Reisedaten anpasst:

| Einstellung | Bedeutung | Vorgabe |
|---|---|---|
| `ZAHLUNG_TAGGELD`, `ZAHLUNG_NAECHTIGUNG` | Betrag je vollem Tag und je Nacht im Inland | leer: steuerfreier Satz |
| `ZAHLUNG_AUSLAND_PROZENT` | Aufschlag auf alle Auslandssätze | leer: kein Aufschlag |
| `ZAHLUNG_ESSEN_KUERZEN` | `nein`: Ein gestelltes Essen kürzt die Zahlung nicht, nur die steuerfreie Grenze | `ja` |
| `VORSTEUER_TAGGELD` | `ja`: Vorsteuer aus Taggeld und Nächtigungsgeld abziehen | `nein` |

**Fristen am selben Einsatzort** rechnet das Programm nicht selbst ein. Es zählt die Tage auf erfassten Reisen derselben Person und weist den Abrechner hin: mehr als 5 Tage durchgehend oder wöchentlich, mehr als 15 Tage im Kalenderjahr, mehr als 183 Tage in 24 Monaten. Nach mehr als sechs Monaten ohne Einsatz beginnt die Zählung neu. Ob die Grenze gilt, hängt von Entfernung und Tätigkeit ab. Der Abrechner legt deshalb fest, ab welchem Tag das Taggeld voll steuerpflichtig ist.

### Umsatzsteuer und Vorsteuer

- **Belege:** mehrere Sätze je Beleg (20, 13, 10 und seit 1.7.2026 4,9 %, dazu 0 %). Der Steuerbetrag wird herausgerechnet und lässt sich korrigieren. Ausländische Belege enthalten keine österreichische Umsatzsteuer.
- **Kein Abzug als Vorgabe** bei Treibstoff, Maut, Parken, Mietwagen, eigenem Essen und Geschäftsessen. Der Abrechner kann jeden Beleg anders einstufen, etwa bei einem reinen Elektroauto.
- **Taggeld und Nächtigungsgeld:** 10 % herausgerechnet, nur bei Inlandsreisen und nur aus dem steuerfreien Teil. Vorgabe ist `nein`: Ein zu Unrecht abgezogener Betrag wäre eine Steuernachzahlung, ein nicht abgezogener lässt sich nachholen.
- **Auswertung:** Summen über alle geprüften Reisen, für Abrechner, siehe [Auswertung](#auswertung). Sie ersetzt keine Buchung.

### Belege in Fremdwährung

Der Beleg wird mit Betrag und Währung erfasst, erstattet wird in Euro. Beim Speichern holt reikos den Kurs der Europäischen Zentralbank vom Belegdatum. An Wochenenden und Feiertagen gilt der letzte Kurs davor, bei einem Datum in der Zukunft der letzte verfügbare. Betrag, Währung, Kurs und Kursdatum werden mit dem Beleg gespeichert. Neu geholt wird der Kurs nur, wenn sich Währung oder Belegdatum ändern oder ein eigener Kurs entfernt wird.

- **Eigener Kurs:** geht immer vor, etwa bei gewechseltem Bargeld. Nötig ist er, wenn kein Kurs abrufbar ist, und bei Währungen ohne EZB-Kurs. Der Abrechner bekommt einen Hinweis.
- **Kreditkarte:** Steht der Betrag in Euro auf der Abrechnung, kann man ihn direkt in Euro eintragen.
- **Umsatzsteuer:** Ein Beleg in Fremdwährung gilt als ausländisch und enthält keine österreichische Umsatzsteuer.
- **Quelle:** der freie Dienst [Frankfurter](https://frankfurter.dev), beschränkt auf die Kurse der EZB. Übertragen werden nur Währung und Datum, der Dienst sieht außerdem die IP-Adresse des Servers. `KURSE_URL` in der `.env` stellt auf eine eigene Instanz um, leer gesetzt schaltet es die Abfrage ab.

### Quellen

| Was | Quelle |
|---|---|
| Auslandssätze | [Verordnung über die Reisezulagen im Ausland](https://www.ris.bka.gv.at/GeltendeFassung.wxe?Abfrage=Bundesnormen&Gesetzesnummer=20001671), BGBl. II Nr. 434/2001, zuletzt geändert durch BGBl. I Nr. 143/2024. Abgeglichen mit der [Liste der WKO](https://www.wko.at/sbg/entlohnung/auslandsreise-kostensaetze), Stand 1.1.2026 |
| Inlandssätze | [§ 26 Z 4 EStG 1988](https://ris.bka.gv.at/Dokumente/Bundesnormen/NOR40279890/NOR40279890.html) |
| Aufteilung, Flug, Essen, Beispiele | [Lohnsteuerrichtlinien 2002, Rz 722 bis 729](https://linda.lindeverlag.at/Dokument/76545_10___5___1___3___2/) (Abdruck im Linde Verlag) |
| Steuerpflichtiger Teil | Lohnsteuerrichtlinien, Rz 722 und 724, Rechenbeispiele der [WKO](https://www.wko.at/noe/gewerbe-handwerk/bau/taggeld-abgaben.pdf) |
| Fristen | Lohnsteuerrichtlinien, [Rz 718](https://linda.lindeverlag.at/Dokument/76545_10___5___1___3/) (5 und 15 Tage), Rz 721 (6 Monate) und [Rz 735 bis 740c](https://linda.lindeverlag.at/Dokument/76545_10___5___3/) (§ 3 Abs. 1 Z 16b EStG) |
| Private Tage | Lohnsteuerrichtlinien, [Rz 281](https://linda.lindeverlag.at/Dokument/76545_5___6___2/), [Rz 295 bis 295d](https://linda.lindeverlag.at/Dokument/76545_5___6___6___2/), [Rz 314a](https://linda.lindeverlag.at/Dokument/76545_5___6___7___7/), [Rz 318](https://linda.lindeverlag.at/Dokument/76545_5___6___8/), [VwGH 27.1.2011, 2010/15/0197](https://www.jusline.at/entscheidung/874690) |
| Aufbewahrungsfrist | [§ 132 BAO](https://www.jusline.at/gesetz/bao/paragraf/132), [WKO](https://www.wko.at/steuern/aufbewahrungspflichten) |
| Umsatzsteuersätze | [§ 10 UStG 1994](https://www.jusline.at/gesetz/ustg/paragraf/10), Fassung ab 1.7.2026 |
| Vorsteuer aus Pauschalen | [§ 13 UStG 1994](https://www.jusline.at/gesetz/ustg/paragraf/13), [Unternehmensserviceportal](https://www.usp.gv.at/themen/steuern-finanzen/umsatzsteuer-ueberblick/weitere-informationen-zur-umsatzsteuer/vorsteuerabzug-und-rechnung/vorsteuer-bei-tages-und-naechtigungsgeldern.html), [WKO](https://www.wko.at/steuern/geschaeftsreisen-unternehmen) |
| Kein Abzug bei Pkw, Bewirtung | [Unternehmensserviceportal](https://www.usp.gv.at/themen/steuern-finanzen/umsatzsteuer-ueberblick/weitere-informationen-zur-umsatzsteuer/vorsteuerabzug-und-rechnung/ausnahmen-vom-vorsteuerabzug.html) |
| Nächtigung, Grenzorte | § 25 und § 25d der Reisegebührenvorschrift. Grenzort: Ortsgrenze höchstens 15 km Luftlinie von der Bundesgrenze |

Abgerufen am 1. und 2.1.2027. Ein neuer Satz kommt in `internal/rules/rates.json` als weiterer Eintrag mit eigenem Datum `ab` dazu, der alte bleibt stehen.

## Vereinfacht oder noch nicht enthalten

Die Regeln sind nicht von einer Personalverrechnung geprüft. **Annahmen, zu denen die Quellen nichts sagen:**

- Arbeitet jemand an einem Tag in mehreren Ländern, werden die Auslandszwölftel nach Aufenthaltsdauer geteilt.
- Mittagessen gilt als 12 Uhr, Abendessen als 19 Uhr. Das entscheidet, ob ein Essen den Inlands- oder den Auslandsanteil kürzt.
- Die Kürzung um 15 € je Essen gilt auch an angebrochenen Tagen voll.
- Für die 3-Stunden-Grenze zählen mehrere Länder ohne Heimkehr dazwischen zusammen.
- Als Nacht zählen 22 bis 6 Uhr. Jeder Wechsel des Kalendertags zählt als Nacht.
- Private Tage: Eine Nacht gehört zu dem Tag, an dem sie beginnt. Die Richtlinien nennen dazu keine ausdrückliche Regel.
- Belege in Fremdwährung werden zum EZB-Kurs vom Belegdatum umgerechnet, nicht zum Kurs der Zahlung.
- Parken zählt zu den Kosten für Pkw. Die Quellen nennen Garagen und Maut, Parkgebühren aber nicht ausdrücklich.
- Aus steuerpflichtigem Taggeld wird keine Vorsteuer abgezogen, auch nicht, wenn nur eine Frist überschritten ist.
- Nach 24 Stunden gerechnet gehört ein Zeitraum zu dem Tag, an dem er beginnt. Ab diesem Tag wirkt eine Frist. Der Inlandsanteil einer Auslandsreise zählt dabei ganz zum ersten Reisetag.
- Einsatzorte werden nach Land und Schreibweise verglichen, nicht nach politischer Gemeinde. An- und Abreisetage zählen mit.

**Offene Fragen an die Buchhaltung:**

- Wird Vorsteuer aus Taggeld und Nächtigungsgeld abgezogen? Falls ja, auch aus dem Inlandsanteil einer Auslandsreise?
- Gilt Parken als Pkw-Kosten ohne Abzug?
- Welcher Kurs gilt für Belege in Fremdwährung: EZB-Kurs vom Belegdatum oder die Kreditkartenabrechnung? Werden Gebühren der Karte ersetzt?
- Gibt es reine Elektroautos, bei denen der Abzug zusteht?

**Offene Fragen an die Personalverrechnung:**

- Zahlt der Dienstgeber mehr als die steuerfreien Sätze, oder kürzt er bei gestelltem Essen nicht?
- Fallen Einsätze beim Kunden unter Außendienst nach § 3 Abs. 1 Z 16b EStG? Dann gelten die Fristen nicht.
- Wird eigenes Essen gegen Beleg ersetzt, wie wird das Taggeld dann gekürzt?
- Gelten bei privat verlängerten Reisen die Regeln der Richtlinien für gemischte Reisen auch für den Ersatz durch den Dienstgeber? Wer zahlt die Nacht vom letzten Arbeitstag auf den ersten privaten Tag, und wie werden die Fahrtkosten bei überwiegend privaten Reisen geteilt?

**Kollektivvertrag:** Gerechnet wird nach dem Steuerrecht, nicht nach einem Kollektivvertrag. Offene Fragen zum [IT-Kollektivvertrag 2026](https://www.gpa.at/content/dam/gpa/downloads/kollektivvertrag/elektro,-it,-telekom/it/2026/Kollektivvertrag_IT_2026.pdf), § 8 Abs. 3:

- Er spricht von „jedem vollen Kalendertag“. Ist damit die Abrechnung nach Kalendertagen vorgegeben?
- Kein Taggeld für Reisen „bis zu drei Stunden an einem Kalendertag“. Entfällt es damit auch am An- oder Abreisetag mit höchstens 3 Stunden? Hier zählt die Dauer der ganzen Reise.
- Ab dem 31. Tag am selben Ort minus 25 %. Hier fehlt das, Reisen sind auf 30 Tage begrenzt.
- Die Sätze ab 2025 gelten laut Fußnote erst für Dienstreisen ab 1.4.2026. Für frühere Reisen wird hier zu viel gerechnet.

**Nicht enthalten:**

- Für Länder ohne eigenen Satz in der Verordnung ist keine Reise möglich. Die Verordnung führt noch „Jugoslawien“, aber zum Beispiel nicht Serbien.
- Ob ein Ort ein Grenzort ist, prüft das Programm nicht.
- Alle Zeiten sind österreichische Zeit. Die Zeitumstellung bleibt unberücksichtigt.
- Keine Jahresgrenze und keine Mitfahrenden beim Kilometergeld.
- Ob ein Beleg alle Merkmale einer Rechnung hat, prüft das Programm nicht. Die Vorsteuer aus Belegen ist daher vorläufig.
- Keine Prüfung, ob das Ziel weit genug vom Dienstort entfernt ist.
- Die A1-Bescheinigung beantragt reikos nicht selbst, es meldet nur die Angaben dafür. Für Länder außerhalb von EU, EWR, Schweiz und Vereinigtem Königreich meldet es nichts, dort können andere Bescheinigungen nötig sein.
- Nach der Genehmigung braucht es für ein anderes Ziel einen neuen Antrag. Eine Reise mit Belegen lässt sich nicht stornieren, für Stornokosten einer entfallenen Reise gibt es noch keinen Ablauf. Buchen, Auszahlen, Export und Vorschüsse fehlen.
- Die Vorschläge für Zielorte sind fest eingetragen (`internal/trip/trip.go`).
- Eine geänderte Gruppe im Verzeichnis wirkt erst bei der nächsten Anmeldung. Ein gesperrtes Konto bleibt bis zum Ende der Sitzung angemeldet.
- Projekte haben nur Nummer und Name, kein Budget. Eine Reise gehört zu genau einem Projekt.
- Keine Verwaltung von Benutzern, keine Vertretung.
- Belegbeträge werden von Hand eingegeben und nicht mit dem Bild verglichen.

## Fremde Bestandteile

Die Schrift Geist steht unter der SIL Open Font License (`internal/web/static/GEIST-LICENSE.txt`, für die PDF `internal/pdf/fonts/GEIST-LICENSE.txt`), die Go-Module `pgx`, `go-ldap` und `fpdf` unter der MIT-Lizenz, `pdfcpu` unter der Apache-Lizenz 2.0, `oksvg`, `rasterx`, `rsc.io/qr` und `golang.org/x/image` unter der BSD-Lizenz. Farben und Maße orientieren sich am Aussehen von TasmoFleet, Code wurde nicht übernommen.

Im Docker-Image liegen die vollen Lizenztexte von Go, der Schrift und allen eingebauten Modulen unter `/licenses`. `licenses.sh` sammelt sie bei jedem Bau. Fehlt einer, bricht der Bau ab. Ansehen: `docker compose cp reikos:/licenses .`

Die Stammzertifikate im Image stammen von Mozilla (Paket `ca-certificates` von Alpine) und stehen unter der [MPL 2.0](https://www.mozilla.org/MPL/2.0/).

## Lizenz

Required Notice: Copyright (c) 2027 Noschvie (https://github.com/Noschvie/reikos)

reikos steht unter der [PolyForm Noncommercial License 1.0.0](LICENSE). Für nicht kommerzielle Zwecke ist die Nutzung frei. **Kommerzielle Nutzung, auch intern in einem Unternehmen, braucht eine gesonderte Lizenz.** Wie man sie anfragt, steht in [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md).

SPDX-License-Identifier: `PolyForm-Noncommercial-1.0.0`

Fassungen, die vor der Umstellung unter der AGPL-3.0-or-later veröffentlicht wurden, bleiben unter dieser Lizenz. Die fremden Bestandteile oben behalten ihre eigenen Lizenzen.
