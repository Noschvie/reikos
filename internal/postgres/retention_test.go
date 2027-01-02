// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/trip"
)

func TestLoeschenNachAufbewahrung(t *testing.T) {
	ctx := t.Context()
	adresse := pgtest.Adresse(t)
	db := pgtest.Oeffne(t, adresse)
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(ctx)
	tu := func(anweisung string, werte ...any) {
		t.Helper()
		_, err := c.Exec(ctx, anweisung, werte...)
		muss(t, err)
	}
	zahl := func(anweisung string) (n int) {
		t.Helper()
		muss(t, c.QueryRow(ctx, anweisung).Scan(&n))
		return n
	}

	staende := []trip.Stand{trip.Beantragt, trip.Genehmigt, trip.Eingereicht, trip.Geprueft, trip.Bezahlt, trip.Storniert, trip.Abgelehnt, trip.Zurueckgezogen}
	var offen, beendet []string
	for _, s := range staende {
		nr, _ := bis(t, db, d, rene, anna, s)
		if slices.Contains([]trip.Stand{trip.Beantragt, trip.Genehmigt, trip.Eingereicht}, s) {
			offen = append(offen, nr)
		} else {
			beendet = append(beendet, nr)
		}
	}
	spaeter, _ := bis(t, db, d, rene, anna, trip.Geprueft)
	geprueft := beendet[0]
	// Alle Einträge liegen in der letzten Sekunde des Jahres 2027 in Wien. Nur
	// eine Reise wurde erst danach fertig geprüft.
	tu("UPDATE verlauf SET zeit = '2027-12-31 23:59:59 Europe/Vienna'")
	tu("UPDATE verlauf SET zeit = '2028-01-01 00:00 Europe/Vienna' WHERE id = (SELECT max(v.id) FROM verlauf v JOIN reisen r ON r.id = v.reise WHERE r.nummer = $1)", spaeter)
	tu("INSERT INTO fotos (reise, typ, datei) SELECT id, 'image/png', 'x' FROM reisen WHERE nummer = $1", geprueft)
	tu("INSERT INTO handyzugaenge SELECT id, 'x', now() FROM reisen WHERE nummer = $1", geprueft)
	tu("INSERT INTO emails (an, betreff, inhalt, angelegt, naechster) VALUES ('a', 'alt', '', '2027-06-01', NULL), ('a', 'neu', '', '2028-06-01', NULL)")
	tu("UPDATE benutzer SET angemeldet = '2027-06-01'")
	tu("INSERT INTO benutzer (anbieter, kennung, name, rolle, angemeldet) VALUES ('test', 'weg', 'weg', 'reisender', '2027-06-01'), ('test', 'neu', 'neu', 'reisender', '2028-06-01')")

	// Jede Tabelle, die auf Reisen verweist, muss hier vorkommen, auch künftige.
	zeilen, err := c.Query(ctx, "SELECT conrelid::regclass::text FROM pg_constraint WHERE contype = 'f' AND confrelid = 'reisen'::regclass")
	muss(t, err)
	tabellen, err := pgx.CollectRows(zeilen, pgx.RowTo[string])
	muss(t, err)
	zuGeprueft := func(tabelle string) int {
		return zahl("SELECT count(*) FROM " + tabelle + " WHERE reise NOT IN (SELECT id FROM reisen WHERE nummer <> '" + geprueft + "')")
	}
	for _, tab := range tabellen {
		if zuGeprueft(tab) == 0 {
			t.Errorf("%s: der Test legt nichts an", tab)
		}
	}

	nummern := func() (l []string) {
		t.Helper()
		reisen, err := db.Reisen(ctx)
		muss(t, err)
		for _, r := range reisen {
			l = append(l, r.Nummer)
		}
		slices.Sort(l)
		return l
	}
	alle := nummern()

	if _, err := db.LoescheAbgelaufene(ctx, 6, time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil || !slices.Equal(nummern(), alle) {
		t.Errorf("weniger als 7 Jahre angenommen: %v", err)
	}
	// Silvester 2034, 23:59:59 in Wien: noch nichts.
	wende := time.Date(2034, 12, 31, 23, 0, 0, 0, time.UTC)
	g, err := db.LoescheAbgelaufene(ctx, 7, wende.Add(-time.Second))
	muss(t, err)
	if g.BisJahr != 2026 || g.Reisen != 0 || len(g.Offen) != 0 || !slices.Equal(nummern(), alle) {
		t.Errorf("vor Ablauf: %+v", g)
	}
	// Ein Jahr mehr verschiebt die Frist.
	g, err = db.LoescheAbgelaufene(ctx, 8, wende)
	muss(t, err)
	if g.Reisen != 0 {
		t.Errorf("8 Jahre: %+v", g)
	}

	g, err = db.LoescheAbgelaufene(ctx, 7, wende)
	muss(t, err)
	if g.BisJahr != 2027 || g.Reisen != len(beendet) || !slices.Equal(g.Offen, offen) {
		t.Errorf("nach Ablauf: %+v, offen %v", g, offen)
	}
	if soll := append(slices.Clone(offen), spaeter); !slices.Equal(nummern(), soll) {
		t.Errorf("übrig %v, soll %v", nummern(), soll)
	}
	for _, tab := range tabellen {
		if n := zuGeprueft(tab); n != 0 {
			t.Errorf("%s: %d Zeilen übrig", tab, n)
		}
	}
	// Was bleibt, ist vollständig.
	if r := lade(t, d, anna, spaeter); len(r.Belege) != 1 || len(r.Verlauf) != 4 {
		t.Errorf("%s: %d Belege, %d Einträge", spaeter, len(r.Belege), len(r.Verlauf))
	}
	if n := zahl("SELECT count(*) FROM emails WHERE betreff = 'alt'"); n != 0 {
		t.Error("alte E-Mail übrig")
	}
	if n := zahl("SELECT count(*) FROM emails WHERE betreff = 'neu'"); n != 1 {
		t.Error("neuere E-Mail gelöscht")
	}
	if n := zahl("SELECT count(*) FROM benutzer WHERE kennung IN ('rene', 'anna', 'neu')"); n != 3 || zahl("SELECT count(*) FROM benutzer") != 3 {
		t.Errorf("Konten falsch gelöscht, %d", n)
	}

	g, err = db.LoescheAbgelaufene(ctx, 7, wende.AddDate(1, 0, 0))
	muss(t, err)
	if g.Reisen != 1 || !slices.Equal(nummern(), offen) {
		t.Errorf("ein Jahr später: %+v, %v", g, nummern())
	}
}

// Die Frist läuft auch dann ab dem Ende der Reise, wenn alle Einträge älter sind.
func TestAufbewahrungAbReiseende(t *testing.T) {
	ctx := t.Context()
	adresse := pgtest.Adresse(t)
	db := pgtest.Oeffne(t, adresse)
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	bis(t, db, d, rene, anna, trip.Storniert)
	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(ctx)
	_, err = c.Exec(ctx, "UPDATE verlauf SET zeit = '2026-12-01'")
	muss(t, err)
	for i, jahr := range []int{2034, 2035} { // 2034 bleibt sie, 2035 verschwindet sie
		g, err := db.LoescheAbgelaufene(ctx, 7, time.Date(jahr, 6, 1, 0, 0, 0, 0, time.UTC))
		muss(t, err)
		if g.Reisen != i {
			t.Errorf("%d: %+v", jahr, g)
		}
	}
}
