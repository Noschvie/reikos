// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/pdf"
	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/sample"
	"github.com/Noschvie/reikos/internal/trip"
)

// pruefer kennt zwei Personen mit demselben Passwort.
type pruefer struct{}

func (pruefer) Pruefe(_ context.Context, name, passwort string) (auth.Person, error) {
	rolle := map[string]trip.Rolle{"reisender": trip.Reisender, "zweiter": trip.Reisender, "abrechner": trip.Abrechner}[name]
	switch {
	case name == "kaputt":
		return auth.Person{}, errors.New("Verzeichnis antwortet nicht")
	case rolle == "" || passwort != "geheim123":
		return auth.Person{}, auth.ErrFalsch
	}
	return auth.Person{Anbieter: "test", Kennung: name, Name: "Test " + name, Rolle: rolle}, nil
}

func server(t *testing.T) *httptest.Server {
	t.Helper()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	werk, err := rules.NeuOesterreich(rules.Kalendertag)
	if err != nil {
		t.Fatal(err)
	}
	d := trip.NeuerDienst(werk, db)
	s := &Server{Dienst: d, Anmeldung: auth.NeuerDienst(pruefer{}, db), Gesund: db.Ping, Auftritt: pdf.Neutral(),
		NachAnmeldung: func(ctx context.Context, b trip.Benutzer) error {
			if b.Rolle != trip.Reisender {
				return nil
			}
			return sample.Fuelle(ctx, d, db, b)
		},
		Beispielbeleg: func(ctx context.Context, b trip.Benutzer, nr string) (int64, error) {
			return sample.Taxi(ctx, d, b, nr)
		}}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(func() { h.Close() })
	return h
}

// browser liefert einen Client mit Cookies, angemeldet als name.
func browser(t *testing.T, h *httptest.Server, name string) *http.Client {
	t.Helper()
	j, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: j}
	r, err := c.PostForm(h.URL+"/anmelden", url.Values{"benutzername": {name}, "passwort": {"geheim123"}})
	if status, _, _ := hole(t, r, err); status != http.StatusOK {
		t.Fatalf("Anmeldung als %s: %d", name, status)
	}
	return c
}

func hole(t *testing.T, r *http.Response, err error) (int, string, *http.Response) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return r.StatusCode, string(b), r
}

func enthaelt(t *testing.T, text string, teile ...string) {
	t.Helper()
	for _, s := range teile {
		if !strings.Contains(text, s) {
			t.Errorf("%q fehlt", s)
		}
	}
}

func formular() url.Values {
	return url.Values{"ziel": {"Graz"}, "land": {"AT"}, "projekt": {"2041 Kundenportal"}, "zweck": {"<b>Workshop</b>"},
		"von_tag": {"2027-01-18"}, "von_zeit": {"07:30"}, "bis_tag": {"2027-01-20"}, "bis_zeit": {"15:10"},
		"fahrt": {"bahn"}, "naechtigung": {"pauschal"}, "kilometer": {"400"}, "mittag": {"2027-01-19"}}
}

func belegformular(t *testing.T, datei []byte, betrag string) (string, io.Reader) {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.WriteField("art", "sonstige")
	m.WriteField("betrag", betrag)
	m.WriteField("satz", "200")
	m.WriteField("ust", "")
	m.WriteField("datum", "2027-01-18")
	f, err := m.CreateFormFile("datei", "beleg.png")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(datei)
	m.Close()
	return m.FormDataContentType(), &b
}

