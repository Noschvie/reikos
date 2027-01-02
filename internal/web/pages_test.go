// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// salzburg ist eine genehmigte Beispielreise mit zwei Belegen.
const salzburg = "/reisen/R-2026-148"

// schicke sendet ein Formular ab und liefert Status und Text.
func schicke(t *testing.T, c *http.Client, adresse string, f url.Values) (int, string) {
	t.Helper()
	r, err := c.PostForm(adresse, f)
	status, text, _ := hole(t, r, err)
	return status, text
}

func lade(t *testing.T, c *http.Client, adresse string) (int, string) {
	t.Helper()
	r, err := c.Get(adresse)
	status, text, _ := hole(t, r, err)
	return status, text
}

func entscheidung(schritt, version, bemerkung string) url.Values {
	return url.Values{"schritt": {schritt}, "version": {version}, "bemerkung": {bemerkung}}
}

// antwort ist ein Prüfer, der immer dasselbe antwortet.
type antwort struct {
	p   auth.Person
	err error
}

func (a antwort) Pruefe(context.Context, string, string) (auth.Person, error) {
	return a.p, a.err
}

// leer ist ein Speicher für Anmeldungen, der nichts behält.
type leer struct{ auth.Speicher }

func (leer) BenutzerSpeichern(_ context.Context, p auth.Person) (trip.Benutzer, error) {
	return trip.Benutzer{ID: 1, Name: p.Name, Rolle: p.Rolle}, nil
}
func (leer) SitzungAnlegen(context.Context, [32]byte, int64, time.Time, time.Time) error { return nil }
func (leer) SitzungLoeschen(context.Context, [32]byte) error                             { return nil }

func ruf(h http.Handler, art, pfad string, f url.Values) *httptest.ResponseRecorder {
	q := httptest.NewRequest(art, pfad, strings.NewReader(f.Encode()))
	q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, q)
	return w
}

func TestAnmeldungAntworten(t *testing.T) {
	daten := url.Values{"benutzername": {`<i>rene"`}, "passwort": {"geheim123"}}
	handler := func(a antwort, sicher bool) http.Handler {
		return (&Server{Anmeldung: auth.NeuerDienst(a, leer{}), SichereCookies: sicher}).Handler()
	}
	for _, f := range []struct {
		err    error
		status int
		text   string
	}{
		{auth.ErrFalsch, http.StatusUnauthorized, "Benutzername oder Passwort ist falsch."},
		{auth.ErrKeinZugang, http.StatusForbidden, "nicht freigeschaltet"},
		{errors.New("geheime Einzelheit"), http.StatusServiceUnavailable, "gerade nicht möglich"},
	} {
		w := ruf(handler(antwort{err: f.err}, false), "POST", "/anmelden", daten)
		if w.Code != f.status || len(w.Result().Cookies()) > 0 {
			t.Errorf("%v: %d, Cookies %v", f.err, w.Code, w.Result().Cookies())
		}
		text := w.Body.String()
		enthaelt(t, text, f.text, "&lt;i&gt;rene")
		for _, s := range []string{"geheim123", "geheime Einzelheit", "<i>rene"} {
			if strings.Contains(text, s) {
				t.Errorf("%v: %q steht in der Antwort", f.err, s)
			}
		}
	}

	h := handler(antwort{err: auth.ErrFalsch}, false)
	for range 10 {
		ruf(h, "POST", "/anmelden", daten)
	}
	if w := ruf(h, "POST", "/anmelden", daten); w.Code != http.StatusTooManyRequests {
		t.Errorf("elfter Versuch: %d", w.Code)
	}

	for _, sicher := range []bool{false, true} {
		for rolle, ziel := range map[trip.Rolle]string{trip.Reisender: "/reisen", trip.Abrechner: "/uebersicht"} {
			h := handler(antwort{p: auth.Person{Anbieter: "test", Kennung: "1", Name: "x", Rolle: rolle}}, sicher)
			w := ruf(h, "POST", "/anmelden", daten)
			if w.Code != http.StatusSeeOther || w.Header().Get("Location") != ziel || len(w.Result().Cookies()) != 1 {
				t.Fatalf("%s: %d nach %s", rolle, w.Code, w.Header().Get("Location"))
			}
			c := w.Result().Cookies()[0]
			if !c.HttpOnly || c.Secure != sicher || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 12*60*60 || len(c.Value) < 40 {
				t.Errorf("Cookie mit HTTPS=%v: %+v", sicher, c)
			}
			w = ruf(h, "POST", "/abmelden", nil)
			if c := w.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 || c[0].Value != "" {
				t.Errorf("Abmelden löscht das Cookie nicht: %v", c)
			}
		}
	}
}

