// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// Der Ablauf aus der README, Abschnitt "Private Tage testen".
func TestPrivateTage(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")
	f := formular()
	f.Set("bis_tag", "2027-01-24")
	f.Set("bis_zeit", "15:00")
	f.Del("mittag")
	_, text := schicke(t, rene, h.URL+"/reisen/vorschau", f)
	enthaelt(t, text, "210,00 €", "102,00 €", `name="privat" value="2027-01-23">Privat<`)
	f["privat"] = []string{"2027-01-23"}
	_, text = schicke(t, rene, h.URL+"/reisen/vorschau", f)
	enthaelt(t, text, "180,00 €", "85,00 €", "davon 1 privat, 5 Nächte dienstlich", `value="2027-01-23" checked>Privater Tag`)
	if strings.Contains(text, `id="mittag-2027-01-23"`) {
		t.Error("Essen am privaten Tag lässt sich anhaken")
	}

	alle := formular()
	alle["privat"] = []string{"2027-01-18", "2027-01-19", "2027-01-20"}
	status, text := schicke(t, rene, h.URL+"/reisen", alle)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("nur private Tage: %d", status)
	}
	// Der Tagesplan muss bleiben, sonst lässt sich der Haken nicht entfernen.
	enthaelt(t, text, "Mindestens ein Tag der Reise muss dienstlich sein.", "nur private Tage", `id="privat-2027-01-19"`)

	f["privat"] = []string{"2027-01-21", "2027-01-22", "2027-01-23"}
	schicke(t, rene, h.URL+"/reisen", f)
	const nr = "/reisen/R-2027-003"
	_, text = lade(t, anna, h.URL+nr)
	enthaelt(t, text, "120,00 €", "51,00 €", "privater Tag, kein Taggeld", "Private Tage: 21.1.2027, 22.1.2027, 23.1.2027")
	schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung("genehmigen", "1", ""))
	_, text = lade(t, rene, h.URL+nr+"/bearbeiten")
	enthaelt(t, text, `value="2027-01-22" checked>Privater Tag`)
	f["privat"] = []string{"2027-01-22", "2027-01-23"}
	f.Set("version", "2")
	_, text = schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	enthaelt(t, text, "Private Tage: 21.1.2027, 22.1.2027, 23.1.2027 → 22.1.2027, 23.1.2027", "Mit privaten Tagen:")
}

func TestPrivateTageImPDF(t *testing.T) {
	for _, methode := range []rules.Methode{rules.Kalendertag, rules.Stunden24} {
		werk, err := rules.NeuOesterreich(methode)
		if err != nil {
			t.Fatal(err)
		}
		a := trip.Antrag{Land: rules.Inland, Von: time.Date(2027, 1, 18, 7, 30, 0, 0, time.UTC), Bis: time.Date(2027, 1, 20, 15, 0, 0, 0, time.UTC),
			Fahrt: rules.Bahn, Naechtigung: rules.Hotel, Privat: map[string]bool{"2027-01-19": true}}
		e, err := trip.NeuerDienst(werk, nil).Berechne(a)
		if err != nil {
			t.Fatal(err)
		}
		z := pdfTaggeld(trip.Reise{Antrag: a, Berechnung: e}, nil).Zeilen
		if got := strings.Join(z[1].Zellen, "|"); got != "Di, 19.1.|00:00 bis 24:00|privater Tag||" {
			t.Errorf("%s: %s", methode, got)
		}
	}
}