func TestGanzerAblauf(t *testing.T) {
	h := server(t)
	rene := browser(t, h, "reisender")
	anna := browser(t, h, "abrechner")
	r, err := rene.Get(h.URL + "/reisen")
	_, text, _ := hole(t, r, err)
	enthaelt(t, text, "R-2026-146", "210,00 €", "Salzburg, Schulung")

	r, err = rene.PostForm(h.URL+"/reisen", formular())
	_, text, antwort := hole(t, r, err)
	if p := antwort.Request.URL.Path; p != "/reisen/R-2027-003" {
		t.Fatalf("gelandet auf %s", p)
	}
	enthaelt(t, text, "18. bis 20. Jänner 2027", "75,00 €", "34,00 €", "109,00 €", "Wartet auf Genehmigung", "&lt;b&gt;Workshop")

	nr := h.URL + "/reisen/R-2027-003"
	r, err = rene.PostForm(nr+"/entscheidung", url.Values{"schritt": {"genehmigen"}, "version": {"1"}})
	if status, _, _ := hole(t, r, err); status != http.StatusForbidden {
		t.Errorf("eigene Reise genehmigen: %d", status)
	}
	r, err = anna.Get(h.URL + "/pruefung")
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "R-2027-003", "Test reisender")
	r, err = anna.Get(nr)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Mittagessen gestellt", `value="genehmigen"`)
	r, err = anna.PostForm(nr+"/entscheidung", url.Values{"schritt": {"ablehnen"}, "version": {"1"}})
	status, text, _ := hole(t, r, err)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("Ablehnen ohne Begründung: %d", status)
	}
	enthaelt(t, text, "Bitte eine Bemerkung angeben")
	r, err = anna.PostForm(nr+"/entscheidung", url.Values{"schritt": {"genehmigen"}, "version": {"1"}})
	hole(t, r, err)
	r, err = rene.Get(nr)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Genehmigt", "Noch kein Beleg:</b> Bahnticket.")

	typ, koerper := belegformular(t, []byte("\x89PNG\r\n\x1a\n"), "1.234,50")
	r, err = rene.Post(nr+"/belege", typ, koerper)
	_, text, antwort = hole(t, r, err)
	enthaelt(t, text, "1.343,50 €", "205,75 €")
	id := antwort.Request.URL.Query().Get("beleg")

	r, err = rene.Get(nr + "/belege/" + id + "/datei")
	if _, _, a := hole(t, r, err); a.Header.Get("Content-Type") != "image/png" || a.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("Kopfzeilen %v", a.Header)
	}

	r, err = rene.PostForm(nr+"/belege/"+id, url.Values{"art": {"taxi"}, "datum": {"2027-01-18"}, "betrag": {"abc"}, "satz": {"100"}})
	status, text, _ = hole(t, r, err)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("Status %d", status)
	}
	enthaelt(t, text, "gültigen Betrag", `value="abc"`)

	r, err = rene.PostForm(nr+"/einreichen", url.Values{"version": {"2"}})
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "In Prüfung")
	r, err = rene.PostForm(nr+"/belege/"+id+"/loeschen", nil)
	if status, _, _ = hole(t, r, err); status != http.StatusConflict {
		t.Errorf("Löschen nach dem Einreichen: %d", status)
	}
	r, err = anna.PostForm(nr+"/entscheidung", url.Values{"schritt": {"zurueckgeben"}, "version": {"3"}, "bemerkung": {"Ticket fehlt"}})
	hole(t, r, err)
	r, err = rene.Get(nr)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Ticket fehlt", "Zurückgegeben", "Abrechnung einreichen")
}

// Ohne Anmeldung darf außer der Anmeldeseite nichts erreichbar sein.
func TestOhneAnmeldung(t *testing.T) {
	h := server(t)
	angemeldet := browser(t, h, "reisender") // legt die Beispielreisen an
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, a := range []string{"GET /", "GET /reisen", "GET /reisen/neu", "POST /reisen", "GET /pruefung", "GET /uebersicht", "GET /auswertung", "POST /reisen/R-2026-148/steuer", "GET /gibtsnicht",
		"GET /reisen/R-2026-148", "GET /reisen/R-2026-148/belege/1/datei", "POST /reisen/R-2026-148/belege", "POST /reisen/R-2026-148/belege/1",
		"POST /reisen/R-2026-148/belege/1/loeschen", "POST /reisen/R-2026-148/beispielbeleg", "POST /reisen/R-2026-148/einreichen", "POST /reisen/R-2026-148/entscheidung"} {
		art, pfad, _ := strings.Cut(a, " ")
		q, _ := http.NewRequest(art, h.URL+pfad, nil)
		q.AddCookie(&http.Cookie{Name: sitzungscookie, Value: "erfunden"})
		r, err := c.Do(q)
		if status, _, a := hole(t, r, err); status != http.StatusSeeOther || a.Header.Get("Location") != "/anmelden" {
			t.Errorf("%s %s: %d", art, pfad, status)
		}
	}
	r, err := c.Post(h.URL+"/reisen/vorschau", "", nil)
	if status, _, _ := hole(t, r, err); status != http.StatusUnauthorized {
		t.Errorf("Vorschau: %d", status)
	}
	r, err = angemeldet.Get(h.URL + "/reisen/R-2026-148/belege/1/datei")
	if status, _, _ := hole(t, r, err); status != http.StatusOK {
		t.Errorf("Gegenprobe angemeldet: %d", status)
	}
}