func TestGesund(t *testing.T) {
	var stoerung error
	h := (&Server{Gesund: func(context.Context) error { return stoerung }}).Handler()
	if w := ruf(h, "GET", "/gesund", nil); w.Code != http.StatusOK {
		t.Errorf("gesund: %d", w.Code)
	}
	stoerung = errors.New("Verbindung zu 10.0.0.5 fehlgeschlagen")
	if w := ruf(h, "GET", "/gesund", nil); w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "10.0.0.5") {
		t.Errorf("gestört: %d %s", w.Code, w.Body)
	}
}

// Kein Formular darf sich von einer fremden Seite aus absenden lassen.
func TestFremdeSeiteKannNichtsAusloesen(t *testing.T) {
	h := server(t)
	c := browser(t, h, "reisender")
	_, vorher := lade(t, c, h.URL+salzburg)
	for _, p := range []string{"/anmelden", "/abmelden", "/reisen", "/reisen/vorschau", salzburg + "/einreichen", salzburg + "/entscheidung",
		salzburg + "/belege", salzburg + "/belege/1", salzburg + "/belege/1/loeschen", salzburg + "/beispielbeleg"} {
		for name, kopf := range map[string][2]string{"neuer Browser": {"Sec-Fetch-Site", "cross-site"}, "älterer Browser": {"Origin", "https://boese.example"}} {
			q, _ := http.NewRequest("POST", h.URL+p, strings.NewReader("version=2"))
			q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			q.Header.Set(kopf[0], kopf[1])
			r, err := c.Do(q)
			if status, _, _ := hole(t, r, err); status != http.StatusForbidden {
				t.Errorf("%s, %s: %d", p, name, status)
			}
		}
	}
	if _, nachher := lade(t, c, h.URL+salzburg); nachher != vorher {
		t.Error("die Reise hat sich verändert")
	}
}

// Fremde Reisen sind auch für schreibende Zugriffe unsichtbar, und wer sie
// sehen darf, darf deshalb noch nichts daran ändern.
func TestFremdeReiseAendern(t *testing.T) {
	h := server(t)
	rene := browser(t, h, "reisender")
	_, vorher := lade(t, rene, h.URL+salzburg)
	beleg := url.Values{"art": {"taxi"}, "betrag": {"1,00"}, "satz": {"100"}, "datum": {"2027-01-18"}}
	for wer, soll := range map[string]int{"zweiter": http.StatusNotFound, "abrechner": http.StatusForbidden} {
		c := browser(t, h, wer)
		for p, f := range map[string]url.Values{"/einreichen": {"version": {"2"}}, "/belege/1": beleg, "/belege/1/loeschen": nil, "/beispielbeleg": nil} {
			if status, _ := schicke(t, c, h.URL+salzburg+p, f); status != soll {
				t.Errorf("%s als %s: %d, erwartet %d", p, wer, status, soll)
			}
		}
		typ, koerper := belegformular(t, []byte("\x89PNG\r\n\x1a\n"), "1,00")
		r, err := c.Post(h.URL+salzburg+"/belege", typ, koerper)
		if status, _, _ := hole(t, r, err); status != soll {
			t.Errorf("Beleg hochladen als %s: %d, erwartet %d", wer, status, soll)
		}
	}
	if _, nachher := lade(t, rene, h.URL+salzburg); nachher != vorher {
		t.Error("die Reise hat sich verändert")
	}
}

