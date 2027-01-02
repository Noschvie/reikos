// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

func TestAuswertung(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienstMit(t, db, rules.Zahlung{TagInland: 3500, Vorsteuer: true})
	rene, anna, otto := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner), benutzer(t, db, "otto", trip.Abrechner)
	muss(t, d.ProjektAnlegen(ctx, anna, "A7", "Messe"))
	projekte, err := d.Projekte(ctx, anna)
	muss(t, err)
	messe := projekte[len(projekte)-1]
	geprueft := func(wer trip.Benutzer, projekt string, monate int) {
		t.Helper()
		a := antrag()
		a.Projekt, a.Von, a.Bis, a.Essen = projekt, a.Von.AddDate(0, monate, 0), a.Bis.AddDate(0, monate, 0), nil
		nr, v := eingereicht(t, d, wer, otto, a)
		muss(t, d.Entscheide(ctx, otto, nr, trip.Abschliessen, v, ""))
	}
	kunde := antrag().Projekt
	geprueft(rene, kunde, 0)
	geprueft(rene, "A7 Messe", 0)
	muss(t, d.ProjektUmbenennen(ctx, anna, messe.ID, "Messe Linz"))
	geprueft(anna, "A7 Messe Linz", 0)
	geprueft(rene, "A7 Messe Linz", 1)
	eingereicht(t, d, rene, otto, antrag()) // noch nicht geprüft

	// kurz schreibt je Gruppe Name (oder Monat) und Zahl der Reisen.
	type kurz struct {
		name   string
		reisen int
	}
	// Jede Reise ist gleich viel wert: 3 Tage zu 35 €, davon 30 € steuerfrei.
	const betrag, pflichtig, vorsteuer = 3 * 3500, 3 * 500, 818
	pruefe := func(was string, w trip.Filter, reisen int, projekte, personen, monate []kurz) trip.Auswertung {
		t.Helper()
		a, err := d.Auswertung(ctx, anna, w)
		muss(t, err)
		n := rules.Cent(reisen)
		if s := a.Steuer.Summe; len(a.Reisen) != reisen || s.Betrag != n*betrag || s.Pflichtig != n*pflichtig || s.Vorsteuer != n*vorsteuer {
			t.Errorf("%s: %d Reisen, %+v", was, len(a.Reisen), s)
		}
		for i, soll := range [][]kurz{projekte, personen, monate} {
			var ist []kurz
			for _, g := range [][]trip.Gruppe{a.Projekte, a.Personen, a.Monate}[i] {
				ist = append(ist, kurz{g.Name + g.Monat, g.Reisen})
				if k := rules.Cent(g.Reisen); g.Summe != (trip.Steuerzeile{Betrag: k * betrag, Frei: k * (betrag - pflichtig), Pflichtig: k * pflichtig, Vorsteuer: k * vorsteuer}) {
					t.Errorf("%s: %+v", was, g)
				}
			}
			if !reflect.DeepEqual(ist, soll) {
				t.Errorf("%s: %v, erwartet %v", was, ist, soll)
			}
		}
		return a
	}
	const linz = "A7 Messe Linz"
	a := pruefe("Monat", trip.Filter{Zeitraum: "2027-01"}, 3, []kurz{{kunde, 1}, {linz, 2}}, []kurz{{"anna", 1}, {"rene", 2}}, []kurz{{"2027-01", 3}})
	if a.Projekt != "" || a.Person != "" {
		t.Errorf("Auswahl ohne Einschränkung: %q %q", a.Projekt, a.Person)
	}
	pruefe("Jahr", trip.Filter{Zeitraum: "2027"}, 4, []kurz{{kunde, 1}, {linz, 3}}, []kurz{{"anna", 1}, {"rene", 3}}, []kurz{{"2027-01", 3}, {"2027-02", 1}})
	a = pruefe("Projekt", trip.Filter{Zeitraum: "2027", Projekt: "a7"}, 3, []kurz{{linz, 3}}, []kurz{{"anna", 1}, {"rene", 2}}, []kurz{{"2027-01", 2}, {"2027-02", 1}})
	if a.Projekt != linz {
		t.Errorf("Name der Auswahl: %q", a.Projekt)
	}
	a = pruefe("Person", trip.Filter{Zeitraum: "2027-01", Person: rene.ID}, 2, []kurz{{kunde, 1}, {linz, 1}}, []kurz{{"rene", 2}}, []kurz{{"2027-01", 2}})
	if a.Person != "rene" {
		t.Errorf("Name der Auswahl: %q", a.Person)
	}
	pruefe("beides", trip.Filter{Zeitraum: "2027", Projekt: "A7", Person: anna.ID}, 1, []kurz{{linz, 1}}, []kurz{{"anna", 1}}, []kurz{{"2027-01", 1}})
	pruefe("leerer Monat", trip.Filter{Zeitraum: "2027-03", Projekt: "A7"}, 0, nil, nil, nil)

	for _, w := range []trip.Filter{{Zeitraum: "2027", Projekt: "A8"}, {Zeitraum: "2027", Person: 9999}} {
		if _, err := d.Auswertung(ctx, anna, w); !errors.Is(err, trip.ErrNichtGefunden) {
			t.Errorf("%+v: %v", w, err)
		}
	}
	if _, err := d.Auswertung(ctx, rene, trip.Filter{Zeitraum: "2027-01"}); !errors.Is(err, trip.ErrVerboten) {
		t.Errorf("als Reisender: %v", err)
	}
}
