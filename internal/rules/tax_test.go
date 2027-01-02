// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

func mitZahlung(t *testing.T, m Methode, z Zahlung) *Oesterreich {
	t.Helper()
	o, err := NeuOesterreich(m)
	if err != nil {
		t.Fatal(err)
	}
	if o, err = o.Mit(z); err != nil {
		t.Fatal(err)
	}
	return o
}

// Die Beträge sind von Hand gerechnet. 33,60 € ist das Beispiel der WKO für
// einen Kollektivvertrag über der steuerfreien Grenze.
func TestSteuerpflichtigerTeil(t *testing.T) {
	mittag, beide := Essen{Mittag: true}, Essen{Mittag: true, Abend: true}
	for _, f := range []struct {
		name, land, von, bis string
		essen                Essen
		zahlung              Zahlung
		betrag, pflichtig    Cent
	}{
		{"steuerfreier Satz", "AT", "08:00", "20:00", Essen{}, Zahlung{}, 3000, 0},
		{"33,60 € je Tag, 3,60 € darüber (WKO)", "AT", "08:00", "20:00", Essen{}, Zahlung{TagInland: 3360}, 3360, 360},
		{"35 €, 11/12: 32,08 € gegen 27,50 €", "AT", "08:00", "19:00", Essen{}, Zahlung{TagInland: 3500}, 3208, 458},
		{"35 €, ein Essen: 17,50 € gegen 15 €", "AT", "08:00", "20:00", mittag, Zahlung{TagInland: 3500}, 1750, 250},
		{"35 €, zwei Essen: nichts", "AT", "08:00", "20:00", beide, Zahlung{TagInland: 3500}, 0, 0},
		{"weniger als steuerfrei", "AT", "08:00", "20:00", Essen{}, Zahlung{TagInland: 2640}, 2640, 0},
		{"Essen kürzt die Zahlung nicht", "AT", "08:00", "20:00", mittag, Zahlung{EssenUngekuerzt: true}, 3000, 1500},
		{"zwei Essen ungekürzt: alles pflichtig", "AT", "08:00", "20:00", beide, Zahlung{EssenUngekuerzt: true}, 3000, 3000},
		{"Ausland plus 10 %: 38,83 € gegen 35,30 €", "DE", "08:00", "20:00", Essen{}, Zahlung{AuslandProzent: 10}, 3883, 353},
		{"Ausland, ein Essen ungekürzt ist unschädlich", "DE", "08:00", "20:00", mittag, Zahlung{EssenUngekuerzt: true}, 3530, 0},
		{"Ausland, zwei Essen ungekürzt: 11,77 € frei", "DE", "08:00", "20:00", beide, Zahlung{EssenUngekuerzt: true}, 3530, 2353},
		{"Inlandssatz wirkt nicht im Ausland", "DE", "08:00", "20:00", Essen{}, Zahlung{TagInland: 3500}, 3530, 0},
	} {
		for _, m := range []Methode{Kalendertag, Stunden24} {
			von, bis := "2027-01-18 "+f.von, "2027-01-18 "+f.bis
			e, err := mitZahlung(t, m, f.zahlung).Berechne(Anfrage{Von: zeit(t, von), Bis: zeit(t, bis), Route: ganz(t, f.land, von, bis), Essen: map[string]Essen{"2027-01-18": f.essen}})
			if err != nil {
				t.Fatal(err)
			}
			if p, _ := e.Pflichtig("", false); e.Taggeld != f.betrag || p != f.pflichtig {
				t.Errorf("%s, %s: %s, davon pflichtig %s", f.name, m, e.Taggeld, p)
			}
		}
	}
}

func TestPflichtigAbTag(t *testing.T) {
	// Montag 8 Uhr bis Donnerstag 12 Uhr, Nächte auf Di, Mi und Do zu 20 €.
	a := Anfrage{Von: zeit(t, "2027-01-18 08:00"), Bis: zeit(t, "2027-01-21 12:00"), Naechtigung: Pauschale}
	z := Zahlung{NachtInland: 2000}
	for _, f := range []struct {
		m          Methode
		ab         string
		nacht      bool
		tag, naech Cent
	}{
		{Kalendertag, "", false, 0, 900},
		{Kalendertag, "2027-01-20", false, 3000 + 3000, 900},
		{Kalendertag, "2027-01-20", true, 3000 + 3000, 300 + 300 + 2000}, // nur die Nacht auf Donnerstag beginnt am Mittwoch
		{Stunden24, "2027-01-20", false, 3000 + 1000, 900},
		{Kalendertag, "2027-01-18", true, 12000, 6000},
	} {
		e, err := mitZahlung(t, f.m, z).Berechne(a)
		if err != nil {
			t.Fatal(err)
		}
		if tag, n := e.Pflichtig(f.ab, f.nacht); tag != f.tag || n != f.naech {
			t.Errorf("%+v: %s und %s", f, tag, n)
		}
	}
	// Eine Reise aus der ersten Version kennt weder Anteile noch Nächte.
	alt := Ergebnis{Tage: []Tag{{Datum: "2027-01-18", Betrag: 3000}, {Datum: "2027-01-19", Betrag: 2000}}, Naechte: 1, NachtSatz: 1700, Taggeld: 5000, Naechtigung: 1700}
	if tag, n := alt.Pflichtig("", false); tag != 0 || n != 0 {
		t.Errorf("alte Reise: %s und %s", tag, n)
	}
	if tag, n := alt.Pflichtig("2027-01-18", true); tag != 5000 || n != 1700 {
		t.Errorf("alte Reise ab Beginn: %s und %s", tag, n)
	}
}