// Jede Person sieht in jedem Stand nur die Schaltflächen, die auch wirken.
func TestSchaltflaechen(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")
	const nr = "/reisen/R-2027-003"
	if status, text := schicke(t, rene, h.URL+"/reisen", formular()); status != http.StatusOK || !strings.Contains(text, "R-2027-003") {
		t.Fatalf("Antrag: %d", status)
	}
	alle := []string{"Abrechnung einreichen", "Beleg hinzufügen", `value="genehmigen"`, `value="ablehnen"`, `value="abschliessen"`, `value="zurueckgeben"`,
		"Antrag ändern", "/zurueckziehen", "/stornieren", `value="wiederoeffnen"`}
	zeigt := func(stand string, c *http.Client, wer string, soll ...string) {
		t.Helper()
		_, text := lade(t, c, h.URL+nr)
		enthaelt(t, text, stand)
		for _, s := range alle {
			erwartet := false
			for _, x := range soll {
				erwartet = erwartet || x == s
			}
			if strings.Contains(text, s) != erwartet {
				t.Errorf("%s, %s: %q sichtbar=%v", stand, wer, s, !erwartet)
			}
		}
	}
	entscheide := func(schritt, version, bemerkung string) {
		t.Helper()
		if status, _ := schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung(schritt, version, bemerkung)); status != http.StatusOK {
			t.Fatalf("%s: %d", schritt, status)
		}
	}
	zeigt("Wartet auf Genehmigung", rene, "Reisender", alle[6], alle[7])
	zeigt("Wartet auf Genehmigung", anna, "Abrechner", alle[2], alle[3])
	entscheide("genehmigen", "1", "")
	zeigt("Genehmigt", rene, "Reisender", alle[0], alle[1], alle[8])
	zeigt("Genehmigt", anna, "Abrechner")
	if status, _ := schicke(t, rene, h.URL+nr+"/einreichen", url.Values{"version": {"2"}}); status != http.StatusOK {
		t.Fatalf("einreichen: %d", status)
	}
	zeigt("In Prüfung", rene, "Reisender")
	zeigt("In Prüfung", anna, "Abrechner", alle[4], alle[5])
	entscheide("abschliessen", "3", "")
	zeigt("Geprüft", rene, "Reisender")
	zeigt("Geprüft", anna, "Abrechner", alle[9])
}

// Eingaben erscheinen überall als Text, nie als HTML.
func TestEingabenWerdenMaskiert(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")
	const boese = `"><script>alert(1)</script>`
	f := formular()
	for k, v := range map[string]string{"ziel": boese, "zweck": boese, "adresse": boese, "land": "DE",
		"ausreise_tag": "2027-01-18", "ausreise_zeit": "10:20", "einreise_tag": "2027-01-20", "einreise_zeit": "12:15",
		"weiter_ort": boese, "weiter_land": "CH", "weiter_tag": "2027-01-19", "weiter_zeit": "13:00"} {
		f.Set(k, v)
	}
	var seiten []string
	_, text := schicke(t, rene, h.URL+"/reisen/vorschau", f)
	seiten = append(seiten, text)
	_, text = schicke(t, rene, h.URL+"/reisen", f)
	seiten = append(seiten, text)
	const nr = "/reisen/R-2027-003"
	_, text = schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung("genehmigen", "1", boese))
	seiten = append(seiten, text)
	_, text = schicke(t, rene, h.URL+salzburg+"/belege/1", url.Values{"art": {"bahn"}, "bezeichnung": {boese}, "betrag": {"84,20"}, "satz": {"100"}, "datum": {"2027-01-18"}})
	seiten = append(seiten, text)
	_, text = schicke(t, rene, h.URL+salzburg+"/belege/1", url.Values{"art": {"bahn"}, "bezeichnung": {boese}, "betrag": {boese}, "satz": {"100"}, "datum": {"2027-01-18"}})
	seiten = append(seiten, text)
	for _, p := range []string{"/reisen", nr} {
		_, text = lade(t, rene, h.URL+p)
		seiten = append(seiten, text)
	}
	_, text = lade(t, anna, h.URL+"/pruefung")
	seiten = append(seiten, text)
	for i, s := range seiten {
		if strings.Contains(s, "<script>alert") {
			t.Errorf("Seite %d enthält das Skript", i)
		}
		enthaelt(t, s, "&lt;script&gt;alert(1)")
	}
}

