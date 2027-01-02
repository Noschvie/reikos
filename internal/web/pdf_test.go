// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// Das PDF gibt es erst nach dem Einreichen, und nur für die reisende Person
// und für Abrechner.
func TestAbrechnungPDF(t *testing.T) {
	h := server(t)
	rene, zweiter, anna := browser(t, h, "reisender"), browser(t, h, "zweiter"), browser(t, h, "abrechner")
	adresse := h.URL + salzburg + "/abrechnung.pdf"
	const knopf = "Abrechnung als PDF"
	if status, _ := lade(t, rene, adresse); status != http.StatusConflict {
		t.Errorf("vor dem Einreichen: %d", status)
	}
	if _, text := lade(t, rene, h.URL+salzburg); strings.Contains(text, knopf) {
		t.Error("Knopf vor dem Einreichen")
	}
	if status, text := schicke(t, rene, h.URL+salzburg+"/einreichen", url.Values{"version": {"2"}}); status != http.StatusOK || !strings.Contains(text, knopf) {
		t.Errorf("einreichen: %d, Knopf fehlt", status)
	}
	if status, _ := lade(t, zweiter, adresse); status != http.StatusNotFound {
		t.Errorf("fremde Reise: %d", status)
	}
	for name, c := range map[string]*http.Client{"reisender": rene, "abrechner": anna} {
		r, err := c.Get(adresse)
		status, text, antwort := hole(t, r, err)
		if status != http.StatusOK || !strings.HasPrefix(text, "%PDF-") || antwort.Header.Get("Content-Type") != "application/pdf" ||
			antwort.Header.Get("Cache-Control") != "no-store" || !strings.Contains(antwort.Header.Get("Content-Disposition"), "Reisekostenabrechnung_R-2026-148.pdf") {
			t.Errorf("%s: %d %v", name, status, antwort.Header)
		}
	}
	nackt := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := nackt.Get(adresse)
	if status, text, _ := hole(t, r, err); status != http.StatusSeeOther || bytes.Contains([]byte(text), []byte("%PDF")) {
		t.Errorf("ohne Anmeldung: %d", status)
	}
}

func TestPDFDokument(t *testing.T) {
	zahlung := rules.Zahlung{TagInland: 3500, Vorsteuer: true}
	for _, methode := range []rules.Methode{rules.Kalendertag, rules.Stunden24} {
		werk, err := rules.NeuOesterreich(methode)
		if err != nil {
			t.Fatal(err)
		}
		if werk, err = werk.Mit(zahlung); err != nil {
			t.Fatal(err)
		}
		s := &Server{Dienst: trip.NeuerDienst(werk, nil)}
		r := trip.Reise{Nummer: "R-1", Stand: trip.Eingereicht, PflichtigAb: "2027-01-19", Inhaber: trip.Benutzer{Name: "Rene"}, Antrag: trip.Antrag{
			Ziel: "Graz", Land: rules.Inland, Von: time.Date(2027, 1, 18, 7, 30, 0, 0, time.UTC), Bis: time.Date(2027, 1, 20, 15, 0, 0, 0, time.UTC),
			Fahrt: rules.Privatauto, Kilometer: 400, Naechtigung: rules.Pauschale, Essen: map[string]rules.Essen{"2027-01-19": {Mittag: true}}},
			Belege: []trip.Beleg{{ID: 1, Art: trip.ArtParken, Name: "Garage", Betrag: 1200, Typ: "image/png"},
				{ID: 2, Art: trip.ArtHotel, Name: "Hotel", Betrag: 10858, Ausland: true, Typ: "image/png", Fremd: &trip.Fremdbetrag{Waehrung: "USD", Betrag: 12000, Kurs: 1105200, KursVom: "2026-12-11"}}},
			Verlauf: []trip.Eintrag{{Nach: trip.Beantragt, Bemerkung: "intern"}, {Nach: trip.Genehmigt, Person: "Anna", Bemerkung: "intern"}}}
		if r.Berechnung, err = s.Dienst.Berechne(r.Antrag); err != nil {
			t.Fatal(err)
		}
		d := s.pdfDokument(t.Context(), trip.Benutzer{}, r, time.Date(2027, 1, 20, 23, 30, 0, 0, time.UTC))
		if d.Warnung == "" || d.Erstellt.Format("2.1. 15:04") != "21.1. 00:30" || len(d.Belege) != 2 || !strings.Contains(d.Belege[1].Angaben, "120,00 USD · 108,58 €") {
			t.Errorf("%s: %q %v", methode, d.Warnung, d.Erstellt)
		}
		var alles strings.Builder
		for _, tab := range d.Tabellen {
			alles.WriteString(strings.Join(tab.Fussnote, "\n"))
			for _, z := range tab.Zeilen {
				if len(z.Zellen) != len(tab.Spalten) {
					t.Errorf("%s, %s: %d Zellen für %d Spalten", methode, tab.Titel, len(z.Zellen), len(tab.Spalten))
				}
				alles.WriteString(strings.Join(append(z.Zellen, z.Zusatz...), "|") + "\n")
			}
		}
		enthaelt(t, alles.String(), "400 km zu 0,50 €", "2 Nächte zu 17,00 €", "Garage", "120,00 USD (1 € = 1,1052 USD, EZB-Kurs vom 11.12.2026)", "Anna", "steuerpflichtig ab 19.1.2027", "|"+r.Erstattung().String(), "|"+r.Berechnung.Taggeld.String())
		for _, geheim := range []string{"intern", "Vorsteuer"} {
			if strings.Contains(alles.String(), geheim) {
				t.Errorf("%s steht im PDF", geheim)
			}
		}
	}
}
