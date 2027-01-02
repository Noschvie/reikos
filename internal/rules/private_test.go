// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"testing"
	"time"
)

// Dienstlich Mittwoch bis Freitag in New York, Samstag und Sonntag privat,
// Rückflug am Montag. Die Sollwerte sind von Hand hergeleitet.
func privatVerlaengert(m Methode, t *testing.T, privat ...string) Ergebnis {
	t.Helper()
	o, err := NeuOesterreich(m)
	if err != nil {
		t.Fatal(err)
	}
	z := func(tag, h, min int) time.Time { return time.Date(2027, 3, tag, h, min, 0, 0, time.UTC) }
	a := Anfrage{Von: z(3, 7, 0), Bis: z(8, 10, 0), Naechtigung: Pauschale, Fahrt: Flug,
		Route:  []Halt{{z(3, 10, 0), "US-NEWYORK"}, {z(8, 8, 30), Inland}},
		Essen:  map[string]Essen{"2027-03-06": {Mittag: true, Abend: true}},
		Privat: map[string]bool{"2027-04-01": true}} // außerhalb der Reise, ohne Wirkung
	for _, d := range privat {
		a.Privat[d] = true
	}
	e, err := o.Berechne(a)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPrivateTage(t *testing.T) {
	e := privatVerlaengert(Kalendertag, t, "2027-03-06", "2027-03-07")
	// Mi bis Fr je 12/12 von 65,40 €. Mo zehn Stunden: 9/12 USA 49,05 €, 1/12 Inland 2,50 €.
	if soll := Cent(3*6540 + 4905 + 250); e.Taggeld != soll {
		t.Errorf("Taggeld %s statt %s", e.Taggeld, soll)
	}
	// Nächte ab Mi, Do und Fr zählen, ab Sa und So nicht.
	if e.Naechte != 3 || len(e.Nachtliste) != 3 || e.Naechtigung != 3*5100 || e.Nachtliste[2].Datum != "2027-03-06" {
		t.Errorf("Nächte: %d, %s, %v", e.Naechte, e.Naechtigung, e.Nachtliste)
	}
	sa := e.Tage[3]
	if !sa.Privat || sa.Betrag != 0 || sa.Zwoelftel != 0 || len(sa.Anteile) != 0 || sa.Essen != (Essen{}) || len(sa.Teile) == 0 {
		t.Errorf("Samstag: %+v", sa)
	}
	if l := e.PrivateTage(); len(l) != 2 || len(e.Tage) != 6 {
		t.Errorf("private Tage: %v", l)
	}
	if tag, nacht := e.Pflichtig("2027-03-05", true); tag != 6540+4905+250 || nacht != 5100 {
		t.Errorf("steuerpflichtig ab Freitag: %s und %s", tag, nacht)
	}
}

func TestPrivateTageNach24Stunden(t *testing.T) {
	e := privatVerlaengert(Stunden24, t, "2027-03-06", "2027-03-07")
	// Ohne Sa und So sind es 72 - 7 + 10 = 75 Stunden, also 39/12, davon im
	// Ausland 62 + 8:30 = 70:30 Stunden, also 24 + 12 = 36/12.
	if soll := Cent(3*6540 + 750); e.Taggeld != soll {
		t.Errorf("Taggeld %s statt %s: %+v", e.Taggeld, soll, e.Zeitraeume)
	}
	if ganz := privatVerlaengert(Stunden24, t); ganz.Taggeld <= e.Taggeld {
		t.Errorf("ohne private Tage nur %s", ganz.Taggeld)
	}
}

func TestNurPrivateTage(t *testing.T) {
	for _, m := range []Methode{Kalendertag, Stunden24} {
		e := privatVerlaengert(m, t, "2027-03-03", "2027-03-04", "2027-03-05", "2027-03-06", "2027-03-07", "2027-03-08")
		if e.Pauschalen() != 0 || e.Naechte != 0 {
			t.Errorf("%s: %s", m, e.Pauschalen())
		}
	}
}
