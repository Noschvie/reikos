// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestGanzeReisen rechnet typische Reisen ab Wien mit allen Pauschalen durch.
// Die Sollwerte sind von Hand aus Sätzen und Zwölfteln hergeleitet, der
// Rechenweg steht jeweils dabei. Alle Daten sind erfunden.
func TestGanzeReisen(t *testing.T) {
	mittag, abend, beide := Essen{Mittag: true}, Essen{Abend: true}, Essen{Mittag: true, Abend: true}
	for _, f := range []struct {
		name, von, bis, route string
		essen                 map[string]Essen
		km                    int

		kalendertag string
		summeTag    Cent
		stunden24   string
		summe24     Cent
		naechte     string
		nachtgeld   Cent
		kmGeld      Cent
	}{
		{
			name: "Auto nach München, drei Tage, am Dienstag voll verpflegt",
			von:  "2027-02-01 06:30", bis: "2027-02-03 18:45", route: "DE 2027-02-01 09:45; AT 2027-02-03 15:20",
			essen: map[string]Essen{"2027-02-02": beide}, km: 870,
			// Jeden Tag mehr als elf Stunden in Deutschland, Dienstag ein Drittel.
			kalendertag: "DE 12 35,30 € | DE 12 11,77 € | DE 12 35,30 €", summeTag: 8237,
			// 60:15 Stunden sind 36/12, davon 53:35 im Ausland 30/12. Bleiben 6/12.
			// Beide Essen fallen in die 24 Stunden ab Dienstag 9:45.
			stunden24: "AT 6 15,00 € | DE 12 35,30 € | DE 12 11,77 € | DE 6 17,65 €", summe24: 7972,
			naechte: "DE DE", nachtgeld: 2 * 2790, kmGeld: 43500,
		},
		{
			name: "Tagesfahrt nach Bratislava",
			von:  "2027-02-04 07:30", bis: "2027-02-04 16:30", route: "SK-BRATISLAVA 2027-02-04 08:20; AT 2027-02-04 15:50", km: 160,
			// 9 Stunden, davon 7:30 im Ausland: 8/12 von 31,00 € und 1/12 von 30,00 €.
			kalendertag: "AT 1 2,50 €, SK-BRATISLAVA 8 20,67 €", summeTag: 2317,
			stunden24: "AT 1 2,50 € | SK-BRATISLAVA 8 20,67 €", summe24: 2317,
			kmGeld: 8000,
		},
		{
			name: "Nachtzug nach Zürich",
			von:  "2027-02-07 21:30", bis: "2027-02-09 20:15", route: "CH 2027-02-08 05:40; AT 2027-02-09 14:00",
			// Sonntag 2:30 Stunden im Inland: 3/12, weil die ganze Reise zählt.
			kalendertag: "AT 3 7,50 € | CH 12 36,80 € | CH 12 36,80 €", summeTag: 8110,
			// 46:45 Stunden sind 24/12, davon 32:20 in der Schweiz 21/12.
			stunden24: "AT 3 7,50 € | CH 12 36,80 € | CH 9 27,60 €", summe24: 7190,
			// Im Zug liegt von 22 bis 6 Uhr der größte Teil der Nacht im Inland.
			naechte: "AT CH", nachtgeld: 1700 + 3270,
		},
		{
			name: "Flug nach New York, fünf Tage",
			von:  "2027-03-01 07:00", bis: "2027-03-05 10:00", route: "US-NEWYORK 2027-03-01 10:15; AT 2027-03-05 08:40",
			// Freitag 10/12, davon 8:40 Stunden bis zur Landung 9/12.
			kalendertag: "US-NEWYORK 12 65,40 € | US-NEWYORK 12 65,40 € | US-NEWYORK 12 65,40 € | US-NEWYORK 12 65,40 € | AT 1 2,50 €, US-NEWYORK 9 49,05 €", summeTag: 31315,
			// 99 Stunden sind 51/12, davon 94:25 im Ausland 48/12.
			stunden24: "AT 3 7,50 € | US-NEWYORK 12 65,40 € | US-NEWYORK 12 65,40 € | US-NEWYORK 12 65,40 € | US-NEWYORK 12 65,40 €", summe24: 26910,
			naechte: "US-NEWYORK US-NEWYORK US-NEWYORK US-NEWYORK", nachtgeld: 4 * 5100,
		},
		{
			name: "Budapest und Bratislava auf einer Reise",
			von:  "2027-04-05 06:00", bis: "2027-04-07 20:00", route: "HU-BUDAPEST 2027-04-05 08:00; SK-BRATISLAVA 2027-04-06 14:00; AT 2027-04-07 17:00",
			// Dienstag 14 und 10 Stunden: 7/12 und 5/12 von je 31,00 €.
			kalendertag: "HU-BUDAPEST 12 31,00 € | HU-BUDAPEST 7 18,08 €, SK-BRATISLAVA 5 12,92 € | SK-BRATISLAVA 12 31,00 €", summeTag: 9300,
			// Ab Dienstag 8 Uhr 6 und 18 Stunden: 3/12 und 9/12.
			stunden24: "AT 3 7,50 € | HU-BUDAPEST 12 31,00 € | HU-BUDAPEST 3 7,75 €, SK-BRATISLAVA 9 23,25 € | SK-BRATISLAVA 9 23,25 €", summe24: 9275,
			naechte: "HU-BUDAPEST SK-BRATISLAVA", nachtgeld: 2660 + 2440,
		},
		{
			name: "Innsbruck, zwei Mittagessen gestellt",
			von:  "2027-04-12 05:50", bis: "2027-04-14 14:10",
			essen:       map[string]Essen{"2027-04-13": mittag, "2027-04-14": mittag},
			kalendertag: "AT 12 30,00 € | AT 12 15,00 € | AT 12 15,00 €", summeTag: 6000,
			// 56:20 Stunden: 12, 12 und 9 Zwölftel, zuletzt 22,50 € minus 15,00 €.
			stunden24: "AT 12 30,00 € | AT 12 15,00 € | AT 9 7,50 €", summe24: 5250,
			naechte: "AT AT", nachtgeld: 2 * 1700,
		},
		{
			name: "Abendessen und Mittagessen an zwei Tagen, aber in denselben 24 Stunden",
			von:  "2027-04-19 14:00", bis: "2027-04-20 14:00",
			essen: map[string]Essen{"2027-04-19": abend, "2027-04-20": mittag},
			// 25,00 € minus 15,00 € und 30,00 € minus 15,00 €.
			kalendertag: "AT 10 10,00 € | AT 12 15,00 €", summeTag: 2500,
			stunden24: "AT 12 0,00 €", summe24: 0,
			naechte: "AT", nachtgeld: 1700,
		},
		{
			name: "über den Jahreswechsel",
			von:  "2027-12-30 09:00", bis: "2028-01-02 09:30",
			kalendertag: "AT 12 30,00 € | AT 12 30,00 € | AT 12 30,00 € | AT 10 25,00 €", summeTag: 11500,
			stunden24: "AT 12 30,00 € | AT 12 30,00 € | AT 12 30,00 € | AT 1 2,50 €", summe24: 9250,
			naechte: "AT AT AT", nachtgeld: 3 * 1700,
		},
		{
			name: "28. Februar bis 1. März im Schaltjahr",
			von:  "2028-02-28 08:00", bis: "2028-03-01 08:00",
			kalendertag: "AT 12 30,00 € | AT 12 30,00 € | AT 8 20,00 €", summeTag: 8000,
			stunden24: "AT 12 30,00 € | AT 12 30,00 €", summe24: 6000,
			naechte: "AT AT", nachtgeld: 2 * 1700,
		},
		{
			name: "28. Februar bis 1. März im gewöhnlichen Jahr",
			von:  "2027-02-28 08:00", bis: "2027-03-01 08:00",
			kalendertag: "AT 12 30,00 € | AT 8 20,00 €", summeTag: 5000,
			stunden24: "AT 12 30,00 €", summe24: 3000,
			naechte: "AT", nachtgeld: 1700,
		},
		{
			name: "Ende der Sommerzeit ändert nichts",
			von:  "2027-10-30 20:00", bis: "2027-10-31 07:00",
			kalendertag: "AT 4 10,00 € | AT 7 17,50 €", summeTag: 2750,
			stunden24: "AT 11 27,50 €", summe24: 2750,
			naechte: "AT", nachtgeld: 1700,
		},
	} {
		t.Run(f.name, func(t *testing.T) {
			a := anfrage(t, f.von, f.bis, f.route)
			a.Essen, a.Naechtigung, a.Fahrt, a.Kilometer = f.essen, Pauschale, Bahn, f.km
			if f.km > 0 {
				a.Fahrt = Privatauto
			}
			for m, soll := range map[Methode]struct {
				text  string
				summe Cent
			}{Kalendertag: {f.kalendertag, f.summeTag}, Stunden24: {f.stunden24, f.summe24}} {
				e := rechneMit(t, m, a)
				if z := zeilen(e); z != soll.text || e.Taggeld != soll.summe {
					t.Errorf("%s:\n ist  %s = %s\n soll %s = %s", m, z, e.Taggeld, soll.text, soll.summe)
				}
				var laender []string
				for _, n := range e.Nachtliste {
					laender = append(laender, n.Land)
				}
				if s := strings.Join(laender, " "); s != f.naechte || e.Naechte != len(laender) || e.Naechtigung != f.nachtgeld {
					t.Errorf("%s: %d Nächte %q = %s, erwartet %q = %s", m, e.Naechte, s, e.Naechtigung, f.naechte, f.nachtgeld)
				}
				if e.Fahrt != f.kmGeld || e.Pauschalen() != soll.summe+f.nachtgeld+f.kmGeld {
					t.Errorf("%s: Fahrt %s, Pauschalen %s", m, e.Fahrt, e.Pauschalen())
				}
			}
		})
	}
}

