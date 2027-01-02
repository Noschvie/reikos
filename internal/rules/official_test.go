// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"testing"
	"time"
)

// stufen ist die Tabelle des Unternehmensserviceportals zum Taggeld: bis drei
// Stunden nichts, danach je angefangener Stunde ein Zwölftel, über elf Stunden
// der volle Satz. Im Inland stehen die Beträge dort. Für das Ausland sind sie
// aus Satz mal Zwölftel von Hand gerechnet, kaufmännisch gerundet.
// https://www.usp.gv.at/mitarbeiter/entgelt/dienstreise/inlandsdienstreise.html
var stufen = []struct {
	bis, zwoelftel int // Stunden einschließlich, Zwölftel
	at, de, ch     Cent
}{
	{3, 0, 0, 0, 0},
	{4, 4, 1000, 1177, 1227},
	{5, 5, 1250, 1471, 1533},
	{6, 6, 1500, 1765, 1840},
	{7, 7, 1750, 2059, 2147},
	{8, 8, 2000, 2353, 2453},
	{9, 9, 2250, 2648, 2760},
	{10, 10, 2500, 2942, 3067},
	{11, 11, 2750, 3236, 3373},
	{24, 12, 3000, 3530, 3680},
}

// Jede Stufe beginnt eine Minute nach der vorigen und gilt bis zur vollen Stunde.
func TestStufenDesTaggelds(t *testing.T) {
	von := zeit(t, "2027-01-18 00:00")
	beginn := 1
	for _, s := range stufen {
		for land, soll := range map[string]Cent{Inland: s.at, "DE": s.de, "CH": s.ch} {
			for _, minuten := range []int{beginn, s.bis * stunde} {
				bis := von.Add(time.Duration(minuten) * time.Minute)
				a := Anfrage{Von: von, Bis: bis}
				if land != Inland {
					a.Route = []Halt{{von, land}, {bis, Inland}}
				}
				for _, m := range []Methode{Kalendertag, Stunden24} {
					e := rechneMit(t, m, a)
					z := e.Tage[0].Zwoelftel
					if m == Stunden24 {
						z = 0
						for _, r := range e.Zeitraeume {
							z += r.Zwoelftel
						}
					}
					if e.Taggeld != soll || z != s.zwoelftel {
						t.Errorf("%s, %d Minuten, %s: %d/12 = %s, erwartet %d/12 = %s", land, minuten, m, z, e.Taggeld, s.zwoelftel, soll)
					}
				}
			}
		}
		beginn = s.bis*stunde + 1
	}
}

// TestSaetzeLautWKO vergleicht häufige Ziele mit einer zweiten Quelle, der
// Liste der Wirtschaftskammer (Stand 1.1.2026, abgerufen am 1.1.2027). Das
// findet Tippfehler und verrutschte Zeilen in rates.json.
// https://www.wko.at/sbg/entlohnung/auslandsreise-kostensaetze
func TestSaetzeLautWKO(t *testing.T) {
	for land, soll := range map[string][2]Cent{ // Tag, Nacht
		"DE": {3530, 2790}, "DE-GRENZORT": {3070, 1810},
		"CH": {3680, 3270}, "LI": {3070, 1810},
		"IT": {3580, 2790}, "IT-ROM": {4060, 3640},
		"SI": {3100, 2330}, "HR": {3100, 2330},
		"HU": {2660, 2660}, "HU-BUDAPEST": {3100, 2660},
		"SK": {2790, 1590}, "SK-BRATISLAVA": {3100, 2440},
		"CZ": {3100, 2440}, "PL": {3270, 2510}, "RO": {3680, 2730},
		"FR": {3270, 2400}, "FR-PARIS": {3580, 3270},
		"GB": {3680, 3640}, "GB-LONDON": {4140, 4140},
		"BE": {3530, 2270}, "BE-BRUESSEL": {4140, 3200},
		"NL": {3530, 2790}, "LU": {3530, 2270}, "ES": {3420, 3050},
		"DK": {4140, 4140}, "SE": {4290, 4140}, "TR": {3100, 3640},
		"US": {5230, 4290}, "US-NEWYORK": {6540, 5100}, "JP": {6560, 4290},
	} {
		t.Run(land, func(t *testing.T) {
			// Ein voller Tag und eine Nacht im Land, gerechnet wie eine echte Reise.
			a := anfrage(t, "2027-01-18 00:00", "2027-01-19 00:01", land+" 2027-01-18 00:00; AT 2027-01-19 00:01")
			a.Naechtigung = Pauschale
			e := rechne(t, a)
			if e.TagSatz != soll[0] || e.Tage[0].Betrag != soll[0] || e.Naechtigung != soll[1] {
				t.Errorf("Tag %s, Nacht %s, erwartet %s und %s", e.TagSatz, e.Naechtigung, soll[0], soll[1])
			}
		})
	}
}

// Vor dem Jahr 2025 galten 26,40 € und 15 €. Diese Sätze fehlen hier, deshalb
// darf eine ältere Reise nicht stillschweigend mit den neuen gerechnet werden.
func TestErsterTagMitSaetzen(t *testing.T) {
	a := anfrage(t, "2025-01-01 08:00", "2025-01-01 20:00", "")
	if e := rechne(t, a); e.Taggeld != 3000 {
		t.Errorf("1.1.2025: %s", e.Taggeld)
	}
	o, err := NeuOesterreich(Kalendertag)
	if err != nil {
		t.Fatal(err)
	}
	// Auch ein einziger Tag vor dem Stichtag genügt.
	if e, err := o.Berechne(anfrage(t, "2024-12-31 08:00", "2025-01-01 20:00", "")); err == nil {
		t.Errorf("ab 31.12.2024 gerechnet: %s", e.Taggeld)
	}
}
