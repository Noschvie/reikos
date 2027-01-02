// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Noschvie/reikos/internal/trip"
)

type auswertungSeite struct {
	trip.Auswertung
	Name            string // "Jänner 2027" oder "2027"
	Jahr            int
	Jahresansicht   bool
	Vorher, Nachher string // Adressen
	AnsichtWechseln string
	AlleProjekte    string
	AllePersonen    string
	Tabellen        []gruppentabelle
}

// gruppentabelle zeigt Summen, jede Zeile führt zu ihren Reisen.
type gruppentabelle struct {
	Titel, Spalte string
	Zeilen        []gruppenzeile
}

type gruppenzeile struct {
	trip.Gruppe
	Link string
}

// auswertungURL enthält nur, was von der Vorgabe abweicht.
func auswertungURL(a trip.Filter) string {
	q := url.Values{}
	if len(a.Zeitraum) == len("2027") {
		q.Set("jahr", a.Zeitraum)
	} else if a.Zeitraum != "" {
		q.Set("monat", a.Zeitraum)
	}
	if a.Projekt != "" {
		q.Set("projekt", a.Projekt)
	}
	if a.Person != 0 {
		q.Set("person", strconv.FormatInt(a.Person, 10))
	}
	return (&url.URL{Path: "/auswertung", RawQuery: q.Encode()}).String()
}

func (s *Server) auswertung(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wahl := trip.Filter{Projekt: q.Get("projekt")}
	if p := q.Get("person"); p != "" {
		var err error
		if wahl.Person, err = strconv.ParseInt(p, 10, 64); err != nil || wahl.Person <= 0 {
			fehlerseite(w, r, trip.ErrNichtGefunden)
			return
		}
	}
	mit := func(aendere func(*trip.Filter)) string {
		neu := wahl
		aendere(&neu)
		return auswertungURL(neu)
	}
	am := func(t time.Time, format string) string {
		return mit(func(a *trip.Filter) { a.Zeitraum = t.Format(format) })
	}

	var n auswertungSeite
	if j, err := time.Parse("2006", q.Get("jahr")); err == nil {
		wahl.Zeitraum = j.Format("2006")
		n = auswertungSeite{Name: wahl.Zeitraum, Jahr: j.Year(), Jahresansicht: true, Vorher: am(j.AddDate(-1, 0, 0), "2006"), Nachher: am(j.AddDate(1, 0, 0), "2006"),
			AnsichtWechseln: mit(func(a *trip.Filter) { a.Zeitraum = "" })}
	} else {
		m, err := time.Parse("2006-01", q.Get("monat"))
		if err != nil {
			jetzt := time.Now().In(wien)
			m = time.Date(jetzt.Year(), jetzt.Month(), 1, 0, 0, 0, 0, time.UTC)
		}
		wahl.Zeitraum = m.Format("2006-01")
		n = auswertungSeite{Name: monatsname(m), Jahr: m.Year(), Vorher: am(m.AddDate(0, -1, 0), "2006-01"), Nachher: am(m.AddDate(0, 1, 0), "2006-01"),
			AnsichtWechseln: am(m, "2006")}
	}
	var err error
	if n.Auswertung, err = s.Dienst.Auswertung(r.Context(), werFragt(r), wahl); err != nil {
		fehlerseite(w, r, err)
		return
	}
	n.AlleProjekte = mit(func(a *trip.Filter) { a.Projekt = "" })
	n.AllePersonen = mit(func(a *trip.Filter) { a.Person = 0 })

	tabelle := func(titel, spalte string, l []trip.Gruppe, aendere func(*trip.Filter, trip.Gruppe)) {
		t := gruppentabelle{Titel: titel, Spalte: spalte}
		for _, g := range l {
			t.Zeilen = append(t.Zeilen, gruppenzeile{g, mit(func(a *trip.Filter) { aendere(a, g) })})
		}
		n.Tabellen = append(n.Tabellen, t)
	}
	if wahl.Projekt == "" {
		tabelle("Je Projekt", "Projekt", n.Projekte, func(a *trip.Filter, g trip.Gruppe) { a.Projekt = g.Projekt })
	}
	if wahl.Person == 0 {
		tabelle("Je Person", "Person", n.Personen, func(a *trip.Filter, g trip.Gruppe) { a.Person = g.Person })
	}
	if n.Jahresansicht {
		for i, g := range n.Monate {
			if m, err := time.Parse("2006-01", g.Monat); err == nil {
				n.Monate[i].Name = monatsname(m)
			}
		}
		tabelle("Je Monat", "Monat", n.Monate, func(a *trip.Filter, g trip.Gruppe) { a.Zeitraum = g.Monat })
	}
	zeige(w, r, http.StatusOK, "report", "Auswertung "+n.Name, n)
}

func monatsname(m time.Time) string { return fmt.Sprintf("%s %d", monate[m.Month()-1], m.Year()) }
