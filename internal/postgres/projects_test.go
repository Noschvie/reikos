// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// Umbenennen und Sperren wirkt auf neue Reisen, nie auf bestehende.
func TestProjekteUndReisen(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	l, err := d.Projekte(ctx, anna)
	muss(t, err)
	id := l[0].ID
	muss(t, d.ProjektUmbenennen(ctx, anna, id, "  Portal \t neu "))

	auswahl := func(bisher string, soll ...string) {
		t.Helper()
		if l, err := d.Projektauswahl(ctx, bisher); err != nil || !reflect.DeepEqual(l, soll) {
			t.Errorf("Auswahl %q, %v, erwartet %q", l, err, soll)
		}
	}
	auswahl("", "2041 Portal neu")
	auswahl("2041 Kundenportal", "2041 Kundenportal", "2041 Portal neu")
	var ef rules.Eingabefehler
	if _, err := d.Beantrage(ctx, rene, antrag()); !errors.As(err, &ef) {
		t.Errorf("alter Name für neue Reise: %v", err)
	}

	muss(t, d.ProjektSperren(ctx, anna, id, true))
	auswahl("2041 Portal neu", "2041 Portal neu")
	if l, err := d.Projektauswahl(ctx, ""); err != nil || len(l) != 0 {
		t.Errorf("gesperrt und wählbar: %q, %v", l, err)
	}
	a := antrag()
	a.Projekt = "2041 Portal neu"
	if _, err := d.Beantrage(ctx, rene, a); !errors.As(err, &ef) {
		t.Errorf("gesperrtes Projekt für neue Reise: %v", err)
	}
	// Ein Wechsel auf das gesperrte Projekt geht nicht, das bisherige bleibt.
	if err := d.Aendere(ctx, rene, nr, a, 1); !errors.As(err, &ef) {
		t.Errorf("Wechsel auf gesperrtes Projekt: %v", err)
	}
	a = antrag()
	a.Zweck = "Abnahme"
	muss(t, d.Aendere(ctx, rene, nr, a, 1))
	muss(t, d.Entscheide(ctx, anna, nr, trip.Ablehnen, 2, "nein"))
	muss(t, d.Aendere(ctx, rene, nr, a, 3)) // erneut senden
	if r := lade(t, d, anna, nr); r.Projekt != "2041 Kundenportal" || r.Zweck != "Abnahme" || r.Stand != trip.Beantragt {
		t.Errorf("%+v", r)
	}
	muss(t, d.ProjektSperren(ctx, anna, id, false))
	auswahl("", "2041 Portal neu")
}

func TestProjekteAngabenUndRechte(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	muss(t, d.ProjektAnlegen(ctx, anna, " "+strings.Repeat("Ä", 20)+" ", strings.Repeat("ö", 100)))
	muss(t, d.ProjektAnlegen(ctx, anna, "K1", "Messe"))
	for _, p := range [][2]string{{"", "x"}, {"1 2", "x"}, {strings.Repeat("1", 21), "x"}, {"1\x00", "x"}, {"1", " "}, {"1", strings.Repeat("x", 101)}, {"1", "\xff"}, {"k1", "schon da"}} {
		var ef rules.Eingabefehler
		if err := d.ProjektAnlegen(ctx, anna, p[0], p[1]); !errors.As(err, &ef) {
			t.Errorf("%q: %v", p, err)
		}
	}
	l, err := d.Projekte(ctx, anna)
	muss(t, err)
	if len(l) != 3 {
		t.Fatalf("%+v", l)
	}
	if err := d.ProjektUmbenennen(ctx, anna, 999, "x"); !errors.Is(err, trip.ErrNichtGefunden) {
		t.Errorf("unbekanntes Projekt: %v", err)
	}
	_, lesen := d.Projekte(ctx, rene)
	for name, err := range map[string]error{"lesen": lesen, "anlegen": d.ProjektAnlegen(ctx, rene, "9", "x"),
		"umbenennen": d.ProjektUmbenennen(ctx, rene, l[0].ID, "x"), "sperren": d.ProjektSperren(ctx, rene, l[0].ID, true), "löschen": d.ProjektLoeschen(ctx, rene, l[0].ID)} {
		if !errors.Is(err, trip.ErrVerboten) {
			t.Errorf("Reisender darf %s: %v", name, err)
		}
	}
	if nachher, err := d.Projekte(ctx, anna); err != nil || !reflect.DeepEqual(l, nachher) {
		t.Errorf("geändert: %+v, %v", nachher, err)
	}
}

