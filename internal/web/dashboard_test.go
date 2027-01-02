// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/trip"
)

func TestUebersicht(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")

	_, text := lade(t, anna, h.URL+"/")
	enthaelt(t, text, "<h1>Übersicht</h1>", "R-2027-002", "Partnertreffen", "Test reisender", "Keine Abrechnung wartet")
	// Salzburg ist genehmigt und seit Dezember 2026 vorbei.
	_, ausstaendig, _ := strings.Cut(text, `id="ausstaendig"`)
	enthaelt(t, ausstaendig, salzburg, "Frist 26.1.2027")

	// Nur die beendete, noch nicht eingereichte Reise zeigt die Frist.
	frist := func(soll int) {
		t.Helper()
		if _, text := lade(t, rene, h.URL+"/reisen"); strings.Count(text, "Frist ") != soll || strings.Count(text, "Frist 26.1.2027") != soll {
			t.Errorf("Meine Reisen zeigt die Frist nicht genau %d Mal", soll)
		}
	}
	frist(1)
	if status, _ := schicke(t, rene, h.URL+salzburg+"/einreichen", url.Values{"version": {"2"}}); status != http.StatusOK {
		t.Fatalf("einreichen: %d", status)
	}
	frist(0)
	_, text = lade(t, anna, h.URL+"/uebersicht")
	enthaelt(t, text, "Alle beendeten Reisen sind eingereicht.")
	if strings.Contains(text, "Keine Abrechnung wartet") {
		t.Error("die eingereichte Abrechnung fehlt")
	}

	if status, _ := lade(t, rene, h.URL+"/uebersicht"); status != http.StatusForbidden {
		t.Errorf("als Reisender: %d", status)
	}
	if _, text := lade(t, rene, h.URL+"/"); !strings.Contains(text, "<h1>Meine Reisen</h1>") || strings.Contains(text, "/uebersicht") {
		t.Error("Reisende landen nicht bei ihren Reisen")
	}
}

func TestReisebeginn(t *testing.T) {
	jetzt := time.Date(2027, 1, 20, 23, 0, 0, 0, time.UTC)
	for _, f := range []struct {
		von  time.Time
		soll merkmal
	}{
		{jetzt, merkmal{Text: "Reise hat schon begonnen", Dringend: true}},
		{jetzt.Add(time.Minute), merkmal{Text: "Beginnt heute", Dringend: true}},
		{jetzt.Add(2 * time.Hour), merkmal{Text: "Beginnt morgen", Dringend: true}},
		{jetzt.AddDate(0, 0, 7), merkmal{Text: "Beginnt in 7 Tagen", Dringend: true}},
		{jetzt.AddDate(0, 0, 8), merkmal{Text: "Beginnt in 8 Tagen", Dringend: false}},
	} {
		if ist := reisebeginn(f.von, jetzt); ist != f.soll {
			t.Errorf("%s: %v, erwartet %v", f.von, ist, f.soll)
		}
	}
}

// Gespeicherte Zeitpunkte sind UTC, "gestern" richtet sich nach Wien.
func TestWartezeit(t *testing.T) {
	jetzt := ortszeit(time.Date(2027, 1, 20, 8, 0, 0, 0, time.UTC))
	for soll, seit := range map[string]time.Time{
		"heute":       time.Date(2027, 1, 19, 23, 30, 0, 0, time.UTC),
		"gestern":     time.Date(2027, 1, 19, 22, 30, 0, 0, time.UTC),
		"vor 9 Tagen": time.Date(2027, 1, 11, 12, 0, 0, 0, time.UTC),
	} {
		u := neueUebersicht(trip.Uebersicht{Abrechnungen: []trip.Offen{{Beginn: trip.Beginn{Seit: seit}}}}, jetzt)
		if ist := u.Abrechnungen[0].Wann; ist != soll {
			t.Errorf("%s: %q, erwartet %q", seit, ist, soll)
		}
	}
}

// Sechs Wochen nach dem Ende der Reise, unabhängig von der Uhrzeit.
func TestEinreichfrist(t *testing.T) {
	r := trip.Reise{Antrag: trip.Antrag{Bis: time.Date(2026, 12, 15, 18, 20, 0, 0, time.UTC)}}
	for _, f := range []struct {
		monat time.Month
		tag   int
		soll  merkmal
	}{
		{1, 18, merkmal{Text: "Frist 26.1.2027"}},
		{1, 19, merkmal{Text: "Frist 26.1.2027, noch 7 Tage", Dringend: true}},
		{1, 25, merkmal{Text: "Frist 26.1.2027, noch 1 Tag", Dringend: true}},
		{1, 26, merkmal{Text: "Frist 26.1.2027, endet heute", Dringend: true}},
		{1, 27, merkmal{Text: "Frist 26.1.2027, seit 1 Tag abgelaufen", Abgelaufen: true}},
		{2, 5, merkmal{Text: "Frist 26.1.2027, seit 10 Tagen abgelaufen", Abgelaufen: true}},
	} {
		jetzt := time.Date(2027, f.monat, f.tag, 23, 59, 0, 0, time.UTC)
		if ist := einreichfrist(r.Einreichfrist(), jetzt); ist != f.soll {
			t.Errorf("%s: %v, erwartet %v", jetzt, ist, f.soll)
		}
	}
}
