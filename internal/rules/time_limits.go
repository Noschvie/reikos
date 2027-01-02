// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"slices"
	"time"
)

// Grenzen für steuerfreies Taggeld am selben Einsatzort nach den
// Lohnsteuerrichtlinien 2002.
const (
	fristDurchgehend  = 5   // durchgehend oder mindestens wöchentlich, Rz 718
	fristUnregelmaes  = 15  // unregelmäßig, je Kalenderjahr, Rz 718
	fristSechsMonate  = 183 // tägliche Rückkehr nicht zumutbar, Rz 721
	neubeginnMonate   = 6   // so lange nicht dort: Zählung beginnt neu
	rueckblickMonate  = 24  // so weit zurück wird gezählt, Rz 721
	tageZwischenReise = 7   // größter Abstand bei "mindestens wöchentlich"
)

// Frist ist eine überschrittene Grenze. Ob sie im Einzelfall gilt, hängt von
// Entfernung und Tätigkeit ab, die das Programm nicht kennt.
type Frist struct {
	Art   Fristart
	Tage  int    // gezählte Tage bis zum Ende der Reise
	Ab    string // erster Tag dieser Reise über der Grenze
	Davor int    // davon auf früheren Reisen
}

// Fristart unterscheidet die drei Grenzen.
type Fristart string

const (
	Durchgehend Fristart = "durchgehend"
	Unregelmaes Fristart = "unregelmaessig"
	SechsMonate Fristart = "sechsmonate"
)

// Fristen zählt die Tage an einem Einsatzort. jetzt sind die Tage dieser
// Reise, frueher die Tage auf früheren Reisen, in beliebiger Reihenfolge. An-
// und Abreisetage zählen mit.
func Fristen(frueher, jetzt []time.Time) []Frist {
	if len(jetzt) == 0 {
		return nil
	}
	sortiere := func(l []time.Time) []time.Time {
		l = slices.Clone(l)
		slices.SortFunc(l, time.Time.Compare)
		return slices.CompactFunc(l, time.Time.Equal)
	}
	jetzt = sortiere(jetzt)
	erster := jetzt[0]
	alle := slices.Clone(jetzt)
	for _, t := range frueher {
		if t.Before(erster) {
			alle = append(alle, t)
		}
	}
	alle = sortiere(alle)
	// Nach mehr als sechs Monaten ohne Einsatz beginnt die Zählung neu.
	beginn := 0
	for i := 1; i < len(alle); i++ {
		if alle[i].After(alle[i-1].AddDate(0, neubeginnMonate, 0)) {
			beginn = i
		}
	}
	seit := alle[beginn:]

	// ueber meldet eine Grenze, wenn ihr erster Tag darüber spätestens in
	// diese Reise fällt.
	var erg []Frist
	ueber := func(art Fristart, gezaehlt []time.Time, grenze int) bool {
		if len(gezaehlt) <= grenze {
			return false
		}
		ab := gezaehlt[grenze]
		if ab.Before(erster) {
			ab = erster
		}
		davor := 0
		for _, t := range gezaehlt {
			if t.Before(erster) {
				davor++
			}
		}
		erg = append(erg, Frist{art, len(gezaehlt), ab.Format(tagFormat), davor})
		return true
	}

	// Die fünf Tage sind verbraucht, sobald es seit dem Neubeginn einmal mehr
	// als fünf Tage mit höchstens einer Woche Abstand gab.
	gemeldet := false
	kette := 0
	for i := range seit {
		if i > 0 && seit[i].Sub(seit[i-1]) > tageZwischenReise*24*time.Hour {
			kette = i
		}
		if i-kette >= fristDurchgehend {
			gemeldet = ueber(Durchgehend, seit[kette:], fristDurchgehend)
			break
		}
	}
	if !gemeldet {
		for _, jahr := range slices.Compact([]int{erster.Year(), jetzt[len(jetzt)-1].Year()}) {
			var l []time.Time
			for _, t := range alle {
				if t.Year() == jahr {
					l = append(l, t)
				}
			}
			if ueber(Unregelmaes, l, fristUnregelmaes) {
				break
			}
		}
	}
	rueckblick := erster.AddDate(0, -rueckblickMonate, 0)
	i := slices.IndexFunc(seit, func(t time.Time) bool { return !t.Before(rueckblick) })
	ueber(SechsMonate, seit[i:], fristSechsMonate)
	return erg
}
