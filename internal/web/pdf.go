// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/pdf"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// pdfFrist begrenzt, wie lange das Erzeugen samt Warten dauern darf. Sie liegt
// unter dem WriteTimeout des Servers, damit die Meldung noch ankommt.
const pdfFrist = 90 * time.Second

// pdfPlatz lässt nur ein PDF gleichzeitig entstehen: Große Fotos brauchen viel
// Arbeitsspeicher.
var pdfPlatz = make(chan struct{}, 1)

// abrechnungPDF liefert die Abrechnung samt Belegen an alle, die die Reise
// sehen dürfen.
func (s *Server) abrechnungPDF(w http.ResponseWriter, r *http.Request) {
	wer := werFragt(r)
	re, err := s.Dienst.Reise(r.Context(), wer, r.PathValue("nr"))
	if err == nil && !re.Stand.Abgerechnet() {
		err = trip.ErrStand
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	ctx, ab := context.WithTimeout(r.Context(), pdfFrist)
	defer ab()
	var daten []byte
	select {
	case pdfPlatz <- struct{}{}:
		defer func() { <-pdfPlatz }()
		daten, err = s.Auftritt.Erzeuge(ctx, s.pdfDokument(ctx, wer, re, time.Now()))
	case <-ctx.Done():
		err = ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		slog.Error("PDF", "reise", re.Nummer, "fehler", err)
		zeige(w, r, http.StatusServiceUnavailable, "error", "Fehler", "Das PDF braucht zu lange. Bitte versuche es in ein paar Minuten noch einmal.")
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	// Der PDF-Betrachter des Browsers verträgt keine strengere Richtlinie.
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", "Reisekostenabrechnung_"+re.Nummer+".pdf"))
	w.Header().Set("Content-Length", strconv.Itoa(len(daten)))
	w.Write(daten)
}

// pdfDokument formuliert eine Reise für das PDF. Vorsteuer und interne
// Bemerkungen stehen nicht darin, denn auch die reisende Person bekommt es.
func (s *Server) pdfDokument(ctx context.Context, wer trip.Benutzer, r trip.Reise, jetzt time.Time) pdf.Dokument {
	zeit := format("2.1.2006, 15:04")
	d := pdf.Dokument{
		Art: "Reisekostenabrechnung", Nummer: r.Nummer, Titel: r.Ziel + ", " + zeitraum(r.Von, r.Bis), Erstellt: jetzt.In(wien),
		Angaben: []pdf.Angabe{
			{Name: "Person", Wert: r.Inhaber.Name}, {Name: "Projekt", Wert: r.Projekt},
			{Name: "Ziel", Wert: r.Ziel + " (" + s.Dienst.Landname(r.Land) + ")"}, {Name: "Reisezweck", Wert: r.Zweck},
			{Name: "Beginn", Wert: zeit(r.Von)}, {Name: "Ende", Wert: zeit(r.Bis)},
			{Name: "Verkehrsmittel", Wert: auswahlName(trip.Fahrten, string(r.Antrag.Fahrt))},
			{Name: "Nächtigung", Wert: auswahlName(trip.Naechtigungen, string(r.Antrag.Naechtigung))},
		},
	}
	if r.Berechnung.Naechte == 0 {
		d.Angaben[len(d.Angaben)-1].Wert = "keine"
	}
	if r.Adresse != "" {
		d.Angaben = append(d.Angaben, pdf.Angabe{Name: "Adresse am Ziel", Wert: r.Adresse})
	}
	if r.Stand == trip.Eingereicht {
		d.Warnung = "Noch nicht geprüft. Beträge und steuerliche Einstufung können sich ändern."
	}
	d.Tabellen = append(d.Tabellen, pdfErstattung(r), pdfTaggeld(r, s.route(r.Antrag)))
	if len(r.Belege) > 0 {
		t := pdf.Tabelle{Titel: "Belege", Spalten: []pdf.Spalte{{Name: "Nr.", Breite: .08}, {Name: "Datum", Breite: .14}, {Name: "Art", Breite: .2}, {Name: "Bezeichnung", Breite: .4}, {Name: "Betrag", Breite: .18, Rechts: true}}}
		for i, b := range r.Belege {
			nr, art := strconv.Itoa(i+1), belegArt(b)
			tag := datum(b.Datum)
			z := pdf.Zeile{Zellen: []string{nr, tag, art, b.Name, b.Betrag.String()}}
			if b.Ausland {
				z.Zusatz = []string{"Ausländischer Beleg"}
			}
			fremd := ""
			if b.Fremd != nil {
				fremd = b.Fremd.Summe()
				z.Zusatz = append(z.Zusatz, fremd+" ("+b.Fremd.Kurstext()+")")
			}
			t.Zeilen = append(t.Zeilen, z)
			d.Belege = append(d.Belege, pdf.Beleg{
				Titel: "Beleg " + nr + ": " + b.Name, Angaben: strings.Join(slices.DeleteFunc([]string{art, tag, fremd, b.Betrag.String()}, func(t string) bool { return t == "" }), " · "), Typ: b.Typ,
				Datei: func() ([]byte, error) {
					_, datei, err := s.Dienst.BelegDatei(ctx, wer, r.Nummer, b.ID)
					return datei, err
				},
			})
		}
		d.Tabellen = append(d.Tabellen, t)
	}
	f := pdf.Tabelle{Titel: "Freigaben", Spalten: []pdf.Spalte{{Name: "Schritt", Breite: .36}, {Name: "Person", Breite: .36}, {Name: "Zeitpunkt", Breite: .28, Rechts: true}},
		Fussnote: []string{"Elektronisch erfasst in reikos."}}
	for _, e := range r.Freigaben() {
		f.Zeilen = append(f.Zeilen, pdf.Zeile{Zellen: []string{schritte[e.Nach], e.Person, zeit(e.Zeit.In(wien))}})
	}
	d.Tabellen = append(d.Tabellen, f)
	return d
}

func pdfErstattung(r trip.Reise) pdf.Tabelle {
	e, st := r.Berechnung, r.Steuer()
	t := pdf.Tabelle{Titel: "Erstattung", Spalten: []pdf.Spalte{{Name: "Ersatz", Breite: .46}, {Name: "Steuerfrei", Breite: .18, Rechts: true}, {Name: "Steuerpflichtig", Breite: .18, Rechts: true}, {Name: "Betrag", Breite: .18, Rechts: true}}}
	zusatz := map[string]string{"Belege": anzahl(len(r.Belege), "Beleg", "Belege") + ", Liste siehe unten"}
	if e.Fahrt > 0 {
		zusatz["Kilometergeld"] = fmt.Sprintf("%d km zu %s", r.Kilometer, e.KMSatz)
	}
	if e.Naechtigung > 0 {
		zusatz["Nächtigungsgeld"] = anzahl(e.Naechte, "Nacht", "Nächte")
		if e.NachtSatz > 0 {
			zusatz["Nächtigungsgeld"] += " zu " + e.NachtSatz.String()
		}
	}
	for _, z := range st.Zeilen {
		if z.Betrag == 0 && z.Name != "Taggeld" {
			continue
		}
		x := pdf.Zeile{Zellen: []string{z.Name, z.Frei.String(), z.Pflichtig.String(), z.Betrag.String()}}
		if h := zusatz[z.Name]; h != "" {
			x.Zusatz = []string{h}
		}
		t.Zeilen = append(t.Zeilen, x)
	}
	t.Zeilen = append(t.Zeilen, pdf.Zeile{Summe: true, Zellen: []string{"Summe", st.Summe.Frei.String(), st.Summe.Pflichtig.String(), st.Summe.Betrag.String()}})
	if r.PflichtigAb != "" {
		was := "Taggeld"
		if r.PflichtigNacht {
			was += " und Nächtigungsgeld"
		}
		t.Fussnote = append(t.Fussnote, was+" steuerpflichtig ab "+datum(r.PflichtigAb)+".")
	}
	return t
}

// pdfTaggeld zeigt, wie das Taggeld je Tag zustande kommt.
func pdfTaggeld(r trip.Reise, route []string) pdf.Tabelle {
	e := r.Berechnung
	t := pdf.Tabelle{Titel: "Taggeld nach Tagen", Spalten: []pdf.Spalte{{Name: "Tag", Breite: .18}, {Name: "Unterwegs", Breite: .24}, {Name: "Gestellte Essen", Breite: .26}, {Name: "Zwölftel", Breite: .14, Rechts: true}, {Name: "Taggeld", Breite: .18, Rechts: true}}}
	stunden := e.Methode == rules.Stunden24
	for _, tag := range e.Tage {
		var essen []string
		if tag.Essen.Mittag {
			essen = append(essen, "Mittag")
		}
		if tag.Essen.Abend {
			essen = append(essen, "Abend")
		}
		z := pdf.Zeile{Zellen: []string{wochentag(tag.Datum), minuten(tag.VonMin) + " bis " + minuten(tag.BisMin), strings.Join(essen, ", "), "", ""}}
		switch {
		case tag.Privat:
			z.Zellen[2] = "privater Tag"
		case !stunden:
			z.Zellen[3], z.Zellen[4] = fmt.Sprintf("%d/12", tag.Zwoelftel), tag.Betrag.String()
			z.Zusatz = anteile(tag.Anteile)
		}
		t.Zeilen = append(t.Zeilen, z)
	}
	for _, x := range e.Zeitraeume {
		name := []string{x.Von.Format("2.1., 15:04"), "bis " + x.Bis.Format("2.1., 15:04")}
		if x.Rest {
			name = []string{"Inlandsanteil", ""}
		}
		t.Zeilen = append(t.Zeilen, pdf.Zeile{Zellen: append(name, "", fmt.Sprintf("%d/12", x.Zwoelftel), x.Betrag.String()), Zusatz: anteile(x.Anteile)})
	}
	t.Zeilen = append(t.Zeilen, pdf.Zeile{Summe: true, Zellen: []string{"Summe", "", "", "", e.Taggeld.String()}})
	if len(route) > 0 {
		t.Fussnote = append(t.Fussnote, "Reiseverlauf: "+strings.Join(route, "; ")+".")
	}
	if stunden {
		t.Fussnote = append(t.Fussnote, "Gerechnet je 24 Stunden ab Reisebeginn.")
	} else if e.Methode != "" {
		t.Fussnote = append(t.Fussnote, "Gerechnet je Kalendertag.")
	}
	if r.Antrag.Naechtigung == rules.Pauschale && e.NachtSatz == 0 { // sonst steht der Satz schon oben
		for _, n := range e.Nachtliste {
			f := fmt.Sprintf("Nächtigungsgeld, Nacht auf %s: %s, %s", wochentag(n.Datum), n.Name, n.Satz)
			if n.Pflichtig > 0 {
				f += ", davon " + n.Pflichtig.String() + " steuerpflichtig"
			}
			t.Fussnote = append(t.Fussnote, f)
		}
	}
	t.Fussnote = append(t.Fussnote, e.Hinweise...)
	return t
}

func anteile(l []rules.Anteil) []string {
	var z []string
	for _, a := range l {
		t := fmt.Sprintf("%s: %d/12 von %s", a.Name, a.Zwoelftel, a.Satz)
		if a.Abzug > 0 {
			t += ", minus " + a.Abzug.String() + " für Essen"
		}
		t += " = " + a.Betrag.String()
		if a.Pflichtig > 0 {
			t += ", davon " + a.Pflichtig.String() + " steuerpflichtig"
		}
		z = append(z, t)
	}
	return z
}

func auswahlName(l []trip.Auswahl, wert string) string {
	i := slices.IndexFunc(l, func(a trip.Auswahl) bool { return a.Wert == wert })
	if i < 0 {
		return wert
	}
	return l[i].Name
}

func belegArt(b trip.Beleg) string {
	i := slices.IndexFunc(trip.Arten, func(k trip.Kategorie) bool { return k.Art == b.Art })
	if i < 0 {
		return string(b.Art)
	}
	return trip.Arten[i].Name
}

// datum schreibt "2027-01-18" als "18.1.2027".
func datum(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return t.Format("2.1.2006")
}
