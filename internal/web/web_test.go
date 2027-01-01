package web

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/beispiel"
	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
	"github.com/Noschvie/reikos/internal/sqlite"
)

func server(t *testing.T) *httptest.Server {
	t.Helper()
	db, err := sqlite.Oeffne(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	werk, err := regeln.NeuOesterreich()
	if err != nil {
		t.Fatal(err)
	}
	d := reise.NeuerDienst(werk, db)
	if err := beispiel.Fuelle(context.Background(), d, db); err != nil {
		t.Fatal(err)
	}
	s := &Server{Dienst: d, Gesund: db.Ping, Beispielbeleg: func(ctx context.Context, nr string) (int64, error) { return beispiel.Taxi(ctx, d, nr) }}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(func() { h.Close(); db.Close() })
	return h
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
	return url.Values{"ziel": {"Graz"}, "projekt": {"2041 Kundenportal"}, "zweck": {"<b>Workshop</b>"},
		"von_tag": {"2027-01-18"}, "von_zeit": {"07:30"}, "bis_tag": {"2027-01-20"}, "bis_zeit": {"15:10"},
		"fahrt": {"bahn"}, "naechtigung": {"pauschal"}, "kilometer": {"400"}, "mittag": {"2027-01-19"}}
}

func belegformular(t *testing.T, datei []byte, betrag string) (string, io.Reader) {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.WriteField("art", "sonstige")
	m.WriteField("betrag", betrag)
	m.WriteField("steuer", "20")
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
	r, err := http.Get(h.URL + "/reisen")
	_, text, _ := hole(t, r, err)
	enthaelt(t, text, "R-2026-146", "210,00 €", "Salzburg, Schulung")

	r, err = http.PostForm(h.URL+"/reisen", formular())
	_, text, antwort := hole(t, r, err)
	if p := antwort.Request.URL.Path; p != "/reisen/R-2027-003" {
		t.Fatalf("gelandet auf %s", p)
	}
	enthaelt(t, text, "18. bis 20. Jänner 2027", "75,00 €", "34,00 €", "109,00 €", "Wartet auf Genehmigung", "&lt;b&gt;Workshop")

	nr := h.URL + "/reisen/R-2027-003"
	r, err = http.PostForm(nr+"/genehmigen", nil)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Genehmigt", "Noch kein Beleg:</b> Bahnticket.")

	typ, koerper := belegformular(t, []byte("\x89PNG\r\n\x1a\n"), "1.234,50")
	r, err = http.Post(nr+"/belege", typ, koerper)
	_, text, antwort = hole(t, r, err)
	enthaelt(t, text, "1.343,50 €", "205,75 €")
	id := antwort.Request.URL.Query().Get("beleg")

	r, err = http.Get(nr + "/belege/" + id + "/datei")
	if _, _, a := hole(t, r, err); a.Header.Get("Content-Type") != "image/png" || a.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("Kopfzeilen %v", a.Header)
	}

	r, err = http.PostForm(nr+"/belege/"+id, url.Values{"art": {"taxi"}, "betrag": {"abc"}, "steuer": {"10"}})
	status, text, _ := hole(t, r, err)
	if status != http.StatusUnprocessableEntity {
		t.Errorf("Status %d", status)
	}
	enthaelt(t, text, "gültigen Betrag", `value="abc"`)

	r, err = http.PostForm(nr+"/einreichen", nil)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "In Prüfung")
	r, err = http.PostForm(nr+"/belege/"+id+"/loeschen", nil)
	if status, _, _ = hole(t, r, err); status != http.StatusConflict {
		t.Errorf("Löschen nach dem Einreichen: %d", status)
	}
}

func TestVorschau(t *testing.T) {
	h := server(t)
	f := formular()
	r, err := http.PostForm(h.URL+"/reisen/vorschau", f)
	_, text, _ := hole(t, r, err)
	enthaelt(t, text, "75,00 €", "15,00 €", `id="tage"`)
	f.Set("bis_tag", "2027-01-17")
	r, err = http.PostForm(h.URL+"/reisen/vorschau", f)
	_, text, _ = hole(t, r, err)
	enthaelt(t, text, "Rückkehr muss nach der Abfahrt")
	if strings.Contains(text, `id="tage"`) {
		t.Error("Tagesplan trotz ungültiger Zeiten")
	}
}

func TestAbgelehnt(t *testing.T) {
	h := server(t)
	f := formular()
	f.Set("zweck", "")
	r, err := http.PostForm(h.URL+"/reisen", f)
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
		q.Header.Set("Content-Type", typ)
		w := httptest.NewRecorder()
		h.Config.Handler.ServeHTTP(w, q)
		if w.Code != fall.status {
			t.Errorf("%s: %d", name, w.Code)
		}
	}

	q, _ := http.NewRequest("POST", h.URL+"/reisen/R-2027-002/genehmigen", nil)
	q.Header.Set("Sec-Fetch-Site", "cross-site")
	r, err = http.DefaultClient.Do(q)
	if status, _, _ = hole(t, r, err); status != http.StatusForbidden {
		t.Errorf("Aufruf von fremder Seite: %d", status)
	}
	r, err = http.Get(h.URL + "/reisen/R-1")
	if status, _, _ = hole(t, r, err); status != http.StatusNotFound {
		t.Errorf("unbekannte Reise: %d", status)
	}
}

func TestBetragLesen(t *testing.T) {
	for s, soll := range map[string]regeln.Cent{"18,4": 1840, "18.40": 1840, " 1.234,50 € ": 123450, "1.234": 123400, "1234,5": 123450, "0,05": 5} {
		if c, err := liesBetrag(s); err != nil || c != soll {
			t.Errorf("%q: %d %v", s, int64(c), err)
		}
	}
	for _, s := range []string{"", "-5", "1,234", "1.23.4", "12,345", "1e5", "1000000", "9.999.999", "abc"} {
		if c, err := liesBetrag(s); err == nil {
			t.Errorf("%q angenommen als %s", s, c)
		}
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