// Die Nacht zählt von 22 bis 6 Uhr, um 2 Uhr ist ihre Mitte.
func TestNachtAnDerGrenze(t *testing.T) {
	for _, f := range []struct{ route, land string }{
		{"DE 2027-01-19 01:59; AT 2027-01-19 18:00", "DE"},
		{"DE 2027-01-19 02:00; AT 2027-01-19 18:00", "DE"}, // Gleichstand: das spätere Land
		{"DE 2027-01-19 02:01; AT 2027-01-19 18:00", "AT"},
		{"DE 2027-01-18 12:00; AT 2027-01-19 01:59", "AT"},
		{"DE 2027-01-18 12:00; AT 2027-01-19 02:01", "DE"},
		// Zwei kurze Stücke im Inland sind zusammen länger als das im Ausland.
		{"CH 2027-01-18 12:00; AT 2027-01-18 22:00; DE 2027-01-19 00:30; AT 2027-01-19 04:00", "AT"},
	} {
		a := anfrage(t, "2027-01-18 08:00", "2027-01-19 20:00", f.route)
		if e := rechne(t, a); len(e.Nachtliste) != 1 || e.Nachtliste[0].Land != f.land {
			t.Errorf("%s: %+v, erwartet %s", f.route, e.Nachtliste, f.land)
		}
	}
}

