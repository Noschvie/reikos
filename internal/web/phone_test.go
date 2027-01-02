// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var png = []byte("\x89PNG\r\n\x1a\nrest")

// fotoformular sendet wie die Seite am Handy: Das zweite Feld bleibt leer.
func fotoformular(t *testing.T, c *http.Client, adresse string, datei []byte) (int, string) {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.CreateFormFile("datei", "")
	f, err := m.CreateFormFile("datei", "foto.jpg")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(datei)
	m.Close()
	r, err := c.Post(adresse, m.FormDataContentType(), &b)
	status, text, _ := hole(t, r, err)
	return status, text
}

func TestFotoVomHandy(t *testing.T) {
	h := server(t)
	pc := browser(t, h, "reisender")
	handy := &http.Client{} // ohne Cookies, also nicht angemeldet
	reise := h.URL + "/reisen/R-2026-148"
	_, text := schicke(t, pc, reise+"/handy", nil)
	link := regexp.MustCompile(regexp.QuoteMeta(h.URL) + `/handy/[A-Z2-7]{26}`).FindString(text)
	if link == "" {
		t.Fatal("kein Link")
	}
	enthaelt(t, text, "<svg", "Noch nichts")

	status, text := lade(t, handy, link)
	enthaelt(t, text, "R-2026-148", `capture="environment"`)
	if status != http.StatusOK || strings.Contains(text, "Salzburg") || strings.Contains(text, "Test reisender") {
		t.Errorf("Seite am Handy: %d, verrät zu viel: %s", status, text)
	}
	if status, text = fotoformular(t, handy, link, []byte("kein Bild")); status != http.StatusUnprocessableEntity {
		t.Errorf("Text statt Bild: %d", status)
	}
	enthaelt(t, text, "Bitte ein Foto")
	if status, _ = fotoformular(t, handy, link, append(png, make([]byte, maxDatei+(64<<10))...)); status != http.StatusRequestEntityTooLarge {
		t.Errorf("zu groß: %d", status)
	}
	if _, text = fotoformular(t, handy, link, png); !strings.Contains(text, "Angekommen.") {
		t.Error("nicht bestätigt")
	}

	_, text = lade(t, pc, reise+"/fotos")
	foto := regexp.MustCompile(`beleg=foto-(\d+)`).FindStringSubmatch(text)
	if foto == nil {
		t.Fatalf("Foto fehlt am PC: %s", text)
	}
	_, text = lade(t, pc, reise+"?beleg=foto-"+foto[1])
	enthaelt(t, text, "1 Datei vom Handy ohne Angaben", "Angaben zum Foto", "/fotos/"+foto[1]+"/datei")
	angaben := url.Values{"art": {"taxi"}, "datum": {"2026-12-14"}, "betrag": {"abc"}, "satz": {"100"}}
	status, text = schicke(t, pc, reise+"/fotos/"+foto[1], angaben)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("falscher Betrag: %d", status)
	}
	enthaelt(t, text, `value="abc"`, "Angaben zum Foto")
	angaben.Set("betrag", "18,40")
	_, text = schicke(t, pc, reise+"/fotos/"+foto[1], angaben)
	enthaelt(t, text, "Angaben zum Beleg", "18,40 €")
	if strings.Contains(text, "ohne Angaben") {
		t.Error("Foto wartet noch")
	}

	// Ein vorhandenes PDF geht denselben Weg.
	fotoformular(t, handy, link, []byte("%PDF-1.7\n"))
	_, text = lade(t, pc, reise+"/fotos")
	if foto = regexp.MustCompile(`beleg=foto-(\d+)`).FindStringSubmatch(text); foto == nil {
		t.Fatalf("PDF fehlt am PC: %s", text)
	}
	_, text = lade(t, pc, reise+"?beleg=foto-"+foto[1])
	enthaelt(t, text, "Angaben zum PDF", "<iframe")
	_, text = schicke(t, pc, reise+"/fotos/"+foto[1], angaben)
	enthaelt(t, text, "Angaben zum Beleg", "<iframe")

	_, _ = schicke(t, pc, reise+"/handy/beenden", nil)
	if status, text = fotoformular(t, handy, link, png); status != http.StatusGone {
		t.Errorf("nach dem Beenden: %d", status)
	}
	enthaelt(t, text, "gilt nicht mehr")
}

// Der Schlüssel aus dem QR-Code ist keine Anmeldung, und ohne Anmeldung oder
// für andere gibt es keinen.
func TestHandyOhneRechte(t *testing.T) {
	h := server(t)
	pc := browser(t, h, "reisender")
	reise := h.URL + "/reisen/R-2026-148"
	schicke(t, pc, reise+"/handy", nil)
	for name, c := range map[string]*http.Client{"zweiter": browser(t, h, "zweiter"), "abrechner": browser(t, h, "abrechner")} {
		soll := map[string]int{"zweiter": http.StatusNotFound, "abrechner": http.StatusForbidden}[name]
		for _, pfad := range []string{"/handy", "/handy/beenden", "/fotos/1", "/fotos/1/loeschen"} {
			f := url.Values{"art": {"taxi"}, "datum": {"2026-12-14"}, "betrag": {"1"}, "satz": {"100"}}
			if status, _ := schicke(t, c, reise+pfad, f); status != soll {
				t.Errorf("%s %s: %d", name, pfad, status)
			}
		}
		for _, pfad := range []string{"/fotos", "/fotos/1/datei"} {
			if status, _ := lade(t, c, reise+pfad); status != soll {
				t.Errorf("%s %s: %d", name, pfad, status)
			}
		}
	}
	ohne := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, pfad := range []string{"/fotos", "/fotos/1/datei"} {
		if status, _ := lade(t, ohne, reise+pfad); status != http.StatusSeeOther {
			t.Errorf("ohne Anmeldung %s: %d", pfad, status)
		}
	}
	if status, _ := lade(t, ohne, h.URL+"/handy/erfunden"); status != http.StatusGone {
		t.Errorf("erfundener Schlüssel: %d", status)
	}
}

func TestBasis(t *testing.T) {
	for _, f := range []struct {
		basis, host string
		https       bool
		soll        string
		lokal       bool
	}{
		{"", "192.168.1.5:8080", false, "http://192.168.1.5:8080", false},
		{"http://localhost:8080", "schrattenberg:8080", false, "http://schrattenberg:8080", false}, // Vorgabe aus compose.yml
		{"https://reisen.example.com", "intern:8080", true, "https://reisen.example.com", false},
		{"", "reisen.example.com", true, "https://reisen.example.com", false},
		{"", "localhost:8080", false, "http://localhost:8080", true},
		{"", "[::1]:8080", false, "http://[::1]:8080", true},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Host = f.host
		if a, lokal := (&Server{Basis: f.basis, SichereCookies: f.https}).basis(r); a != f.soll || lokal != f.lokal {
			t.Errorf("%+v: %s %v", f, a, lokal)
		}
	}
}