func TestFremdeReise(t *testing.T) {
	h := server(t)
	browser(t, h, "reisender")
	zweiter := browser(t, h, "zweiter")
	for _, p := range []string{"", "/belege/1/datei"} {
		r, err := zweiter.Get(h.URL + "/reisen/R-2026-148" + p)
		if status, _, _ := hole(t, r, err); status != http.StatusNotFound {
			t.Errorf("fremde Reise%s: %d", p, status)
		}
	}
	r, err := zweiter.Get(h.URL + "/pruefung")
	if status, _, _ := hole(t, r, err); status != http.StatusForbidden {
		t.Errorf("Prüfliste: %d", status)
	}
}

func TestAnmeldenUndAbmelden(t *testing.T) {
	h := server(t)
	for name, soll := range map[string]int{"reisender": http.StatusUnauthorized, "unbekannt": http.StatusUnauthorized, "kaputt": http.StatusServiceUnavailable} {
		r, err := http.PostForm(h.URL+"/anmelden", url.Values{"benutzername": {name}, "passwort": {"falsch"}})
		if status, _, a := hole(t, r, err); status != soll || len(a.Cookies()) > 0 {
			t.Errorf("%s: %d, Cookies %v", name, status, a.Cookies())
		}
	}
	c := browser(t, h, "reisender")
	u, _ := url.Parse(h.URL)
	alt := c.Jar.Cookies(u)
	r, err := c.PostForm(h.URL+"/abmelden", nil)
	hole(t, r, err)
	// Auch ein aufgehobenes Cookie gilt danach nicht mehr.
	c.Jar.SetCookies(u, alt)
	r, err = c.Get(h.URL + "/reisen")
	if _, _, a := hole(t, r, err); a.Request.URL.Path != "/anmelden" {
		t.Errorf("nach dem Abmelden gelandet auf %s", a.Request.URL.Path)
	}
}

func TestVorschau(t *testing.T) {
	h := server(t)
	c := browser(t, h, "reisender")
	f := formular()
	r, err := c.PostForm(h.URL+"/reisen/vorschau", f)
	_, text, _ := hole(t, r, err)
	enthaelt(t, text, "75,00 €", "15,00 €", `id="tage"`)
	f.Set("bis_tag", "2027-01-17")
	r, err = c.PostForm(h.URL+"/reisen/vorschau", f)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Rückkehr muss nach der Abfahrt")
	if strings.Contains(text, `id="tage"`) {
		t.Error("Tagesplan trotz ungültiger Zeiten")
	}
}

func TestAbgelehnt(t *testing.T) {
	h := server(t)
	c := browser(t, h, "reisender")
	f := formular()
	f.Set("zweck", "")
	r, err := c.PostForm(h.URL+"/reisen", f)
	status, text, _ := hole(t, r, err)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("ohne Zweck: %d", status)
	}
	enthaelt(t, text, "Bitte den Reisezweck angeben.")

	belege := h.URL + "/reisen/R-2026-148/belege"
	for name, fall := range map[string]struct {
		datei  []byte
		status int
	}{
		"HTML":  {[]byte("<html><script>alert(1)</script>"), http.StatusUnprocessableEntity},
		"leer":  {nil, http.StatusUnprocessableEntity},
		"11 MB": {append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 11<<20)...), http.StatusRequestEntityTooLarge},
	} {
		typ, koerper := belegformular(t, fall.datei, "1,00")
		// Ohne Netzwerk, weil der Server die Verbindung bei zu großen Dateien vorzeitig schließt.
		q := httptest.NewRequest("POST", belege, koerper)
		u, _ := url.Parse(h.URL)
		for _, k := range c.Jar.Cookies(u) {
			q.AddCookie(k)
		}
		q.Header.Set("Content-Type", typ)
		w := httptest.NewRecorder()
		h.Config.Handler.ServeHTTP(w, q)
		if w.Code != fall.status {
			t.Errorf("%s: %d", name, w.Code)
		}
	}

	q, _ := http.NewRequest("POST", h.URL+"/reisen/R-2026-148/einreichen", nil)
	q.Header.Set("Sec-Fetch-Site", "cross-site")
	r, err = c.Do(q)
	if status, _, _ = hole(t, r, err); status != http.StatusForbidden {
		t.Errorf("Aufruf von fremder Seite: %d", status)
	}
	r, err = c.Get(h.URL + "/reisen/R-1")
	if status, _, _ = hole(t, r, err); status != http.StatusNotFound {
		t.Errorf("unbekannte Reise: %d", status)
	}
}

