// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"cmp"
	"context"
	"slices"
	"strings"
)

// Filter schränkt die Auswertung ein.
type Filter struct {
	Zeitraum string // Monat "2027-01" oder Jahr "2027", in dem die Reise endet
	Projekt  string // Nummer, leer = alle
	Person   int64  // 0 = alle
}

// Gruppe ist die Summe über alle Reisen mit demselben Merkmal.
type Gruppe struct {
	Projekt string // Nummer, nur bei Projekten
	Person  int64  // nur bei Personen
	Monat   string // "2027-01", nur bei Monaten
	Name    string // bei Monaten leer
	Reisen  int
	Summe   Steuerzeile
}

// Auswertung fasst geprüfte Reisen zusammen.
type Auswertung struct {
	Reisen                     []Reise
	Steuer                     Steuer
	Projekte, Personen, Monate []Gruppe
	// Projekt und Person benennen die Auswahl, leer = alle.
	Projekt, Person string
}

// Auswertung liefert alle geprüften Reisen der Auswahl, auch die eigenen:
// Ohne sie wären die Summen falsch.
func (d *Dienst) Auswertung(ctx context.Context, b Benutzer, w Filter) (Auswertung, error) {
	if b.Rolle != Abrechner {
		return Auswertung{}, ErrVerboten
	}
	alle, err := d.speicher.Reisen(ctx)
	if err != nil {
		return Auswertung{}, err
	}
	projekte, err := d.speicher.Projekte(ctx)
	if err != nil {
		return Auswertung{}, err
	}
	// Auf den Reisen steht der Name vom Antrag, hier gilt der heutige.
	namen := map[string]string{}
	for _, p := range projekte {
		namen[strings.ToLower(p.Nummer)] = p.Bezeichnung()
	}
	a := Auswertung{}
	if w.Projekt = strings.ToLower(w.Projekt); w.Projekt != "" {
		if a.Projekt = namen[w.Projekt]; a.Projekt == "" {
			return Auswertung{}, ErrNichtGefunden
		}
	}
	if w.Person != 0 {
		i := slices.IndexFunc(alle, func(r Reise) bool { return r.Inhaber.ID == w.Person })
		if i < 0 {
			return Auswertung{}, ErrNichtGefunden
		}
		a.Person = alle[i].Inhaber.Name
	}
	var steuern []Steuer
	for _, r := range alle {
		nummer, monat := r.projektnummer(), r.Bis.Format("2006-01")
		if r.Stand != Geprueft && r.Stand != Bezahlt || !strings.HasPrefix(monat, w.Zeitraum) ||
			w.Projekt != "" && nummer != w.Projekt || w.Person != 0 && r.Inhaber.ID != w.Person {
			continue
		}
		s := r.Steuer()
		a.Reisen = append(a.Reisen, r)
		steuern = append(steuern, s)
		a.Projekte = dazu(a.Projekte, Gruppe{Projekt: nummer, Name: cmp.Or(namen[nummer], r.Projekt)}, s.Summe)
		a.Personen = dazu(a.Personen, Gruppe{Person: r.Inhaber.ID, Name: r.Inhaber.Name}, s.Summe)
		a.Monate = dazu(a.Monate, Gruppe{Monat: monat}, s.Summe)
	}
	a.Steuer = Summiere(steuern)
	for _, l := range [][]Gruppe{a.Projekte, a.Personen, a.Monate} {
		slices.SortFunc(l, func(x, y Gruppe) int {
			return cmp.Or(cmp.Compare(x.Projekt, y.Projekt), cmp.Compare(x.Monat, y.Monat),
				cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.Person, y.Person))
		})
	}
	return a, nil
}

// projektnummer ist der feste Teil der Bezeichnung, in Kleinbuchstaben. Wie in
// der Datenbank zählt Groß- und Kleinschreibung bei Nummern nicht.
func (r Reise) projektnummer() string {
	n, _, _ := strings.Cut(r.Projekt, " ")
	return strings.ToLower(n)
}

// dazu zählt eine Reise zu ihrer Gruppe.
func dazu(l []Gruppe, g Gruppe, z Steuerzeile) []Gruppe {
	i := slices.IndexFunc(l, func(x Gruppe) bool { return x.Projekt == g.Projekt && x.Person == g.Person && x.Monat == g.Monat })
	if i < 0 {
		i = len(l)
		l = append(l, g)
	}
	l[i].Reisen++
	l[i].Summe.zaehle(z)
	return l
}
