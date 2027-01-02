// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// TestAuswertungAnsicht klickt sich vom Jahr über Projekt und Person zum Monat.
func TestAuswertungAnsicht(t *testing.T) {
	h := server(t)
	browser(t, h, "reisender") // legt die Beispiele an
	anna := browser(t, h, "abrechner")
	_, text := lade(t, anna, h.URL+"/projekte")
	projekt := regexp.MustCompile(`action="(/projekte/\d+)"><input[^>]*aria-label="Name von 2041"`).FindStringSubmatch(text)
	if projekt == nil {
		t.Fatal("Beispielprojekt fehlt")
	}
	schicke(t, anna, h.URL+projekt[1], url.Values{"name": {"Portal <neu>"}})

	folge := func(linktext string) {
		t.Helper()
		m := regexp.MustCompile(`href="([^"]+)">` + regexp.QuoteMeta(linktext) + `</a>`).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("Link %q fehlt", linktext)
		}
		var status int
		if status, text = lade(t, anna, h.URL+html.UnescapeString(m[1])); status != http.StatusOK {
			t.Fatalf("%s: %d", m[1], status)
		}
	}
	_, text = lade(t, anna, h.URL+"/auswertung?monat=2026-12")
	enthaelt(t, text, "Auswertung Dezember 2026", "Je Projekt", "Je Person", "2041 Kundenportal") // Name vom Antrag steht bei der Reise
	if strings.Contains(text, "Je Monat") {
		t.Error("Je Monat in der Monatsansicht")
	}
	folge("Ganzes Jahr 2026")
	enthaelt(t, text, "Auswertung 2026", "Je Monat", "R-2026-146")
	folge("2041 Portal &lt;neu&gt;")
	enthaelt(t, text, "Nur Projekt <b>2041 Portal &lt;neu&gt;</b>", "Auswertung 2026", "Je Person")
	if strings.Contains(text, "Je Projekt") {
		t.Error("Je Projekt trotz Auswahl eines Projekts")
	}
	folge("Test reisender")
	enthaelt(t, text, "Nur Projekt", "Nur Reisen von <b>Test reisender</b>")
	folge("Dezember 2026")
	enthaelt(t, text, "Auswertung Dezember 2026", "Nur Projekt", "Nur Reisen von", "R-2026-146")
	folge("Nächster Monat")
	enthaelt(t, text, "Auswertung Jänner 2027", "Nur Projekt", "keine geprüfte Reise zu dieser Auswahl")
	folge("Alle Projekte")
	if strings.Contains(text, "Nur Projekt") {
		t.Error("Auswahl nicht aufgehoben")
	}
	enthaelt(t, text, "Nur Reisen von")

	for _, q := range []string{"projekt=9999", "person=9999", "person=x"} {
		if status, _ := lade(t, anna, h.URL+"/auswertung?"+q); status != http.StatusNotFound {
			t.Errorf("%s: %d", q, status)
		}
	}
}