func TestZeitraum(t *testing.T) {
	d := func(j, m, t int) time.Time { return time.Date(j, time.Month(m), t, 8, 0, 0, 0, time.UTC) }
	for soll, z := range map[string][2]time.Time{
		"9. Dezember 2026":                     {d(2026, 12, 9), d(2026, 12, 9)},
		"18. bis 20. Jänner 2027":              {d(2027, 1, 18), d(2027, 1, 20)},
		"30. Jänner bis 2. Februar 2027":       {d(2027, 1, 30), d(2027, 2, 2)},
		"30. Dezember 2026 bis 2. Jänner 2027": {d(2026, 12, 30), d(2027, 1, 2)},
	} {
		if s := zeitraum(z[0], z[1]); s != soll {
			t.Errorf("%q, erwartet %q", s, soll)
		}
	}
}

func TestAuslandsreise(t *testing.T) {
	h := server(t)
	c := browser(t, h, "reisender")
	// Flug nach dem Beispiel zu Rz 728 der Lohnsteuerrichtlinien.
	f := url.Values{"ziel": {"Frankfurt"}, "land": {"DE"}, "projekt": {"2041 Kundenportal"}, "zweck": {"Workshop"}, "adresse": {"Muster GmbH"},
		"von_tag": {"2027-01-18"}, "von_zeit": {"05:00"}, "bis_tag": {"2027-01-18"}, "bis_zeit": {"16:30"},
		"ausreise_tag": {"2027-01-18"}, "einreise_tag": {"2027-01-18"}, "einreise_zeit": {"15:00"},
		"fahrt": {"flug"}, "naechtigung": {"pauschal"}, "mittag": {"2027-01-18"}}
	r, err := c.PostForm(h.URL+"/reisen", f)
	status, text, _ := hole(t, r, err)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("ohne Abflugzeit: %d", status)
	}
	enthaelt(t, text, "Uhrzeit für den Abflug in Österreich")

	f.Set("ausreise_zeit", "08:00")
	r, err = c.PostForm(h.URL+"/reisen/vorschau", f)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "33,09 €", "Österreich: 5/12 von 30,00 € = 12,50 €", "Deutschland: 7/12 von 35,30 € = 20,59 €", "Deutschland 08:00 bis 15:00")

	r, err = c.PostForm(h.URL+"/reisen", f)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "33,09 €", "18.1., 08:00 Abflug in Österreich nach Frankfurt (Deutschland)", "18.1., 15:00 Landung in Österreich", "nach Kalendertagen")

	// Zweites Land, unvollständig und vollständig.
	f["weiter_ort"], f["weiter_land"], f["weiter_tag"], f["weiter_zeit"] = []string{"Zürich"}, []string{"CH"}, []string{"2027-01-18"}, []string{""}
	r, err = c.PostForm(h.URL+"/reisen", f)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "bei jedem weiteren Ort", `value="Zürich"`)
	f.Set("weiter_zeit", "12:00")
	r, err = c.PostForm(h.URL+"/reisen", f)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "18.1., 12:00 weiter nach Zürich (Schweiz)", "Deutschland: 4/12", "Schweiz: 3/12")

	// Im Inland zählen übrig gebliebene Angaben zur Grenze nicht.
	f.Set("land", "AT")
	r, err = c.PostForm(h.URL+"/reisen", f)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Österreich: 12/12 von 30,00 €")
	if strings.Contains(text, "Landung in") || strings.Contains(text, "Zürich") {
		t.Error("Grenzübertritt bei einer Inlandsreise")
	}
}