// Unbrauchbare Anfragen sind Fehler der Anfrage, nie des Servers.
func TestUnbrauchbareAnfragen(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")

	for _, p := range []string{"/reisen/%00", "/reisen/%ff", "/reisen/" + strings.Repeat("9", 5000), "/gibtsnicht",
		salzburg + "/belege/0/datei", salzburg + "/belege/-1/datei", salzburg + "/belege/abc/datei", salzburg + "/belege/99999999999999999999/datei"} {
		if status, _ := lade(t, rene, h.URL+p); status != http.StatusNotFound {
			t.Errorf("%.40s: %d", p, status)
		}
	}
	if status, _ := lade(t, rene, h.URL+salzburg+"?beleg=abc"); status != http.StatusOK {
		t.Errorf("unbekannter Beleg in der Adresse: %d", status)
	}

	for name, f := range map[string][2]string{
		"31. Februar":      {"bis_tag", "2027-02-31"},
		"25 Uhr":           {"bis_zeit", "25:00"},
		"Tag fehlt":        {"von_tag", ""},
		"deutsches Datum":  {"von_tag", "18.1.2027"},
		"Jahr 2024":        {"von_tag", "2024-12-31"},
		"Nullzeichen":      {"zweck", "a\x00b"},
		"ungültiges UTF-8": {"zweck", "a\xffb"},
		"Fahrt unbekannt":  {"fahrt", "ufo"},
	} {
		x := formular()
		x.Set(f[0], f[1])
		if status, text := schicke(t, rene, h.URL+"/reisen", x); status != http.StatusUnprocessableEntity || !strings.Contains(text, "Noch nicht gesendet.") {
			t.Errorf("%s: %d", name, status)
		}
	}
	for name, km := range map[string]string{"leer": "", "Komma": "12,5", "negativ": "-5", "zu viele": "5001", "riesig": "99999999999999999999"} {
		x := formular()
		x.Set("fahrt", "auto")
		x.Set("kilometer", km)
		if status, _ := schicke(t, rene, h.URL+"/reisen", x); status != http.StatusUnprocessableEntity {
			t.Errorf("Kilometer %s: %d", name, status)
		}
	}
	x := formular()
	x.Set("zweck", strings.Repeat("x", 70<<10))
	if status, _ := schicke(t, rene, h.URL+"/reisen", x); status != http.StatusBadRequest {
		t.Errorf("Formular mit 70 KB: %d", status)
	}

	for name, f := range map[string]url.Values{
		"ohne Steuersatz": {"art": {"taxi"}, "betrag": {"1,00"}, "datum": {"2027-01-18"}},
		"ohne Art":        {"betrag": {"1,00"}, "satz": {"100"}, "datum": {"2027-01-18"}},
		"Nullzeichen":     {"art": {"taxi"}, "betrag": {"1,00"}, "satz": {"100"}, "datum": {"2027-01-18"}, "bezeichnung": {"a\x00"}},
		"null Euro":       {"art": {"taxi"}, "betrag": {"0,00"}, "satz": {"100"}, "datum": {"2027-01-18"}},
	} {
		if status, text := schicke(t, rene, h.URL+salzburg+"/belege/1", f); status != http.StatusUnprocessableEntity || !strings.Contains(text, "Nicht gespeichert.") {
			t.Errorf("Beleg %s: %d", name, status)
		}
	}

	const offen = "/reisen/R-2027-002/entscheidung"
	for _, v := range []string{"", "x", "0", "2"} {
		if status, _ := schicke(t, anna, h.URL+offen, entscheidung("genehmigen", v, "")); status != http.StatusConflict {
			t.Errorf("Genehmigen mit Version %q: %d", v, status)
		}
	}
	if status, _ := schicke(t, anna, h.URL+offen, entscheidung("genehmigen", "1", "a\x00")); status != http.StatusUnprocessableEntity {
		t.Errorf("Bemerkung mit Nullzeichen: %d", status)
	}
	if status, _ := schicke(t, anna, h.URL+offen, entscheidung("bezahlen", "1", "")); status != http.StatusNotFound {
		t.Errorf("unbekannter Schritt: %d", status)
	}
}

