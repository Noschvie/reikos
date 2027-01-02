// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// baldTage: So knapp vor dem Reisebeginn oder dem Ende der Einreichfrist wird
// eine Reise hervorgehoben.
const baldTage = 7

// startseite ist die erste Seite nach der Anmeldung.
func startseite(b trip.Benutzer) string {
	if b.Rolle == trip.Abrechner {
		return "/uebersicht"
	}
	return "/reisen"
}

type merkmal struct {
	Text       string
	Dringend   bool
	Abgelaufen bool
}

type offeneReise struct {
	trip.Offen
	Wann     string // z. B. "vor 3 Tagen"
	Merkmale []merkmal
}

type uebersichtSeite struct {
	Datum                               string
	Kacheln                             []kachelLink
	Antraege, Abrechnungen, Ausstaendig []offeneReise
}

type kachelLink struct {
	kachel
	Ziel string
}

// ortszeit lässt die Zeitzone weg, weil Reisezeiten ohne sie gespeichert sind.
func ortszeit(t time.Time) time.Time {
	t = t.In(wien)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// tageBis zählt Kalendertage, nicht volle 24 Stunden.
func tageBis(von, bis time.Time) int {
	const tag = 24 * time.Hour
	return int(bis.Truncate(tag).Sub(von.Truncate(tag)) / tag)
}

func vorTagen(n int) string {
	switch {
	case n <= 0:
		return "heute"
	case n == 1:
		return "gestern"
	}
	return fmt.Sprintf("vor %d Tagen", n)
}

// reisebeginn beschreibt, wie viel Zeit für die Genehmigung bleibt.
func reisebeginn(von, jetzt time.Time) merkmal {
	n := tageBis(jetzt, von)
	switch {
	case !von.After(jetzt):
		return merkmal{Text: "Reise hat schon begonnen", Dringend: true}
	case n == 0:
		return merkmal{Text: "Beginnt heute", Dringend: true}
	case n == 1:
		return merkmal{Text: "Beginnt morgen", Dringend: true}
	}
	return merkmal{Text: fmt.Sprintf("Beginnt in %d Tagen", n), Dringend: n <= baldTage}
}

// einreichfrist beschreibt, wie viel Zeit zum Einreichen bleibt.
func einreichfrist(ende, jetzt time.Time) merkmal {
	m := merkmal{Text: "Frist " + ende.Format("2.1.2006")}
	switch n := tageBis(jetzt, ende); {
	case n < 0:
		m.Text += ", seit " + anzahl(-n, "Tag", "Tagen") + " abgelaufen"
		m.Abgelaufen = true
	case n == 0:
		m.Text += ", endet heute"
		m.Dringend = true
	case n <= baldTage:
		m.Text += ", noch " + anzahl(n, "Tag", "Tage")
		m.Dringend = true
	}
	return m
}

// eigeneFrist zeigt Reisenden die Einreichfrist, sobald die Reise vorbei und
// noch nicht eingereicht ist.
func eigeneFrist(r trip.Reise) *merkmal {
	jetzt := ortszeit(time.Now())
	if r.Stand != trip.Genehmigt || !r.Bis.Before(jetzt) {
		return nil
	}
	m := einreichfrist(r.Einreichfrist(), jetzt)
	return &m
}

func neueUebersicht(u trip.Uebersicht, jetzt time.Time) uebersichtSeite {
	s := uebersichtSeite{Datum: zeitraum(jetzt, jetzt)}
	bald := 0
	for _, o := range u.Antraege {
		m := reisebeginn(o.Von, jetzt)
		if m.Dringend {
			bald++
		}
		s.Antraege = append(s.Antraege, offeneReise{o, vorTagen(tageBis(ortszeit(o.Seit), jetzt)), []merkmal{m}})
	}
	var summe rules.Cent
	for _, o := range u.Abrechnungen {
		summe += o.Erstattung()
		z := offeneReise{Offen: o, Wann: vorTagen(tageBis(ortszeit(o.Seit), jetzt))}
		if o.Frist {
			z.Merkmale = append(z.Merkmale, merkmal{Text: "Steuerliche Frist prüfen", Dringend: true})
		}
		if f := o.Fehlende(); len(f) > 0 {
			z.Merkmale = append(z.Merkmale, merkmal{Text: "Ohne " + strings.Join(f, ", ")})
		}
		s.Abrechnungen = append(s.Abrechnungen, z)
	}
	abgelaufen, knapp := 0, 0
	for _, o := range u.Ausstaendig {
		z := offeneReise{Offen: o, Wann: vorTagen(tageBis(o.Bis, jetzt))}
		m := einreichfrist(o.Einreichfrist(), jetzt)
		if m.Abgelaufen {
			abgelaufen++
		}
		if m.Dringend {
			knapp++
		}
		z.Merkmale = []merkmal{m}
		if o.Zurueckgegeben {
			z.Merkmale = append(z.Merkmale, merkmal{Text: "Zurückgegeben " + vorTagen(tageBis(ortszeit(o.Seit), jetzt))})
		}
		s.Ausstaendig = append(s.Ausstaendig, z)
	}
	zusatz := func(n int, text, sonst string) string {
		if n > 0 {
			return fmt.Sprintf(text, n)
		}
		return sonst
	}
	s.Kacheln = []kachelLink{
		{kachel{Name: "Anträge genehmigen", Wert: fmt.Sprint(len(u.Antraege)), Zusatz: zusatz(bald, fmt.Sprintf("davon %%d mit Beginn binnen %d Tagen", baldTage), "keiner eilt")}, "#antraege"},
		{kachel{Name: "Abrechnungen prüfen", Wert: fmt.Sprint(len(u.Abrechnungen)), Zusatz: "zusammen " + summe.String()}, "#abrechnungen"},
		{kachel{Name: "Noch nicht eingereicht", Wert: fmt.Sprint(len(u.Ausstaendig)), Zusatz: zusatz(abgelaufen, "davon %d nach Ablauf der Frist", zusatz(knapp, fmt.Sprintf("bei %%d endet die Frist binnen %d Tagen", baldTage), "alle innerhalb der Frist"))}, "#ausstaendig"},
	}
	return s
}

func (s *Server) uebersicht(w http.ResponseWriter, r *http.Request) {
	jetzt := ortszeit(time.Now())
	u, err := s.Dienst.Uebersicht(r.Context(), werFragt(r), jetzt)
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, http.StatusOK, "dashboard", "Übersicht", neueUebersicht(u, jetzt))
}
