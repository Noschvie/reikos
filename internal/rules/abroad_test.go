// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// kurz schreibt Anteile als "AT 5 12,50 €, DE 7 20,59 €".
func kurz(l []Anteil) string {
	var t []string
	for _, a := range l {
		t = append(t, fmt.Sprintf("%s %d %s", a.Land, a.Zwoelftel, a.Betrag))
	}
	return strings.Join(t, ", ")
}

// zeilen liefert je Kalendertag oder Zeitraum eine Zeile.
func zeilen(e Ergebnis) string {
	var z []string
	if e.Methode == Kalendertag {
		for _, t := range e.Tage {
			z = append(z, kurz(t.Anteile))
		}
	}
	for _, r := range e.Zeitraeume {
		z = append(z, kurz(r.Anteile))
	}
	return strings.Join(z, " | ")
}

type auslandsfall struct {
	name, von, bis string
	route          string // "DE 2027-01-18 11:15; AT 2027-01-19 15:00"
	essen          map[string]Essen
	kalendertag    string
	summeTag       Cent
	stunden24      string
	summe24        Cent
}

func anfrage(t *testing.T, von, bis, route string) Anfrage {
	t.Helper()
	a := Anfrage{Von: zeit(t, von), Bis: zeit(t, bis)}
	for h := range strings.SplitSeq(route, "; ") {
		if land, ab, ok := strings.Cut(h, " "); ok {
			a.Route = append(a.Route, Halt{zeit(t, ab), land})
		}
	}
	return a
}

func pruefe(t *testing.T, faelle []auslandsfall) {
	t.Helper()
	for _, f := range faelle {
		t.Run(f.name, func(t *testing.T) {
			a := anfrage(t, f.von, f.bis, f.route)
			a.Essen = f.essen
			for m, soll := range map[Methode]struct {
				text  string
				summe Cent
			}{Kalendertag: {f.kalendertag, f.summeTag}, Stunden24: {f.stunden24, f.summe24}} {
				e := rechneMit(t, m, a)
				if z := zeilen(e); z != soll.text || e.Taggeld != soll.summe {
					t.Errorf("%s:\n ist  %s = %s\n soll %s = %s", m, z, e.Taggeld, soll.text, soll.summe)
				}
			}
		})
	}
}

// TestAmtlicheBeispiele rechnet die Beispiele der Lohnsteuerrichtlinien 2002
// nach. Uhrzeiten und Zwölftel stehen dort, die Euro-Beträge der
// Auslandsbeispiele sind mit den Sätzen 30,00 € und 35,30 € ergänzt. Tage sind
// frei gewählt.
func TestAmtlicheBeispiele(t *testing.T) {
	pruefe(t, []auslandsfall{
		{name: "Rz 723, Inland, Montag 14 Uhr bis Dienstag 15 Uhr",
			von: "2027-01-18 14:00", bis: "2027-01-19 15:00",
			kalendertag: "AT 10 25,00 € | AT 12 30,00 €", summeTag: 5500,
			stunden24: "AT 12 30,00 € | AT 1 2,50 €", summe24: 3250},
		{name: "Rz 726, Wien-Frankfurt mit Pkw oder Bahn, Grenze Passau",
			von: "2027-01-18 07:00", bis: "2027-01-19 18:10", route: "DE 2027-01-18 11:15; AT 2027-01-19 15:00",
			kalendertag: "DE 12 35,30 € | DE 12 35,30 €", summeTag: 7060,
			stunden24: "AT 8 20,00 € | DE 12 35,30 € | DE 4 11,77 €", summe24: 6707},
		{name: "Rz 728, Wien-Frankfurt mit dem Flugzeug",
			von: "2027-01-18 05:00", bis: "2027-01-18 16:30", route: "DE 2027-01-18 08:00; AT 2027-01-18 15:00",
			kalendertag: "AT 5 12,50 €, DE 7 20,59 €", summeTag: 3309,
			stunden24: "AT 5 12,50 € | DE 7 20,59 €", summe24: 3309},
	})
}