// Ein Beleg kommt Byte für Byte zurück und darf keine Skripte ausführen.
func TestBelegdateiUnveraendert(t *testing.T) {
	h := server(t)
	c := browser(t, h, "reisender")
	for typ, datei := range map[string][]byte{
		"application/pdf": []byte("%PDF-1.7\n<script>\x00\xff"),
		"image/jpeg":      append([]byte("\xff\xd8\xff\xe0"), bytes.Repeat([]byte{0, 13, 10, 255}, 50000)...),
	} {
		form, koerper := belegformular(t, datei, "1,00")
		r, err := c.Post(h.URL+salzburg+"/belege", form, koerper)
		_, _, a := hole(t, r, err)
		id := a.Request.URL.Query().Get("beleg")
		r, err = c.Get(h.URL + salzburg + "/belege/" + id + "/datei")
		_, text, a := hole(t, r, err)
		if text != string(datei) {
			t.Errorf("%s: %d Bytes statt %d", typ, len(text), len(datei))
		}
		k := a.Header
		if k.Get("Content-Type") != typ || k.Get("X-Content-Type-Options") != "nosniff" || k.Get("Cache-Control") != "no-store" || !strings.Contains(k.Get("Content-Security-Policy"), "frame-ancestors 'self'") {
			t.Errorf("%s: Kopfzeilen %v", typ, k)
		}
	}
}

func TestKopfzeilen(t *testing.T) {
	h := (&Server{}).Handler()
	for pfad, speichern := range map[string]string{"/anmelden": "no-store", "/static/style.css": ""} {
		k := ruf(h, "GET", pfad, nil).Header()
		if k.Get("Cache-Control") != speichern || k.Get("X-Content-Type-Options") != "nosniff" || k.Get("Referrer-Policy") != "same-origin" {
			t.Errorf("%s: %v", pfad, k)
		}
		for _, s := range []string{"default-src 'self'", "frame-ancestors 'none'", "form-action 'self'"} {
			if !strings.Contains(k.Get("Content-Security-Policy"), s) {
				t.Errorf("%s: %s fehlt", pfad, s)
			}
		}
	}
}

func TestAnzeigeOesterreichisch(t *testing.T) {
	zeitpunkt := hilfen["zeitpunkt"].(func(time.Time) string)
	for soll, ist := range map[string]string{
		// Gespeichert wird UTC, angezeigt Wiener Zeit.
		"18.1.2027, 13:05": zeitpunkt(time.Date(2027, 1, 18, 12, 5, 0, 0, time.UTC)),
		"1.7.2027, 00:30":  zeitpunkt(time.Date(2027, 6, 30, 22, 30, 0, 0, time.UTC)),
		"28.3.2027, 03:00": zeitpunkt(time.Date(2027, 3, 28, 1, 0, 0, 0, time.UTC)),
		"Fr, 1.1.":         wochentag("2027-01-01"),
		"Di, 29.2.":        wochentag("2028-02-29"),
		"So, 31.10.":       wochentag("2027-10-31"),
		"00:00":            minuten(0),
		"07:05":            minuten(425),
		"24:00":            minuten(1440),
		"1 Nacht":          anzahl(1, "Nacht", "Nächte"),
		"0 Nächte":         anzahl(0, "Nacht", "Nächte"),
		"RR":               kuerzel("Rene Reisender"),
		"ÖH":               kuerzel("  özlem van der huber "),
		"A":                kuerzel("anna"),
		"":                 kuerzel(" "),
	} {
		if ist != soll {
			t.Errorf("%q, erwartet %q", ist, soll)
		}
	}
}

func TestPlanFarben(t *testing.T) {
	tag := func(laender ...string) rules.Tag {
		var x rules.Tag
		for _, l := range laender {
			x.Teile = append(x.Teile, rules.Teil{Land: l})
		}
		return x
	}
	p := plan(rules.Ergebnis{Tage: []rules.Tag{tag("AT", "DE"), tag("DE", "CH", "FR"), tag("IT", "AT"), {VonMin: 480, BisMin: 1200}}})
	var ist []string
	for _, x := range p {
		for _, s := range x.Stuecke {
			ist = append(ist, s.Farbe)
		}
	}
	// Dasselbe Land behält seine Farbe, das vierte fängt wieder vorne an.
	if s := strings.Join(ist, " "); s != "land0 land1 land1 land2 land3 land1 land0 land0" {
		t.Error(s)
	}
	if !p[0].Ausland || !p[2].Ausland || p[3].Ausland {
		t.Error("Auslandstage falsch erkannt")
	}
}
