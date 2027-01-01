// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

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
	enthaelt(t, ausstaendig, salzburg)

	if status, _ := schicke(t, rene, h.URL+salzburg+"/einreichen", url.Values{"version": {"2"}}); status != http.StatusOK {
		t.Fatalf("einreichen: %d", status)
	}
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
		{jetzt, merkmal{"Reise hat schon begonnen", true}},
		{jetzt.Add(time.Minute), merkmal{"Beginnt heute", true}},
		{jetzt.Add(2 * time.Hour), merkmal{"Beginnt morgen", true}},
		{jetzt.AddDate(0, 0, 7), merkmal{"Beginnt in 7 Tagen", true}},
		{jetzt.AddDate(0, 0, 8), merkmal{"Beginnt in 8 Tagen", false}},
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