// TestSteuer führt einen Beleg mit zwei Sätzen bis in die Auswertung.
func TestSteuer(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")
	nr := h.URL + "/reisen/R-2026-148"
	beleg := func(satz []string, ust []string) url.Values {
		return url.Values{"art": {"sonstige"}, "datum": {"2026-12-15"}, "betrag": {"22,00", "12,00"}, "satz": satz, "ust": ust}
	}
	r, err := rene.PostForm(nr+"/belege/1", beleg([]string{"100", "190"}, []string{"", ""}))
	status, text, _ := hole(t, r, err)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("unbekannter Satz: %d", status)
	}
	enthaelt(t, text, "galt am 15.12.2026 nicht", `value="22,00"`, `value="12,00"`)
	r, err = rene.PostForm(nr+"/belege/1", beleg([]string{"100", "200"}, []string{"", "2,01"}))
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Enthaltene Umsatzsteuer: 4,01 €", "34,00 €", `value="2,01"`)
	if strings.Contains(text, `id="steuer"`) {
		t.Error("Steuerübersicht für Reisende")
	}
	r, err = rene.PostForm(nr+"/einreichen", url.Values{"version": {"2"}})
	hole(t, r, err)

	r, err = anna.Get(nr)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Steuer und Vorsteuer", "nicht eingeschaltet", "ab Di, 15.12.", `name="abzug" value="1" checked`, "14,83 €") // 4,01 € und 10,82 € vom Hotel
	r, err = rene.PostForm(nr+"/steuer", url.Values{"version": {"3"}})
	if status, _, _ = hole(t, r, err); status != http.StatusForbidden {
		t.Errorf("Steuer als Reisender: %d", status)
	}
	r, err = anna.PostForm(nr+"/steuer", url.Values{"version": {"3"}, "pflichtig_ab": {"2026-12-15"}, "beleg": {"1", "2"}, "abzug": {"2"}})
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "davon 30,00 € steuerpflichtig", "Steuerliche Angaben: Taggeld ab 15.12.2026 steuerpflichtig, Beleg „Sonstiges“ ohne Vorsteuer")
	r, err = anna.PostForm(nr+"/entscheidung", url.Values{"schritt": {"abschliessen"}, "version": {"4"}})
	hole(t, r, err)

	r, err = anna.Get(h.URL + "/auswertung?monat=2026-12")
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Auswertung Dezember 2026", "R-2026-148", "R-2026-146", "10,82 €")
	r, err = rene.Get(h.URL + "/auswertung")
	if status, _, _ = hole(t, r, err); status != http.StatusForbidden {
		t.Errorf("Auswertung als Reisender: %d", status)
	}
}

// Nach der Genehmigung lassen sich die tatsächlichen Zeiten eintragen. Der
// Abrechner sieht, was gegenüber der Genehmigung anders ist.
func TestReisedatenAnpassen(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")
	const nr = "/reisen/R-2027-003"
	schicke(t, rene, h.URL+"/reisen", formular())
	schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung("genehmigen", "1", ""))
	status, text := lade(t, rene, h.URL+nr+"/bearbeiten")
	if status != http.StatusOK {
		t.Fatalf("Formular: %d", status)
	}
	enthaelt(t, text, `action="/reisen/R-2027-003/bearbeiten"`, `data-vorschau="/reisen/R-2027-003/bearbeiten/vorschau"`, `name="version" value="2"`,
		`href="/reisen/R-2027-003"`, "Änderungen speichern", `id="mittag-2027-01-19" name="mittag" value="2027-01-19" checked`, "&lt;b&gt;Workshop")
	if strings.Contains(text, `name="zweck"`) || strings.Contains(text, "Zur Genehmigung senden") {
		t.Error("Genehmigtes lässt sich ändern")
	}
	if status, _ := lade(t, anna, h.URL+nr+"/bearbeiten"); status != http.StatusForbidden {
		t.Errorf("Abrechner: %d", status)
	}

	f := formular()
	f.Set("version", "2")
	f.Set("ziel", "Paris")
	f.Set("bis_zeit", "19:10")
	_, text = schicke(t, rene, h.URL+nr+"/bearbeiten/vorschau", f)
	enthaelt(t, text, "Graz, 18. bis 20. Jänner 2027", "Änderungen speichern")
	f.Set("bis_tag", "2027-01-10")
	status, text = schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("Rückkehr vor der Abfahrt: %d", status)
	}
	enthaelt(t, text, "Nicht gespeichert.", `value="2027-01-10"`)
	f.Set("bis_tag", "2027-01-20")
	_, text = schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	enthaelt(t, text, "Angaben geändert", "Rückkehr: 20.1.2027, 15:10 → 20.1.2027, 19:10")

	schicke(t, rene, h.URL+nr+"/einreichen", url.Values{"version": {"3"}, "bemerkung": {"Zug <verspätet>"}})
	_, text = lade(t, anna, h.URL+nr)
	enthaelt(t, text, "Seit der Genehmigung geändert", "</b> Zug &lt;verspätet&gt;")
	schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung("zurueckgeben", "4", "Ticket fehlt"))
	f.Set("version", "5")
	f.Set("bis_zeit", "18:10")
	// Der Grund bleibt oben stehen, auch nach einer Änderung.
	_, text = schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	enthaelt(t, text, "</b> Ticket fehlt")
}

