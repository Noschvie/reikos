// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestProjektePflegen(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")

	if status, _ := lade(t, rene, h.URL+"/projekte"); status != http.StatusForbidden {
		t.Errorf("Reisender sieht Projekte: %d", status)
	}
	if status, _ := schicke(t, rene, h.URL+"/projekte", url.Values{"nummer": {"1"}, "name": {"x"}}); status != http.StatusForbidden {
		t.Errorf("Reisender legt an: %d", status)
	}
	if _, text := lade(t, rene, h.URL+"/reisen"); strings.Contains(text, "/projekte") {
		t.Error("Reisender sieht den Menüpunkt")
	}

	status, text := schicke(t, anna, h.URL+"/projekte", url.Values{"nummer": {"3001"}, "name": {"Messe <b>"}})
	if status != http.StatusOK {
		t.Fatalf("Anlegen: %d", status)
	}
	treffer := regexp.MustCompile(`action="(/projekte/\d+)"><input[^>]*aria-label="Name von 3001"[^>]*value="Messe &lt;b&gt;"`).FindStringSubmatch(text)
	if treffer == nil {
		t.Fatal("neues Projekt fehlt in der Liste")
	}
	status, text = schicke(t, anna, h.URL+"/projekte", url.Values{"nummer": {"3001"}, "name": {"Doppelt"}})
	if status != http.StatusUnprocessableEntity {
		t.Errorf("doppelte Nummer: %d", status)
	}
	enthaelt(t, text, "3001 gibt es schon", `value="Doppelt"`)

	f := formular()
	f.Set("projekt", "3001 Messe <b>")
	_, text = schicke(t, rene, h.URL+"/reisen", f)
	enthaelt(t, text, "3001 Messe &lt;b&gt;")

	projekt := h.URL + treffer[1]
	schicke(t, anna, projekt, url.Values{"name": {"Messe Linz"}})
	_, text = lade(t, rene, h.URL+"/reisen/neu")
	enthaelt(t, text, `<option value="">Bitte wählen</option>`, "<option>3001 Messe Linz</option>")

	_, text = schicke(t, anna, projekt+"/sperren", nil)
	enthaelt(t, text, "Gesperrt", "Freigeben")
	if _, text = lade(t, rene, h.URL+"/reisen/neu"); strings.Contains(text, "3001") {
		t.Error("gesperrtes Projekt ist wählbar")
	}
	_, text = lade(t, rene, h.URL+"/reisen/R-2027-003/bearbeiten")
	enthaelt(t, text, "<option selected>3001 Messe &lt;b&gt;</option>")
	f.Set("projekt", "3001 Messe Linz")
	if status, _ = schicke(t, rene, h.URL+"/reisen", f); status != http.StatusUnprocessableEntity {
		t.Errorf("gesperrtes Projekt beantragt: %d", status)
	}
	if status, _ = schicke(t, anna, h.URL+"/projekte/0/sperren", nil); status != http.StatusNotFound {
		t.Errorf("unbekanntes Projekt: %d", status)
	}
	if strings.Contains(text, treffer[1]+"/loeschen") {
		t.Error("Löschen trotz Reise angeboten")
	}
	status, text = schicke(t, anna, projekt+"/loeschen", nil)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("Löschen trotz Reise: %d", status)
	}
	enthaelt(t, text, "lässt sich nur sperren")
	_, text = schicke(t, anna, h.URL+"/projekte", url.Values{"nummer": {"3002"}, "name": {"Irrtum"}})
	weg := regexp.MustCompile(`action="(/projekte/\d+/loeschen)"`).FindStringSubmatch(text)
	if weg == nil {
		t.Fatal("Löschen fehlt")
	}
	if status, text = schicke(t, anna, h.URL+weg[1], nil); status != http.StatusOK || strings.Contains(text, "3002") {
		t.Errorf("nicht gelöscht: %d", status)
	}
}
