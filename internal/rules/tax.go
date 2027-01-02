// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"fmt"
	"slices"
)

// Pauschal abgezogen werden immer 10 % (UStR 2000, Rz 2201).
const vorsteuerPauschal = 100

// Zahlung sagt, was der Dienstgeber zahlt, wenn es von den steuerfreien
// Sätzen abweicht. Ohne Angaben zahlt er genau diese Sätze.
type Zahlung struct {
	TagInland       Cent // je vollem Tag, 0 = steuerfreier Satz
	NachtInland     Cent // je Nacht, 0 = steuerfreier Satz
	AuslandProzent  int  // Aufschlag auf alle Auslandssätze
	EssenUngekuerzt bool // gestellte Essen kürzen die Zahlung nicht, nur die steuerfreie Grenze
	Vorsteuer       bool // Vorsteuer aus Taggeld und Nächtigungsgeld abziehen
}

// Mit liefert dasselbe Regelwerk mit anderen Zahlungen des Dienstgebers.
func (o *Oesterreich) Mit(z Zahlung) (*Oesterreich, error) {
	if z.TagInland < 0 || z.NachtInland < 0 || z.AuslandProzent < 0 || z.AuslandProzent > 200 {
		return nil, fmt.Errorf("unzulässige Zahlung des Dienstgebers: %+v", z)
	}
	neu := *o
	neu.zahlung = z
	return &neu, nil
}

func (z Zahlung) tagsatz(frei Cent, inland bool) Cent { return z.satz(frei, z.TagInland, inland) }

func (z Zahlung) nachtsatz(frei Cent, inland bool) Cent { return z.satz(frei, z.NachtInland, inland) }

func (z Zahlung) satz(frei, eigener Cent, inland bool) Cent {
	switch {
	case !inland:
		return runde(int64(frei)*int64(100+z.AuslandProzent), 100)
	case eigener > 0:
		return eigener
	}
	return frei
}

// Steuersaetze erfüllt Regelwerk.
func (o *Oesterreich) Steuersaetze(tag string) []int {
	l := []int{0}
	for _, s := range o.daten.USt {
		if s.Ab <= tag && (s.Bis == "" || tag <= s.Bis) {
			l = append(l, s.Promille)
		}
	}
	slices.Sort(l)
	return l
}

// Enthalten rechnet die Umsatzsteuer aus einem Bruttobetrag heraus.
func Enthalten(brutto Cent, promille int) Cent {
	return runde(int64(brutto)*int64(promille), int64(1000+promille))
}

// Pflichtig liefert den steuerpflichtigen Teil von Taggeld und
// Nächtigungsgeld. Ab dem Tag ab ("2027-01-18", leer = nie) ist das ganze
// Taggeld steuerpflichtig, mit nacht auch das Nächtigungsgeld für Nächte, die
// an diesem Tag oder später beginnen. Ein Zeitraum der 24-Stunden-Methode
// zählt zu dem Tag, an dem er beginnt.
func (e Ergebnis) Pflichtig(ab string, nacht bool) (tag, naechtigung Cent) {
	zaehle := func(datum string, betrag Cent, l []Anteil) {
		if ab != "" && datum >= ab {
			tag += betrag
			return
		}
		for _, a := range l {
			tag += a.Pflichtig
		}
	}
	for _, z := range e.Zeitraeume {
		zaehle(z.Von.Format(tagFormat), z.Betrag, z.Anteile)
	}
	if len(e.Zeitraeume) == 0 {
		for _, t := range e.Tage {
			zaehle(t.Datum, t.Betrag, t.Anteile)
		}
	}
	if e.Naechtigung == 0 {
		return tag, 0
	}
	liste := e.Nachtliste
	if len(liste) == 0 && len(e.Tage) > 0 { // Reise aus einer älteren Version
		for _, t := range e.Tage[1:] {
			liste = append(liste, Nacht{Datum: t.Datum, Satz: e.NachtSatz})
		}
	}
	for _, n := range liste {
		if nacht && ab != "" && n.Datum > ab {
			naechtigung += n.Satz
		} else {
			naechtigung += n.Pflichtig
		}
	}
	return tag, naechtigung
}