func TestAusland(t *testing.T) {
	am := func(tag string, e Essen) map[string]Essen { return map[string]Essen{tag: e} }
	beide := Essen{Mittag: true, Abend: true}
	const flug = "DE 2027-01-18 08:00; AT 2027-01-18 15:00"
	pruefe(t, []auslandsfall{
		{name: "genau 3 Stunden Ausland: Inlandssatz (Rz 726)",
			von: "2027-01-18 08:00", bis: "2027-01-18 18:00", route: "DE 2027-01-18 10:00; AT 2027-01-18 13:00",
			kalendertag: "AT 10 25,00 €", summeTag: 2500, stunden24: "AT 10 25,00 €", summe24: 2500},
		{name: "1 Minute mehr: Auslandssatz",
			von: "2027-01-18 08:00", bis: "2027-01-18 18:00", route: "DE 2027-01-18 10:00; AT 2027-01-18 13:01",
			kalendertag: "AT 6 15,00 €, DE 4 11,77 €", summeTag: 2677, stunden24: "AT 6 15,00 € | DE 4 11,77 €", summe24: 2677},
		{name: "ganze Reise höchstens 3 Stunden: nichts",
			von: "2027-01-18 08:00", bis: "2027-01-18 11:00", route: "DE-GRENZORT 2027-01-18 08:10; AT 2027-01-18 10:50"},
		{name: "Grenzort hat einen eigenen Satz",
			von: "2027-01-18 08:00", bis: "2027-01-18 18:00", route: "DE-GRENZORT 2027-01-18 09:00; AT 2027-01-18 17:00",
			kalendertag: "AT 2 5,00 €, DE-GRENZORT 8 20,47 €", summeTag: 2547, stunden24: "AT 2 5,00 € | DE-GRENZORT 8 20,47 €", summe24: 2547},
		{name: "zwei Länder an einem Tag nach Zeit geteilt",
			von: "2027-01-18 06:00", bis: "2027-01-18 22:00", route: "DE 2027-01-18 07:00; CH 2027-01-18 12:00; AT 2027-01-18 22:00",
			// 5 und 10 Stunden teilen sich 12/12. Für die Stunde im Inland bleibt nichts.
			kalendertag: "DE 4 11,77 €, CH 8 24,53 €", summeTag: 3630, stunden24: "DE 4 11,77 €, CH 8 24,53 €", summe24: 3630},
		{name: "zwischendurch zurück im Inland",
			von: "2027-01-18 06:00", bis: "2027-01-18 17:00", route: "DE 2027-01-18 07:00; AT 2027-01-18 11:00; HU 2027-01-18 13:00; AT 2027-01-18 17:00",
			kalendertag: "AT 3 7,50 €, DE 4 11,77 €, HU 4 8,87 €", summeTag: 2814, stunden24: "AT 3 7,50 € | DE 4 11,77 €, HU 4 8,87 €", summe24: 2814},

		// Essen: Mittag gilt als 12 Uhr, Abend als 19 Uhr.
		{name: "ein Essen im Ausland kürzt nicht (Rz 729)",
			von: "2027-01-18 05:00", bis: "2027-01-18 16:30", route: flug, essen: am("2027-01-18", Essen{Mittag: true}),
			kalendertag: "AT 5 12,50 €, DE 7 20,59 €", summeTag: 3309, stunden24: "AT 5 12,50 € | DE 7 20,59 €", summe24: 3309},
		{name: "ein Essen im Ausland, eines im Inland",
			von: "2027-01-18 05:00", bis: "2027-01-18 21:00", route: flug, essen: am("2027-01-18", beide),
			kalendertag: "AT 5 0,00 €, DE 7 20,59 €", summeTag: 2059, stunden24: "AT 5 0,00 € | DE 7 20,59 €", summe24: 2059},
		{name: "zwei Essen im Ausland: ein Drittel (Rz 729)",
			von: "2027-01-18 06:00", bis: "2027-01-18 22:00", route: "DE 2027-01-18 08:00; AT 2027-01-18 20:00", essen: am("2027-01-18", beide),
			kalendertag: "DE 12 11,77 €", summeTag: 1177, stunden24: "DE 12 11,77 €", summe24: 1177},
		{name: "zwei Essen innerhalb von 24 Stunden, an zwei Kalendertagen",
			von: "2027-01-18 14:00", bis: "2027-01-19 14:00", route: "DE 2027-01-18 14:00; AT 2027-01-19 14:00",
			essen:       map[string]Essen{"2027-01-18": {Abend: true}, "2027-01-19": {Mittag: true}},
			kalendertag: "DE 10 29,42 € | DE 12 35,30 €", summeTag: 6472, stunden24: "DE 12 11,77 €", summe24: 1177},
	})
}