// Für beliebige Reisen gilt: Steuerfrei bleibt nie mehr als ohne eigene
// Zahlung, und wer nur die steuerfreien Sätze zahlt, hat nichts Pflichtiges.
func TestSteuerfreiNieUeberDerGrenze(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	werke := map[Methode]*Oesterreich{Kalendertag: mitZahlung(t, Kalendertag, Zahlung{}), Stunden24: mitZahlung(t, Stunden24, Zahlung{})}
	for range 1000 {
		von := zeit(t, "2027-01-18 00:00").Add(time.Duration(r.IntN(1440)) * time.Minute)
		bis := von.Add(time.Duration(1+r.IntN(5*1440)) * time.Minute)
		a := Anfrage{Von: von, Bis: bis, Naechtigung: Pauschale, Essen: map[string]Essen{}}
		for d := 18; d < 24; d++ {
			a.Essen[time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC).Format(tagFormat)] = Essen{r.IntN(2) == 0, r.IntN(2) == 0}
		}
		if r.IntN(2) == 0 {
			raus := von.Add(bis.Sub(von) / 4)
			a.Route = []Halt{{raus.Truncate(time.Minute), "DE"}, {bis.Add(-bis.Sub(von) / 5).Truncate(time.Minute), Inland}}
		}
		m := []Methode{Kalendertag, Stunden24}[r.IntN(2)]
		grenze, err := werke[m].Berechne(a)
		if err != nil {
			t.Fatal(err)
		}
		if tag, n := grenze.Pflichtig("", false); tag != 0 || n != 0 {
			t.Fatalf("%+v: pflichtig %s und %s ohne eigene Zahlung", a, tag, n)
		}
		z := Zahlung{TagInland: Cent(r.IntN(6000)), NachtInland: Cent(r.IntN(4000)), AuslandProzent: r.IntN(50), EssenUngekuerzt: r.IntN(2) == 0}
		eigenes, err := werke[m].Mit(z)
		if err != nil {
			t.Fatal(err)
		}
		e, err := eigenes.Berechne(a)
		if err != nil {
			t.Fatal(err)
		}
		tag, n := e.Pflichtig("", false)
		if tag < 0 || n < 0 || e.Taggeld-tag > grenze.Taggeld || e.Naechtigung-n > grenze.Naechtigung {
			t.Fatalf("%+v %+v: Taggeld %s, pflichtig %s, Grenze %s; Nacht %s, %s, %s", a, z, e.Taggeld, tag, grenze.Taggeld, e.Naechtigung, n, grenze.Naechtigung)
		}
	}
}

func TestEnthalten(t *testing.T) {
	for _, f := range []struct {
		brutto Cent
		satz   int
		soll   Cent
	}{
		{5680, 100, 516},                                                       // Beispiel Wien-Villach im Unternehmensserviceportal
		{3000, 100, 273}, {2000, 100, 182}, {1700, 100, 155}, {9500, 100, 864}, // WKO, Geschäftsreisen
		{12000, 200, 2000}, {11300, 130, 1300}, {1049, 49, 49}, {999, 0, 0},
	} {
		if s := Enthalten(f.brutto, f.satz); s != f.soll {
			t.Errorf("%s zu %d Promille: %s, erwartet %s", f.brutto, f.satz, s, f.soll)
		}
	}
}

func TestSteuersaetze(t *testing.T) {
	o := mitZahlung(t, Kalendertag, Zahlung{})
	for tag, soll := range map[string][]int{"2026-06-30": {0, 100, 130, 200}, "2026-07-01": {0, 49, 100, 130, 200}} {
		if l := o.Steuersaetze(tag); !reflect.DeepEqual(l, soll) {
			t.Errorf("%s: %v", tag, l)
		}
	}
	o.daten.USt[3].Bis = "2026-12-31"
	if l := o.Steuersaetze("2027-01-01"); len(l) != 4 {
		t.Errorf("abgelaufener Satz: %v", l)
	}
}
