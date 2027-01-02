// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"net/http"
	"net/url"
	"testing"
)

// Ohne Kursquelle muss der Kurs von Hand kommen.
func TestBelegInFremderWaehrung(t *testing.T) {
	h := server(t)
	rene := browser(t, h, "reisender")
	beleg := h.URL + "/reisen/R-2026-148/belege/1"
	f := url.Values{"art": {"hotel"}, "datum": {"2026-12-14"}, "waehrung": {"USD"}, "betrag": {"1.200,00"}, "satz": {"100"}, "ust": {""}}
	status, text := schicke(t, rene, beleg, f)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("ohne Kurs: %d", status)
	}
	// Die Eingabe bleibt stehen.
	enthaelt(t, text, "Für USD ist gerade kein Kurs abrufbar", `<option value="USD" selected>`, `value="1.200,00"`)

	f.Set("kurs", "1.085")
	if status, text = schicke(t, rene, beleg, f); status != http.StatusUnprocessableEntity {
		t.Errorf("mehrdeutiger Kurs: %d", status)
	}
	enthaelt(t, text, "Bitte den Kurs mit Komma schreiben", `value="1.085"`)

	f.Set("kurs", "1,0990")
	if status, text = schicke(t, rene, beleg, f); status != http.StatusOK {
		t.Errorf("mit Kurs: %d", status)
	}
	enthaelt(t, text, "<b>1.091,90 €</b> für 1.200,00 USD (1 € = 1,0990 USD, Kurs von Hand eingetragen)", `<option value="USD" selected>`, `value="1.200,00"`, `value="1,0990"`)
}