func TestNachtsatzAusland(t *testing.T) {
	for _, f := range []struct {
		name, route, naechte string
		geld, satz           Cent
	}{
		{"Abendanreise, Hotel im Ausland", "DE 2027-01-18 23:00; AT 2027-01-20 12:00", "DE DE", 5580, 2790},
		{"Nachtzug, größter Teil im Inland", "DE 2027-01-19 04:00; AT 2027-01-20 12:00", "AT DE", 4490, 0},
		{"zwei Länder", "DE 2027-01-18 10:00; CH 2027-01-19 14:00; AT 2027-01-20 12:00", "DE CH", 6060, 0},
		{"Paris hat einen eigenen Satz", "FR-PARIS 2027-01-18 10:00; AT 2027-01-20 12:00", "FR-PARIS FR-PARIS", 6540, 3270},
	} {
		a := anfrage(t, "2027-01-18 08:00", "2027-01-20 20:00", f.route)
		a.Naechtigung = Pauschale
		e := rechne(t, a)
		var l []string
		for _, n := range e.Nachtliste {
			l = append(l, n.Land)
		}
		if s := strings.Join(l, " "); s != f.naechte || e.Naechtigung != f.geld || e.NachtSatz != f.satz {
			t.Errorf("%s: %s, %s, Satz %s", f.name, s, e.Naechtigung, e.NachtSatz)
		}
	}
}

// Egal wie die Reise verläuft: Die Zwölftel aller Länder ergeben zusammen
// die der ganzen Reise, und das Ausland bekommt so viele wie allein gerechnet.
func TestZwoelftelGehenAuf(t *testing.T) {
	z := rand.New(rand.NewPCG(1, 2))
	rechner := map[Methode]*Oesterreich{}
	for _, m := range []Methode{Kalendertag, Stunden24} {
		o, err := NeuOesterreich(m)
		if err != nil {
			t.Fatal(err)
		}
		rechner[m] = o
	}
	mit := func(m Methode, a Anfrage) Ergebnis {
		e, err := rechner[m].Berechne(a)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	laender := []string{"DE", "CH", Inland, "US-NEWYORK"}
	for range 3000 {
		dauer := 1 + z.IntN(5*tagMin)
		von := zeit(t, "2027-01-18 00:00").Add(time.Duration(z.IntN(tagMin)) * time.Minute)
		a := Anfrage{Von: von, Bis: von.Add(time.Duration(dauer) * time.Minute)}
		for m := z.IntN(dauer + 1); m < dauer; m += 1 + z.IntN(tagMin) {
			a.Route = append(a.Route, Halt{von.Add(time.Duration(m) * time.Minute), laender[z.IntN(len(laender))]})
		}
		for d := range 6 {
			if a.Essen == nil {
				a.Essen = map[string]Essen{}
			}
			a.Essen[von.AddDate(0, 0, d).Format(tagFormat)] = Essen{z.IntN(2) == 0, z.IntN(2) == 0}
		}
		e := mit(Stunden24, a)
		ist := 0
		for _, r := range e.Zeitraeume {
			teil := 0
			for _, x := range r.Anteile {
				teil += x.Zwoelftel
				if x.Betrag < 0 || x.Abzug < 0 {
					t.Fatalf("negativ: %+v\n%+v", a, x)
				}
			}
			if ist += teil; teil != r.Zwoelftel || teil > 12 {
				t.Fatalf("%+v\n%+v", a, r)
			}
		}
		soll := zwoelftel(dauer)
		if dauer <= 3*stunde {
			soll = 0
		}
		if ist != soll {
			t.Fatalf("24 Stunden: %d/12, erwartet %d/12\n%+v", ist, soll, a)
		}
		for _, tag := range mit(Kalendertag, a).Tage {
			teil := 0
			for _, x := range tag.Anteile {
				teil += x.Zwoelftel
			}
			minuten := 0
			for _, x := range tag.Teile {
				minuten += x.Dauer()
			}
			if teil != tag.Zwoelftel || minuten != tag.Dauer() {
				t.Fatalf("Kalendertag %s: %d/12 statt %d/12\n%+v", tag.Datum, teil, tag.Zwoelftel, a)
			}
		}
	}
}

func TestSaetze(t *testing.T) {
	o, err := NeuOesterreich(Kalendertag)
	if err != nil {
		t.Fatal(err)
	}
	if l := o.Laender(); len(l) != 174 || l[0].Schluessel != Inland {
		t.Errorf("%d Länder, erstes %v", len(l), l[0])
	}
	for _, l := range o.daten.Laender {
		if l.Name == "" || l.Region == "" || len(l.Saetze) == 0 {
			t.Errorf("unvollständig: %+v", l)
		}
		for _, s := range l.Saetze {
			if _, err := time.Parse(tagFormat, s.Ab); err != nil || o.daten.Quellen[s.Quelle].URL == "" || s.Tag <= 0 || s.Nacht <= 0 {
				t.Errorf("%s: %+v", l.Name, s)
			}
		}
	}
	if _, err := NeuOesterreich("irgendwas"); err == nil {
		t.Error("unbekannte Methode angenommen")
	}
}