func TestAntragUeberarbeiten(t *testing.T) {
	h := server(t)
	rene, anna := browser(t, h, "reisender"), browser(t, h, "abrechner")
	const nr = "/reisen/R-2027-003"
	schicke(t, rene, h.URL+"/reisen", formular())
	_, text := lade(t, rene, h.URL+nr+"/bearbeiten")
	enthaelt(t, text, "Antrag ändern", "Wartet auf Genehmigung", `name="zweck"`, `name="version" value="1"`, "Änderungen speichern")

	f := formular()
	f.Set("version", "1")
	f.Set("ziel", "Linz")
	f.Set("zweck", "")
	_, text = schicke(t, rene, h.URL+nr+"/bearbeiten/vorschau", f)
	enthaelt(t, text, "Linz, 18. bis 20. Jänner 2027")
	status, text := schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("ohne Zweck: %d", status)
	}
	enthaelt(t, text, "Nicht gespeichert. Bitte den Reisezweck angeben.", `value="Linz"`)
	f.Set("zweck", "Abnahme")
	_, text = schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	enthaelt(t, text, "Linz, 18. bis 20. Jänner 2027", "Ziel: Graz (Österreich) → Linz (Österreich)")
	if status, _ := schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung("genehmigen", "1", "")); status != http.StatusConflict {
		t.Errorf("alte Fassung genehmigt: %d", status)
	}

	schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung("ablehnen", "2", "Bitte später"))
	_, text = lade(t, rene, h.URL+nr)
	enthaelt(t, text, "Antrag überarbeiten", "Bitte später", "wird nicht ausbezahlt")
	_, text = lade(t, rene, h.URL+nr+"/bearbeiten")
	enthaelt(t, text, "Erneut senden", "Abgelehnt")
	f.Set("version", "3")
	f.Set("bis_zeit", "19:10")
	schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	_, text = lade(t, anna, h.URL+nr)
	enthaelt(t, text, "Erneut beantragt", "Seit der Ablehnung geändert", `value="genehmigen"`)

	_, text = schicke(t, rene, h.URL+nr+"/zurueckziehen", url.Values{"version": {"4"}, "bemerkung": {"Termin offen"}})
	enthaelt(t, text, "Zurückgezogen", "</b> Termin offen", "Antrag überarbeiten")
	f.Set("version", "5")
	schicke(t, rene, h.URL+nr+"/bearbeiten", f)
	schicke(t, anna, h.URL+nr+"/entscheidung", entscheidung("genehmigen", "6", ""))

	status, text = schicke(t, rene, h.URL+nr+"/stornieren", url.Values{"version": {"7"}})
	if status != http.StatusUnprocessableEntity {
		t.Errorf("ohne Grund: %d", status)
	}
	enthaelt(t, text, "Nicht storniert. Bitte angeben, warum die Reise entfällt.")
	_, text = schicke(t, rene, h.URL+nr+"/stornieren", url.Values{"version": {"7"}, "bemerkung": {"Kunde <krank>"}})
	enthaelt(t, text, "Storniert", "</b> Kunde &lt;krank&gt;", "<b>0,00 €</b><span class=\"klein\">wird nicht ausbezahlt")
	for _, x := range []string{"/bearbeiten", "Beleg hinzufügen", "Reise stornieren", "/zurueckziehen"} {
		if strings.Contains(text, x) {
			t.Errorf("nach dem Stornieren: %q", x)
		}
	}
}
