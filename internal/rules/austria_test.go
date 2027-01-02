// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"errors"
	"testing"
	"time"
)

func zeit(t *testing.T, s string) time.Time {
	t.Helper()
	z, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		t.Fatal(err)
	}
	return z
}

// ganz ist eine Reise, die vom ersten bis zum letzten Moment im Land bleibt.
func ganz(t *testing.T, land, von, bis string) []Halt {
	t.Helper()
	if land == Inland {
		return nil
	}
	return []Halt{{zeit(t, von), land}, {zeit(t, bis), Inland}}
}

func rechne(t *testing.T, a Anfrage) Ergebnis {
	t.Helper()
	return rechneMit(t, Kalendertag, a)
}

func rechneMit(t *testing.T, m Methode, a Anfrage) Ergebnis {
	t.Helper()
	o, err := NeuOesterreich(m)
	if err != nil {
		t.Fatal(err)
	}
	e, err := o.Berechne(a)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestTaggeld(t *testing.T) {
	mittag, abend, beide := Essen{Mittag: true}, Essen{Abend: true}, Essen{Mittag: true, Abend: true}
	faelle := []struct {
		name, land, von, bis string
		essen                map[string]Essen
		zwoelftel            []int
		betrag               Cent
	}{
		{"genau 3 Stunden: nichts", "AT", "2027-01-18 08:00", "2027-01-18 11:00", nil, []int{0}, 0},
		{"1 Minute über 3 Stunden: 4/12", "AT", "2027-01-18 08:00", "2027-01-18 11:01", nil, []int{4}, 1000},
		{"genau 4 Stunden: 4/12", "AT", "2027-01-18 08:00", "2027-01-18 12:00", nil, []int{4}, 1000},
		{"4 Stunden 1 Minute: 5/12", "AT", "2027-01-18 08:00", "2027-01-18 12:01", nil, []int{5}, 1250},
		{"11 Stunden: 11/12", "AT", "2027-01-18 08:00", "2027-01-18 19:00", nil, []int{11}, 2750},
		{"über 11 Stunden: voll", "AT", "2027-01-18 08:00", "2027-01-18 19:01", nil, []int{12}, 3000},
		{"20 Stunden: höchstens voll", "AT", "2027-01-18 03:00", "2027-01-18 23:00", nil, []int{12}, 3000},
		{"drei Tage", "AT", "2027-01-18 16:30", "2027-01-20 06:10", nil, []int{8, 12, 7}, 2000 + 3000 + 1750},
		{"über Mitternacht, zusammen über 3 Stunden", "AT", "2027-01-18 22:00", "2027-01-19 01:30", nil, []int{2, 2}, 1000},
		{"Rückkehr um Mitternacht: kein Folgetag", "AT", "2027-01-18 12:00", "2027-01-19 00:00", nil, []int{12}, 3000},
		{"Zeitumstellung ändert nichts", "AT", "2027-03-27 12:00", "2027-03-28 05:00", nil, []int{12, 5}, 4250},
		{"Inland, ein Essen", "AT", "2027-01-18 08:00", "2027-01-18 20:00", map[string]Essen{"2027-01-18": mittag}, []int{12}, 1500},
		{"Inland, zwei Essen", "AT", "2027-01-18 08:00", "2027-01-18 20:00", map[string]Essen{"2027-01-18": beide}, []int{12}, 0},
		{"Inland, Kürzung nie unter null", "AT", "2027-01-18 08:00", "2027-01-18 12:00", map[string]Essen{"2027-01-18": abend}, []int{4}, 0},
		{"Essen außerhalb der Reise zählt nicht", "AT", "2027-01-18 08:00", "2027-01-18 20:00", map[string]Essen{"2027-01-19": beide}, []int{12}, 3000},
		{"Ausland, voller Tag", "DE", "2027-01-18 08:00", "2027-01-18 20:00", nil, []int{12}, 3530},
		{"Ausland, 5/12 gerundet", "DE", "2027-01-18 08:00", "2027-01-18 13:00", nil, []int{5}, 1471},
		{"Ausland, ein Essen kürzt nicht", "DE", "2027-01-18 08:00", "2027-01-18 20:00", map[string]Essen{"2027-01-18": abend}, []int{12}, 3530},
		{"Ausland, zwei Essen: ein Drittel", "DE", "2027-01-18 08:00", "2027-01-18 20:00", map[string]Essen{"2027-01-18": beide}, []int{12}, 1177},
	}
	for _, f := range faelle {
		t.Run(f.name, func(t *testing.T) {
			e := rechne(t, Anfrage{Route: ganz(t, f.land, f.von, f.bis), Von: zeit(t, f.von), Bis: zeit(t, f.bis), Essen: f.essen})
			if len(e.Tage) != len(f.zwoelftel) {
				t.Fatalf("%d Tage, erwartet %d", len(e.Tage), len(f.zwoelftel))
			}
			for i, z := range f.zwoelftel {
				if e.Tage[i].Zwoelftel != z {
					t.Errorf("Tag %d: %d/12, erwartet %d/12", i+1, e.Tage[i].Zwoelftel, z)
				}
			}
			if e.Taggeld != f.betrag {
				t.Errorf("Taggeld %s, erwartet %s", e.Taggeld, f.betrag)
			}
		})
	}
}

func TestNaechtigungUndFahrt(t *testing.T) {
	a := Anfrage{Von: zeit(t, "2027-01-18 08:00"), Bis: zeit(t, "2027-01-20 12:00"), Kilometer: 401}
	faelle := []struct {
		land         string
		nacht        Naechtigung
		fahrt        Fahrt
		geld, fahren Cent
	}{
		{"AT", Hotel, Bahn, 0, 0},
		{"AT", Gestellt, Dienstwagen, 0, 0},
		{"AT", Pauschale, Privatauto, 3400, 20050},
		{"DE", Pauschale, Bahn, 5580, 0},
	}
	for _, f := range faelle {
		a.Route, a.Naechtigung, a.Fahrt = ganz(t, f.land, "2027-01-18 08:00", "2027-01-20 12:00"), f.nacht, f.fahrt
		e := rechne(t, a)
		if e.Naechte != 2 || e.Naechtigung != f.geld || e.Fahrt != f.fahren {
			t.Errorf("%+v: %d Nächte, %s, %s", f, e.Naechte, e.Naechtigung, e.Fahrt)
		}
		if e.Pauschalen() != e.Taggeld+f.geld+f.fahren {
			t.Errorf("%+v: Summe %s", f, e.Pauschalen())
		}
	}
}

func TestSatzwechselWaehrendDerReise(t *testing.T) {
	// Erfundener neuer Satz, absichtlich nicht nach Datum sortiert.
	o, err := ausJSON([]byte(`{"laender":[{"schluessel":"AT","saetze":[
		{"ab":"2028-01-01","tag":3600,"nacht":2000},
		{"ab":"2025-01-01","tag":3000,"nacht":1700}]}]}`), Kalendertag)
	if err != nil {
		t.Fatal(err)
	}
	e, err := o.Berechne(Anfrage{Von: zeit(t, "2027-12-30 08:00"), Bis: zeit(t, "2028-01-01 20:00"), Naechtigung: Pauschale})
	if err != nil {
		t.Fatal(err)
	}
	if e.Taggeld != 3000+3000+3600 || e.Naechtigung != 1700+2000 {
		t.Errorf("Taggeld %s, Nächtigung %s", e.Taggeld, e.Naechtigung)
	}
}

func TestEingabefehler(t *testing.T) {
	o, _ := NeuOesterreich(Kalendertag)
	gut := Anfrage{Von: zeit(t, "2027-01-01 08:00"), Bis: zeit(t, "2027-01-30 20:00")}
	if _, err := o.Berechne(gut); err != nil {
		t.Fatalf("30 Reisetage müssen gehen: %v", err)
	}
	faelle := map[string]func(*Anfrage){
		"ohne Zeit":            func(a *Anfrage) { a.Bis = time.Time{} },
		"Ende vor Beginn":      func(a *Anfrage) { a.Bis = a.Von },
		"31 Reisetage":         func(a *Anfrage) { a.Bis = zeit(t, "2027-01-31 00:01") },
		"unbekanntes Land":     func(a *Anfrage) { a.Route = []Halt{{a.Von, "XX"}} },
		"Grenze vor Abfahrt":   func(a *Anfrage) { a.Route = []Halt{{a.Von.Add(-time.Minute), "DE"}} },
		"Grenze nach Rückkehr": func(a *Anfrage) { a.Route = []Halt{{a.Bis.Add(time.Minute), "DE"}} },
		"Grenzen vertauscht": func(a *Anfrage) {
			a.Route = []Halt{{a.Von.Add(9 * time.Hour), "DE"}, {a.Von.Add(8 * time.Hour), Inland}}
		},
		"vor erstem Satz":    func(a *Anfrage) { a.Von, a.Bis = zeit(t, "2024-12-30 08:00"), zeit(t, "2024-12-31 08:00") },
		"ohne Kilometer":     func(a *Anfrage) { a.Fahrt = Privatauto },
		"zu viele Kilometer": func(a *Anfrage) { a.Fahrt, a.Kilometer = Privatauto, 5001 },
	}
	for name, aendere := range faelle {
		a := gut
		aendere(&a)
		var ef Eingabefehler
		if _, err := o.Berechne(a); !errors.As(err, &ef) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCentString(t *testing.T) {
	for c, s := range map[Cent]string{0: "0,00 €", 5: "0,05 €", 123450: "1.234,50 €", 100000000: "1.000.000,00 €", -150: "-1,50 €"} {
		if c.String() != s {
			t.Errorf("%d: %q", int64(c), c.String())
		}
	}
}