func TestKilometergeld(t *testing.T) {
	o, err := NeuOesterreich(Kalendertag)
	if err != nil {
		t.Fatal(err)
	}
	a := anfrage(t, "2027-01-18 08:00", "2027-01-18 18:00", "")
	for km, soll := range map[int]Cent{-1: -1, 0: -1, 1: 50, 401: 20050, 5000: 250000, 5001: -1} {
		a.Fahrt, a.Kilometer = Privatauto, km
		e, err := o.Berechne(a)
		if (err != nil) != (soll < 0) || err == nil && e.Fahrt != soll {
			t.Errorf("%d km: %s %v", km, e.Fahrt, err)
		}
	}
	// Nur das Privatauto wird nach Kilometern abgegolten.
	for _, f := range []Fahrt{Bahn, Flug, Dienstwagen} {
		a.Fahrt, a.Kilometer = f, 400
		if e := rechne(t, a); e.Fahrt != 0 {
			t.Errorf("%s: %s", f, e.Fahrt)
		}
	}
}

// zufall baut eine Reise bis fünf Tage mit beliebigen Ländern und Essen.
func zufall(z *rand.Rand) Anfrage {
	von := time.Date(2027, 1, 18, 0, z.IntN(tagMin), 0, 0, time.UTC)
	dauer := 1 + z.IntN(5*tagMin)
	a := Anfrage{Von: von, Bis: von.Add(time.Duration(dauer) * time.Minute), Essen: map[string]Essen{}, Naechtigung: Pauschale}
	for m := z.IntN(dauer + 1); m < dauer; m += 1 + z.IntN(tagMin) {
		a.Route = append(a.Route, Halt{von.Add(time.Duration(m) * time.Minute), []string{"DE", "CH", Inland, "US-NEWYORK"}[z.IntN(4)]})
	}
	for d := range 6 {
		a.Essen[von.AddDate(0, 0, d).Format(tagFormat)] = Essen{z.IntN(3) == 0, z.IntN(3) == 0}
	}
	return a
}

