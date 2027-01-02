// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"strings"
	"testing"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// Private Tage kommen nach der Genehmigung dazu, stehen im Verlauf, zählen
// nicht zu den Fristen und führen zu Hinweisen für den Abrechner.
func TestPrivateTage(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	a := antrag()
	a.Bis = a.Von.AddDate(0, 0, 6) // Montag, 18.1. bis Sonntag, 24.1.
	nr, err := d.Beantrage(ctx, rene, a)
	muss(t, err)
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
	hinweise := func() string {
		h, err := d.Steuerhinweise(ctx, anna, lade(t, d, anna, nr))
		muss(t, err)
		return strings.Join(h, "\n")
	}
	if h := hinweise(); !strings.Contains(h, "7 Tage durchgehend") || strings.Contains(h, "rivat") {
		t.Errorf("ohne private Tage: %s", h)
	}

	a = lade(t, d, rene, nr).Angaben()
	a.Privat = map[string]bool{}
	for _, tag := range lade(t, d, rene, nr).Berechnung.Tage {
		a.Privat[tag.Datum] = true
	}
	if _, ok := d.Aendere(ctx, rene, nr, a, 2).(rules.Eingabefehler); !ok {
		t.Error("eine Reise nur mit privaten Tagen wurde gespeichert")
	}
	a.Privat = map[string]bool{"2027-01-20": true, "2027-01-21": true, "2027-01-22": true}
	muss(t, d.Aendere(ctx, rene, nr, a, 2))
	r := lade(t, d, anna, nr)
	if l := r.Berechnung.PrivateTage(); len(l) != 3 || l[0].Datum != "2027-01-20" {
		t.Fatalf("private Tage: %+v", l)
	}
	if g := r.Geaendert(); len(g) == 0 || g[0].Feld != "Private Tage" || g[0].Alt != "" || g[0].Neu != "20.1.2027, 21.1.2027, 22.1.2027" {
		t.Errorf("geändert: %+v", g)
	}
	// Angaben liefert sie wieder, sonst gingen sie beim nächsten Ändern verloren.
	if p := r.Angaben().Privat; len(p) != 3 || !p["2027-01-21"] {
		t.Errorf("Angaben: %v", p)
	}
	beleg := taxi(1840)
	beleg.Datum = "2027-01-21"
	_, err = d.BelegHinzufuegen(ctx, rene, nr, beleg, png)
	muss(t, err)
	h := hinweise()
	for _, soll := range []string{"Private Tage: 20.1.2027", "„Taxi“ ist vom 21.1.2027", "3 von 4 Werktagen"} {
		if !strings.Contains(h, soll) {
			t.Errorf("Hinweis %q fehlt: %s", soll, h)
		}
	}
	if strings.Contains(h, "durchgehend") {
		t.Errorf("private Tage zählen zur Frist: %s", h)
	}
}