// Auch eine stornierte Reise und ein alter Name halten das Projekt fest.
func TestProjektLoeschen(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	muss(t, d.ProjektAnlegen(ctx, anna, "3001", "Messe"))
	l, err := d.Projekte(ctx, anna)
	muss(t, err)
	portal, messe := l[0].ID, l[1].ID
	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	muss(t, d.ProjektUmbenennen(ctx, anna, portal, "Neu"))
	verwendet := func(wann string, id int64) {
		t.Helper()
		var ef rules.Eingabefehler
		if err := d.ProjektLoeschen(ctx, anna, id); !errors.As(err, &ef) {
			t.Errorf("%s gelöscht: %v", wann, err)
		}
	}
	verwendet("beantragt", portal)
	a := antrag()
	a.Zweck = "Abnahme"
	muss(t, d.Aendere(ctx, rene, nr, a, 1)) // behält den alten Namen
	verwendet("geändert", portal)

	// Mit dem Wechsel des Projekts wechselt auch der Verweis.
	a.Projekt = "3001 Messe"
	muss(t, d.Aendere(ctx, rene, nr, a, 2))
	muss(t, d.ProjektLoeschen(ctx, anna, portal))
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 3, ""))
	muss(t, d.Storniere(ctx, rene, nr, 4, "abgesagt"))
	verwendet("storniert", messe)
	if l, err := d.Projekte(ctx, anna); err != nil || len(l) != 1 || l[0].Reisen != 1 {
		t.Errorf("%+v, %v", l, err)
	}
	if err := d.ProjektLoeschen(ctx, anna, portal); !errors.Is(err, trip.ErrNichtGefunden) {
		t.Errorf("zweimal gelöscht: %v", err)
	}
}

// Entweder gibt es die Reise und das Projekt, oder beides nicht.
func TestProjektLoeschenGleichzeitigMitAntrag(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	for i := range 20 {
		nummer := fmt.Sprintf("G%d", i)
		muss(t, d.ProjektAnlegen(ctx, anna, nummer, "x"))
		l, err := d.Projekte(ctx, anna)
		muss(t, err)
		id := l[slices.IndexFunc(l, func(p trip.Projekt) bool { return p.Nummer == nummer })].ID
		var beantragt, geloescht error
		var wg sync.WaitGroup
		wg.Go(func() {
			a := antrag()
			a.Projekt = nummer + " x"
			_, beantragt = d.Beantrage(ctx, rene, a)
		})
		wg.Go(func() { geloescht = d.ProjektLoeschen(ctx, anna, id) })
		wg.Wait()
		for _, err := range []error{beantragt, geloescht} {
			var ef rules.Eingabefehler
			if err != nil && !errors.As(err, &ef) {
				t.Error(err)
			}
		}
		if (beantragt == nil) == (geloescht == nil) {
			t.Errorf("Antrag: %v, Löschen: %v", beantragt, geloescht)
		}
	}
}

// Projekte auf bestehenden Reisen sind nach dem Update wählbar.
func TestMigrationProjekte(t *testing.T) {
	ctx := t.Context()
	adresse := pgtest.Adresse(t)
	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(ctx)
	dateien, err := filepath.Glob("migrations/00[1-5]_*.sql")
	muss(t, err)
	for _, datei := range dateien {
		b, err := os.ReadFile(datei)
		muss(t, err)
		_, err = c.Exec(ctx, string(b))
		muss(t, err)
	}
	_, err = c.Exec(ctx, `
		CREATE TABLE schritte (nummer integer PRIMARY KEY, zeit timestamptz NOT NULL DEFAULT now());
		INSERT INTO schritte (nummer) SELECT generate_series(1, 5);
		INSERT INTO benutzer (anbieter, kennung, name, rolle) VALUES ('test', 'rene', 'rene', 'reisender');
		INSERT INTO reisen (nummer, inhaber, stand, ziel, projekt, zweck, adresse, von, bis, fahrt, kilometer, naechtigung, berechnung, land)
		SELECT 'R-2027-00' || i, 1, 'genehmigt', 'Graz', p, 'z', '', '2027-01-18 08:00', '2027-01-18 20:00', 'bahn', 0, 'hotel', '{}', 'AT'
		FROM unnest(ARRAY['2041 Kundenportal', '2041 Kundenportal', '1003 Aus und Weiterbildung']) WITH ORDINALITY v(p, i)`)
	muss(t, err)
	db := pgtest.Oeffne(t, adresse)
	l, err := db.Projekte(ctx)
	muss(t, err)
	if len(l) != 2 || l[0].Bezeichnung() != "1003 Aus und Weiterbildung" || l[1].Bezeichnung() != "2041 Kundenportal" || l[1].Nummer != "2041" || l[1].Reisen != 2 {
		t.Errorf("%+v", l)
	}
	if r, err := db.Reise(ctx, "R-2027-001"); err != nil || r.Projekt != "2041 Kundenportal" {
		t.Errorf("%q, %v", r.Projekt, err)
	}
}