// Diese Zusammenhänge müssen für jede Reise gelten, egal welche Sätze gelten.
func TestZusammenhaenge(t *testing.T) {
	z := rand.New(rand.NewPCG(3, 4))
	for _, m := range []Methode{Kalendertag, Stunden24} {
		o, err := NeuOesterreich(m)
		if err != nil {
			t.Fatal(err)
		}
		mit := func(a Anfrage) Ergebnis {
			t.Helper()
			e, err := o.Berechne(a)
			if err != nil {
				t.Fatalf("%v\n%+v", err, a)
			}
			return e
		}
		for range 500 {
			a := zufall(z)
			vorher := a
			vorher.Route, vorher.Essen = slices.Clone(a.Route), maps.Clone(a.Essen)
			e := mit(a)
			if !reflect.DeepEqual(a, vorher) {
				t.Fatalf("Berechne hat die Anfrage verändert: %+v", vorher)
			}

			var summe, nacht Cent
			for _, x := range e.Tage {
				summe += x.Betrag
			}
			for _, x := range e.Zeitraeume {
				summe += x.Betrag
			}
			for _, x := range e.Nachtliste {
				nacht += x.Satz
			}
			if summe != e.Taggeld || nacht != e.Naechtigung {
				t.Fatalf("%s: Einzelbeträge %s und %s, Summen %s und %s\n%+v", m, summe, nacht, e.Taggeld, e.Naechtigung, a)
			}

			// Ein gestelltes Essen mehr kann das Taggeld nie erhöhen.
			mehr := a
			mehr.Essen = map[string]Essen{}
			for d := range a.Essen {
				mehr.Essen[d] = Essen{true, true}
			}
			if x := mit(mehr); x.Taggeld > e.Taggeld {
				t.Fatalf("%s: mit mehr Essen %s statt %s\n%+v", m, x.Taggeld, e.Taggeld, a)
			}

			// Eine Meldung ohne Ortswechsel ist kein Länderwechsel.
			if len(a.Route) > 0 {
				i := z.IntN(len(a.Route))
				ende := a.Bis
				if i+1 < len(a.Route) {
					ende = a.Route[i+1].Ab
				}
				h := a.Route[i]
				h.Ab = h.Ab.Add(ende.Sub(h.Ab) / 2).Truncate(time.Minute)
				doppelt := a
				doppelt.Route = slices.Insert(slices.Clone(a.Route), i+1, h)
				if x := mit(doppelt); x.Taggeld != e.Taggeld || x.Naechtigung != e.Naechtigung {
					t.Fatalf("%s: %s wird ohne Länderwechsel zu %s\n%+v", m, e.Taggeld, x.Taggeld, doppelt)
				}
			}
		}
	}
}

// Im Inland und ohne Essen wird eine Reise durch eine spätere Rückkehr nie
// weniger wert.
func TestLaengerIstNieWeniger(t *testing.T) {
	for _, m := range []Methode{Kalendertag, Stunden24} {
		o, err := NeuOesterreich(m)
		if err != nil {
			t.Fatal(err)
		}
		a := anfrage(t, "2027-01-18 16:40", "2027-01-18 16:41", "")
		var bisher Cent
		for ; a.Bis.Before(zeit(t, "2027-01-21 18:00")); a.Bis = a.Bis.Add(7 * time.Minute) {
			e, err := o.Berechne(a)
			if err != nil {
				t.Fatal(err)
			}
			if e.Taggeld < bisher {
				t.Fatalf("%s, Rückkehr %s: %s statt mindestens %s", m, a.Bis, e.Taggeld, bisher)
			}
			bisher = e.Taggeld
		}
	}
}
