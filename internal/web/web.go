// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package web ist die Oberfläche: HTML vom Server, ein wenig JavaScript zum
// Nachladen der Beträge.
package web

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/pdf"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

//go:embed static
var statisch embed.FS

//go:embed templates
var vorlagenDateien embed.FS

const maxDatei = 10 << 20

var vorlagen = ladeVorlagen("login", "dashboard", "report", "list", "new", "review", "projects", "trip", "phone", "upload", "error")

func ladeVorlagen(namen ...string) map[string]*template.Template {
	m := map[string]*template.Template{}
	for _, n := range namen {
		m[n] = template.Must(template.New(n).Funcs(hilfen).ParseFS(vorlagenDateien, "templates/layout.html", "templates/"+n+".html"))
	}
	return m
}

// Server beantwortet alle Anfragen.
type Server struct {
	// Dienst führt die Schritte aus.
	Dienst *trip.Dienst
	// Anmeldung stellt fest, wer anfragt.
	Anmeldung *auth.Dienst
	// Auftritt ist das Aussehen der PDF.
	Auftritt pdf.Auftritt
	// SichereCookies verlangt HTTPS für das Sitzungscookie.
	SichereCookies bool
	// Basis ist die Adresse der Anwendung für den QR-Code, z. B.
	// "https://reisen.example.com". Leer oder localhost heißt: die Adresse, die
	// der Browser am PC verwendet.
	Basis string
	// NachAnmeldung wird, falls gesetzt, nach jeder Anmeldung aufgerufen.
	NachAnmeldung func(context.Context, trip.Benutzer) error
	// Gesund prüft, ob die Datenbank antwortet.
	Gesund func(context.Context) error
	// Beispielbeleg legt einen Musterbeleg an. nil blendet den Knopf aus.
	Beispielbeleg func(ctx context.Context, b trip.Benutzer, nummer string) (int64, error)
}

// Handler verbindet Adressen und Funktionen.
func (s *Server) Handler() http.Handler {
	// Alles in m verlangt eine Anmeldung, auch später ergänzte Adressen.
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, startseite(werFragt(r)), http.StatusSeeOther)
	})
	m.HandleFunc("GET /uebersicht", s.uebersicht)
	m.HandleFunc("GET /reisen", s.liste)
	m.HandleFunc("GET /reisen/neu", s.neu)
	m.HandleFunc("POST /reisen/vorschau", s.vorschau)
	m.HandleFunc("POST /reisen", s.beantrage)
	m.HandleFunc("GET /reisen/{nr}", s.reise)
	m.HandleFunc("GET /reisen/{nr}/abrechnung.pdf", s.abrechnungPDF)
	m.HandleFunc("GET /reisen/{nr}/bearbeiten", s.bearbeiten)
	m.HandleFunc("POST /reisen/{nr}/bearbeiten", s.aendern)
	m.HandleFunc("POST /reisen/{nr}/bearbeiten/vorschau", s.aendernVorschau)
	m.HandleFunc("POST /reisen/{nr}/einreichen", s.schritt(s.Dienst.ReicheEin, "Nicht eingereicht."))
	m.HandleFunc("POST /reisen/{nr}/zurueckziehen", s.schritt(s.Dienst.ZieheZurueck, "Nicht zurückgezogen."))
	m.HandleFunc("POST /reisen/{nr}/stornieren", s.schritt(s.Dienst.Storniere, "Nicht storniert."))
	m.HandleFunc("POST /reisen/{nr}/entscheidung", s.entscheiden)
	m.HandleFunc("POST /reisen/{nr}/belege", s.belegNeu)
	m.HandleFunc("POST /reisen/{nr}/belege/{id}", s.belegAendern)
	m.HandleFunc("POST /reisen/{nr}/belege/{id}/loeschen", s.belegLoeschen)
	m.HandleFunc("GET /reisen/{nr}/belege/{id}/datei", s.belegDatei)
	m.HandleFunc("POST /reisen/{nr}/handy", s.handy)
	m.HandleFunc("POST /reisen/{nr}/handy/beenden", s.handyBeenden)
	m.HandleFunc("GET /reisen/{nr}/fotos", s.fotos)
	m.HandleFunc("POST /reisen/{nr}/fotos/{id}", s.fotoErfassen)
	m.HandleFunc("POST /reisen/{nr}/fotos/{id}/loeschen", s.fotoLoeschen)
	m.HandleFunc("GET /reisen/{nr}/fotos/{id}/datei", s.fotoDatei)
	m.HandleFunc("POST /reisen/{nr}/steuer", s.steuer)
	m.HandleFunc("GET /pruefung", s.pruefung)
	m.HandleFunc("GET /auswertung", s.auswertung)
	m.HandleFunc("GET /projekte", s.projekte)
	m.HandleFunc("POST /projekte", s.projektNeu)
	m.HandleFunc("POST /projekte/{id}", s.projektUmbenennen)
	m.HandleFunc("POST /projekte/{id}/sperren", s.projektSperren(true))
	m.HandleFunc("POST /projekte/{id}/freigeben", s.projektSperren(false))
	m.HandleFunc("POST /projekte/{id}/loeschen", s.projektLoeschen)
	if s.Beispielbeleg != nil {
		m.HandleFunc("POST /reisen/{nr}/beispielbeleg", s.beispielbeleg)
	}

	offen := http.NewServeMux()
	offen.Handle("GET /static/", http.FileServerFS(statisch))
	offen.HandleFunc("GET /gesund", s.gesund)
	offen.HandleFunc("GET /anmelden", s.anmeldeseite)
	offen.HandleFunc("POST /anmelden", s.anmelden)
	offen.HandleFunc("POST /abmelden", s.abmelden)
	// Der Schlüssel aus dem QR-Code ersetzt hier die Anmeldung.
	offen.HandleFunc("GET /handy/{schluessel}", s.hochladeseite)
	offen.HandleFunc("POST /handy/{schluessel}", s.hochladen)
	offen.Handle("/", s.nurAngemeldet(m))
	return kopfzeilen(http.NewCrossOriginProtection().Handler(offen))
}

func kopfzeilen(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := w.Header()
		k.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		k.Set("X-Content-Type-Options", "nosniff")
		k.Set("Referrer-Policy", "same-origin")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			k.Set("Cache-Control", "no-store")
		}
		h.ServeHTTP(w, r)
	})
}

// zeige schreibt eine ganze Seite. Erst nach fehlerfreiem Aufbau wird gesendet.
func zeige(w http.ResponseWriter, r *http.Request, status int, seite, titel string, inhalt any) {
	c, err := r.Cookie("thema")
	wer, _ := r.Context().Value(benutzerSchluessel{}).(trip.Benutzer)
	sende(w, status, seite, "rahmen", map[string]any{
		"Seite": seite, "Titel": titel, "Inhalt": inhalt, "Dunkel": err == nil && c.Value == "dunkel",
		"Wer": wer, "Prueft": wer.Rolle == trip.Abrechner,
	})
}

func sende(w http.ResponseWriter, status int, seite, teil string, daten any) {
	var b bytes.Buffer
	if err := vorlagen[seite].ExecuteTemplate(&b, teil, daten); err != nil {
		slog.Error("Vorlage", "seite", seite, "fehler", err)
		http.Error(w, "Interner Fehler", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	b.WriteTo(w)
}

// fehlerseite übersetzt Fehler, die keine Eingabefehler sind.
func fehlerseite(w http.ResponseWriter, r *http.Request, err error) {
	status, text := http.StatusInternalServerError, "Da ist etwas schiefgegangen."
	switch {
	case errors.Is(err, trip.ErrNichtGefunden):
		status, text = http.StatusNotFound, "Das gibt es nicht (mehr)."
	case errors.Is(err, trip.ErrStand):
		status, text = http.StatusConflict, "Die Reise hat sich inzwischen geändert. Bitte öffne sie neu."
	case errors.Is(err, trip.ErrVerboten):
		status, text = http.StatusForbidden, "Dafür fehlt dir die Berechtigung."
	default:
		pfad := r.URL.Path
		if strings.HasPrefix(pfad, "/handy/") {
			pfad = "/handy/…" // der Schlüssel gehört nicht ins Protokoll
		}
		slog.Error("Anfrage", "pfad", pfad, "fehler", err)
	}
	zeige(w, r, status, "error", "Fehler", text)
}

func (s *Server) gesund(w http.ResponseWriter, r *http.Request) {
	if err := s.Gesund(r.Context()); err != nil {
		slog.Error("Datenbank", "fehler", err)
		http.Error(w, "Datenbank antwortet nicht", http.StatusServiceUnavailable)
		return
	}
	io.WriteString(w, "ok\n")
}

func (s *Server) liste(w http.ResponseWriter, r *http.Request) {
	l, err := s.Dienst.Eigene(r.Context(), werFragt(r))
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, http.StatusOK, "list", "Meine Reisen", l)
}

type kachel struct {
	Name, Wert, Zusatz string
	Summe              bool
}

type option struct {
	trip.Auswahl
	Gewaehlt bool
}

type neuSeite struct {
	Antrag        trip.Antrag
	Ergebnis      rules.Ergebnis
	Gerechnet     bool
	Fehler        string
	Kacheln       []kachel
	Vorschlaege   []trip.Ziel
	Regionen      []region
	AusreiseTag   string
	EinreiseTag   string
	Projekte      []string
	Fahrten       []option
	Naechtigungen []option
	// Nummer, Version und Stand gehören zu einer gespeicherten Reise, deren
	// Angaben geändert werden. Bei einer neuen Reise ist Nummer leer.
	Nummer  string
	Version int
	Stand   trip.Stand
}

// Fest: Ziel, Zweck und Projekt sind genehmigt und lassen sich nicht ändern.
func (n neuSeite) Fest() bool { return n.Stand == trip.Genehmigt }

// Vorgang benennt, was das Formular tut.
func (n neuSeite) Vorgang() string {
	switch {
	case n.Nummer == "":
		return "Neue Reise"
	case n.Fest():
		return "Reisedaten anpassen"
	case n.Stand.Ueberarbeitbar():
		return "Antrag überarbeiten"
	}
	return "Antrag ändern"
}

type region struct {
	Name    string
	Laender []rules.Land
}

// landwahl ist eine Auswahlliste aller Länder.
type landwahl struct {
	ID, Name, Gewaehlt string
	Regionen           []region
}

// Wahl baut die Auswahlliste für ein Formularfeld.
func (n neuSeite) Wahl(id, name, gewaehlt string) landwahl {
	return landwahl{id, name, gewaehlt, n.Regionen}
}

// etappenZeile ist eine Formularzeile für einen weiteren Ort.
type etappenZeile struct {
	trip.Etappe
	Wahl landwahl
}

// Zeile baut eine Formularzeile. Ohne Angabe ist sie leer.
func (n neuSeite) Zeile(e ...trip.Etappe) etappenZeile {
	var z etappenZeile
	if len(e) > 0 {
		z.Etappe = e[0]
	}
	z.Wahl = n.Wahl("", "weiter_land", z.Land)
	return z
}

// zeigeAntrag zeigt das Formular, wenn sich alles dafür laden ließ.
func zeigeAntrag(w http.ResponseWriter, r *http.Request, status int, n neuSeite, err error) {
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, status, "new", n.Vorgang(), n)
}

// neuSeite rechnet den Antrag durch und stellt alles für die Anzeige zusammen.
// bisher ist das Projekt einer gespeicherten Reise, sonst leer.
func (s *Server) neuSeite(ctx context.Context, a trip.Antrag, bisher string) (neuSeite, error) {
	projekte, err := s.Dienst.Projektauswahl(ctx, bisher)
	if err != nil {
		return neuSeite{}, err
	}
	n := neuSeite{Antrag: a, Projekte: projekte, Vorschlaege: slices.Clone(trip.Ziele)}
	for _, l := range s.Dienst.Laender() {
		if i := len(n.Regionen) - 1; i < 0 || n.Regionen[i].Name != l.Region {
			n.Regionen = append(n.Regionen, region{Name: l.Region})
		}
		letzte := &n.Regionen[len(n.Regionen)-1]
		letzte.Laender = append(letzte.Laender, l)
		for _, ort := range l.Orte {
			n.Vorschlaege = append(n.Vorschlaege, trip.Ziel{Ort: ort, Land: l.Schluessel})
		}
	}
	// Meist liegt die Grenze am ersten und am letzten Reisetag.
	n.AusreiseTag = format("2006-01-02")(cmp.Or(a.Ausreise, a.Von))
	n.EinreiseTag = format("2006-01-02")(cmp.Or(a.Einreise, a.Bis))
	for _, f := range trip.Fahrten {
		n.Fahrten = append(n.Fahrten, option{f, f.Wert == string(a.Fahrt)})
	}
	for _, f := range trip.Naechtigungen {
		n.Naechtigungen = append(n.Naechtigungen, option{f, f.Wert == string(a.Naechtigung)})
	}
	e, err := s.Dienst.Berechne(a)
	n.Ergebnis, n.Gerechnet = e, err == nil
	if err != nil {
		n.Fehler = err.Error()
	}
	n.Kacheln = antragKacheln(a, e, n.Gerechnet)
	return n, nil
}

func antragKacheln(a trip.Antrag, e rules.Ergebnis, ok bool) []kachel {
	if !ok {
		var k []kachel
		for _, n := range []string{"Dauer", "Taggeld", "Nächtigung", "Fahrt", "Pauschalen gesamt"} {
			k = append(k, kachel{Name: n, Wert: "–", Zusatz: "Angaben prüfen"})
		}
		k[4].Summe = true
		return k
	}
	nacht := kachel{Name: "Nächtigung", Wert: e.Naechtigung.String(), Zusatz: "Quartier gestellt"}
	var offen []string
	switch {
	case e.Naechte == 0:
		nacht.Zusatz = "keine Nächtigung"
	case a.Naechtigung == rules.Pauschale && e.NachtSatz == 0:
		nacht.Zusatz = "je Nacht nach Land"
	case a.Naechtigung == rules.Pauschale:
		nacht.Zusatz = e.NachtSatz.String() + " je Nacht"
	case a.Naechtigung == rules.Hotel:
		nacht.Wert, nacht.Zusatz = "Beleg", "Hotelrechnung, keine Pauschale"
		offen = append(offen, "Hotel")
	}
	fahrt := kachel{Name: "Fahrt", Wert: e.Fahrt.String(), Zusatz: "Dienstwagen"}
	switch a.Fahrt {
	case rules.Privatauto:
		fahrt.Zusatz = fmt.Sprintf("%d km zu %s", a.Kilometer, e.KMSatz)
	case rules.Bahn:
		fahrt.Wert, fahrt.Zusatz = "Beleg", "Ticket hochladen"
		offen = append(offen, "Bahn")
	case rules.Flug:
		fahrt.Wert, fahrt.Zusatz = "Beleg", "Ticket hochladen"
		offen = append(offen, "Flug")
	}
	summe := kachel{Name: "Pauschalen gesamt", Wert: e.Pauschalen().String(), Zusatz: "keine Belege nötig", Summe: true}
	if len(offen) > 0 {
		summe.Zusatz = "dazu " + strings.Join(offen, " und ") + " laut Beleg"
	}
	tag, nachts := e.Pflichtig("", false)
	if p := tag + nachts; p > 0 {
		summe.Zusatz = "davon " + p.String() + " steuerpflichtig"
	}
	return []kachel{dauer(e), taggeld(e), nacht, fahrt, summe}
}

func dauer(e rules.Ergebnis) kachel {
	k := kachel{Name: "Dauer", Wert: anzahl(len(e.Tage), "Tag", "Tage"), Zusatz: "keine Nächtigung"}
	if e.Naechte > 0 {
		k.Zusatz = anzahl(e.Naechte, "Nacht", "Nächte")
	}
	if n := len(e.PrivateTage()); n > 0 {
		k.Zusatz = fmt.Sprintf("davon %d privat, %s dienstlich", n, anzahl(e.Naechte, "Nacht", "Nächte"))
	}
	return k
}

func taggeld(e rules.Ergebnis) kachel {
	k := kachel{Name: "Taggeld", Wert: e.Taggeld.String(), Zusatz: e.TagSatz.String() + " je vollem Tag"}
	if e.TagSatz == 0 {
		k.Zusatz = "mehrere Sätze, siehe Tagesplan"
		if e.Taggeld == 0 {
			k.Zusatz = "erst ab mehr als 3 Stunden"
		}
		if len(e.PrivateTage()) == len(e.Tage) {
			k.Zusatz = "nur private Tage"
		}
	}
	return k
}

func (s *Server) neu(w http.ResponseWriter, r *http.Request) {
	// Vorschlag: nächste Woche Montag bis Mittwoch.
	jetzt := time.Now()
	mo := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day(), 0, 0, 0, 0, time.UTC)
	mo = mo.AddDate(0, 0, 7-(int(mo.Weekday())+6)%7)
	n, err := s.neuSeite(r.Context(), trip.Antrag{
		Ziel: trip.Ziele[0].Ort, Land: trip.Ziele[0].Land, Kilometer: trip.Ziele[0].Kilometer,
		Von: mo.Add(7*time.Hour + 30*time.Minute), Bis: mo.AddDate(0, 0, 2).Add(15 * time.Hour),
		Fahrt: rules.Bahn, Naechtigung: rules.Hotel,
	}, "")
	zeigeAntrag(w, r, http.StatusOK, n, err)
}

// liesAntrag übernimmt die Formularfelder. Unlesbare Zeiten bleiben leer und
// werden vom Regelwerk beanstandet.
func liesAntrag(w http.ResponseWriter, r *http.Request) (trip.Antrag, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		return trip.Antrag{}, err
	}
	f := r.PostForm
	zeit := func(name string) time.Time {
		t, err := time.Parse("2006-01-02T15:04", f.Get(name+"_tag")+"T"+f.Get(name+"_zeit"))
		if err != nil {
			return time.Time{}
		}
		return t
	}
	feld := func(name string, i int) string {
		if l := f[name]; i < len(l) {
			return l[i]
		}
		return ""
	}
	km, _ := strconv.Atoi(f.Get("kilometer"))
	a := trip.Antrag{
		Ziel: f.Get("ziel"), Land: f.Get("land"), Ausreise: zeit("ausreise"), Einreise: zeit("einreise"), Projekt: f.Get("projekt"), Zweck: f.Get("zweck"), Adresse: f.Get("adresse"),
		Von: zeit("von"), Bis: zeit("bis"), Kilometer: km,
		Fahrt: rules.Fahrt(f.Get("fahrt")), Naechtigung: rules.Naechtigung(f.Get("naechtigung")),
		Essen: map[string]rules.Essen{}, Privat: map[string]bool{},
	}
	for _, d := range f["privat"] {
		a.Privat[d] = true
	}
	for i, ort := range f["weiter_ort"] {
		ab, err := time.Parse("2006-01-02T15:04", feld("weiter_tag", i)+"T"+feld("weiter_zeit", i))
		if err != nil {
			ab = time.Time{}
		}
		a.Weitere = append(a.Weitere, trip.Etappe{Ab: ab, Ort: ort, Land: feld("weiter_land", i)})
	}
	for _, d := range f["mittag"] {
		a.Essen[d] = rules.Essen{Mittag: true}
	}
	for _, d := range f["abend"] {
		e := a.Essen[d]
		e.Abend = true
		a.Essen[d] = e
	}
	return a, nil
}

func (s *Server) vorschau(w http.ResponseWriter, r *http.Request) {
	a, err := liesAntrag(w, r)
	if err != nil {
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	n, err := s.neuSeite(r.Context(), a, "")
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	sende(w, http.StatusOK, "new", "vorschau", n)
}

func (s *Server) beantrage(w http.ResponseWriter, r *http.Request) {
	a, err := liesAntrag(w, r)
	if err != nil {
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	nr, err := s.Dienst.Beantrage(r.Context(), werFragt(r), a)
	if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
		n, err := s.neuSeite(r.Context(), a, "")
		n.Fehler = "Noch nicht gesendet. " + ef.Text
		zeigeAntrag(w, r, http.StatusUnprocessableEntity, n, err)
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(nr, 0), http.StatusSeeOther)
}

// aenderbar liefert die eigene Reise, solange sich ihre Angaben ändern lassen.
func (s *Server) aenderbar(r *http.Request) (trip.Reise, error) {
	re, err := s.Dienst.Reise(r.Context(), werFragt(r), r.PathValue("nr"))
	switch {
	case err != nil:
	case !trip.DarfBearbeiten(werFragt(r), re):
		err = trip.ErrVerboten
	case !re.Stand.Aenderbar():
		err = trip.ErrStand
	}
	return re, err
}

// aendernSeite zeigt die Eingaben a zur Reise re. Was genehmigt wurde, kommt
// immer aus der gespeicherten Reise.
func (s *Server) aendernSeite(ctx context.Context, re trip.Reise, a trip.Antrag, version int) (neuSeite, error) {
	if re.Stand == trip.Genehmigt {
		a.Ziel, a.Land, a.Projekt, a.Zweck, a.Adresse = re.Ziel, re.Land, re.Projekt, re.Zweck, re.Adresse
	}
	n, err := s.neuSeite(ctx, a, re.Projekt)
	n.Nummer, n.Version, n.Stand = re.Nummer, version, re.Stand
	return n, err
}

func (s *Server) bearbeiten(w http.ResponseWriter, r *http.Request) {
	re, err := s.aenderbar(r)
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	n, err := s.aendernSeite(r.Context(), re, re.Angaben(), len(re.Verlauf))
	zeigeAntrag(w, r, http.StatusOK, n, err)
}

func (s *Server) aendernVorschau(w http.ResponseWriter, r *http.Request) {
	a, err := liesAntrag(w, r)
	if err != nil {
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	re, err := s.aenderbar(r)
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	n, err := s.aendernSeite(r.Context(), re, a, version(r))
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	sende(w, http.StatusOK, "new", "vorschau", n)
}

func (s *Server) aendern(w http.ResponseWriter, r *http.Request) {
	a, err := liesAntrag(w, r)
	if err != nil {
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	nr := r.PathValue("nr")
	err = s.Dienst.Aendere(r.Context(), werFragt(r), nr, a, version(r))
	if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
		re, err := s.aenderbar(r)
		if err != nil {
			fehlerseite(w, r, err)
			return
		}
		n, err := s.aendernSeite(r.Context(), re, a, version(r))
		n.Fehler = "Nicht gespeichert. " + ef.Text
		zeigeAntrag(w, r, http.StatusUnprocessableEntity, n, err)
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(nr, 0), http.StatusSeeOther)
}

func reiseURL(nr string, beleg int64) string {
	u := "/reisen/" + url.PathEscape(nr)
	if beleg > 0 {
		u += fmt.Sprintf("?beleg=%d", beleg)
	}
	return u
}

// belegEingabe hält Beträge als Text, damit Tippfehler stehen bleiben.
type belegEingabe struct {
	Art        trip.Art
	Name       string
	Datum      string
	Ausland    bool
	Waehrung   string
	Kurs       string // nur ein selbst eingetragener
	Positionen []positionEingabe
}

// positionEingabe ist eine Zeile mit Betrag und Umsatzsteuersatz.
type positionEingabe struct {
	Betrag string
	Satz   int    // Promille
	Steuer string // leer = aus Betrag und Satz herausgerechnet
}

// positionsZeile ergänzt, was die Vorlage für eine Zeile braucht.
type positionsZeile struct {
	positionEingabe
	Saetze []int
	Offen  bool
}

// Zeile baut eine Formularzeile. Ohne Angabe ist sie leer.
func (n reiseSeite) Zeile(p ...positionEingabe) positionsZeile {
	z := positionsZeile{Saetze: n.Saetze, Offen: n.Offen}
	if len(p) > 0 {
		z.positionEingabe = p[0]
	}
	return z
}

func euro(c rules.Cent) string { return strings.TrimSuffix(c.String(), " €") }

// neuerBeleg ist die Vorgabe für das leere Formular.
func neuerBeleg(r trip.Reise) belegEingabe {
	erste := trip.Arten[0]
	p := positionEingabe{Satz: erste.Satz}
	if r.Ausland() {
		p.Satz = 0
	}
	return belegEingabe{Art: erste.Art, Datum: r.Von.Format(time.DateOnly), Ausland: r.Ausland(), Waehrung: rules.Euro, Positionen: []positionEingabe{p}}
}

func eingabeAus(b trip.Beleg, r trip.Reise) belegEingabe {
	e := belegEingabe{Art: b.Art, Name: b.Name, Datum: cmp.Or(b.Datum, r.Von.Format(time.DateOnly)), Ausland: b.Ausland, Waehrung: rules.Euro}
	if f := b.Fremd; f != nil {
		e.Waehrung, e.Positionen = f.Waehrung, []positionEingabe{{Betrag: euro(f.Betrag)}}
		if f.VonHand() {
			e.Kurs = f.Kurs.String()
		}
		return e
	}
	for _, p := range b.Positionen {
		x := positionEingabe{Betrag: euro(p.Brutto), Satz: p.Satz}
		if p.Abweichung() != 0 {
			x.Steuer = euro(p.Steuer)
		}
		e.Positionen = append(e.Positionen, x)
	}
	return e
}

// steuerSeite ist die steuerliche Übersicht für den Abrechner.
type steuerSeite struct {
	trip.Steuer
	Reise         trip.Reise
	Hinweise      []string
	OhneVorsteuer bool // Abzug aus Taggeldern ist für diese Reise nicht eingeschaltet
	Offen         bool // Angaben lassen sich ändern
	Version       int
	Belege        []trip.Beleg // mit österreichischer Umsatzsteuer
}

type reiseSeite struct {
	Reise       trip.Reise
	Kacheln     []kachel
	Route       []string
	Fremd       bool // gehört jemand anderem
	Wartet      bool // auf die Genehmigung
	Offen       bool // Belege können erfasst werden
	Aendern     bool // eigener Antrag vor der Genehmigung, auch zum neu Senden
	Entscheiden bool // die angemeldete Person ist am Zug
	Oeffnen     bool // darf die abgeschlossene Prüfung wieder öffnen
	Version     int
	Fehlende    string
	Zuletzt     *hinweis
	Geaendert   []trip.Aenderung // seit der letzten Entscheidung, nur für Abrechner
	Fehler      string
	Gewaehlt    *trip.Beleg
	Foto        *trip.Foto // gewählt, um die Angaben zu ergänzen
	Eingabe     belegEingabe
	Arten       []trip.Kategorie
	Steuer      *steuerSeite // nur für Abrechner
	Saetze      []int
	Waehrungen  []rules.Waehrung
	Beispiele   bool
}

// hinweis ist die Bemerkung zum letzten Schritt, z. B. beim Zurückgeben.
type hinweis struct {
	Person, Bemerkung string
	Abgelehnt         bool
}

func (s *Server) reise(w http.ResponseWriter, r *http.Request) {
	s.zeigeReise(w, r, http.StatusOK, r.URL.Query().Get("beleg"), nil, "")
}

// zeigeReise zeigt eine Reise. eingabe ersetzt nach einem Fehler die
// gespeicherten Angaben im Belegformular.
func (s *Server) zeigeReise(w http.ResponseWriter, r *http.Request, status int, beleg string, eingabe *belegEingabe, fehler string) {
	re, err := s.Dienst.Reise(r.Context(), werFragt(r), r.PathValue("nr"))
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	wer := werFragt(r)
	n := reiseSeite{
		Reise: re, Kacheln: reiseKacheln(re), Route: s.route(re.Antrag), Fehler: fehler, Version: len(re.Verlauf),
		Fremd:       re.Inhaber.ID != wer.ID,
		Wartet:      re.Stand == trip.Beantragt,
		Offen:       re.Stand == trip.Genehmigt && trip.DarfBearbeiten(wer, re),
		Aendern:     re.Stand != trip.Genehmigt && re.Stand.Aenderbar() && trip.DarfBearbeiten(wer, re),
		Entscheiden: (re.Stand == trip.Beantragt || re.Stand == trip.Eingereicht) && trip.DarfEntscheiden(wer, re),
		Oeffnen:     re.Stand == trip.Geprueft && trip.DarfEntscheiden(wer, re),
		Fehlende:    strings.Join(re.Fehlende(), ", "),
		Arten:       trip.Arten, Waehrungen: rules.Waehrungen, Beispiele: s.Beispielbeleg != nil,
	}
	// Einträge ohne Wechsel des Stands sind Änderungen nach dem letzten Schritt.
	i := len(re.Verlauf) - 1
	for i > 0 && re.Verlauf[i-1].Nach == re.Verlauf[i].Nach {
		i--
	}
	if i >= 0 && re.Verlauf[i].Bemerkung != "" {
		e := re.Verlauf[i]
		n.Zuletzt = &hinweis{e.Person, e.Bemerkung, e.Nach == trip.Abgelehnt}
	}
	if id, ok := strings.CutPrefix(beleg, "foto-"); ok && n.Offen {
		if i := slices.IndexFunc(re.Fotos, func(f trip.Foto) bool { return strconv.FormatInt(f.ID, 10) == id }); i >= 0 {
			n.Foto = &re.Fotos[i]
		}
	}
	if beleg != "neu" && n.Foto == nil && len(re.Belege) > 0 {
		i := slices.IndexFunc(re.Belege, func(b trip.Beleg) bool { return strconv.FormatInt(b.ID, 10) == beleg })
		n.Gewaehlt = &re.Belege[max(i, 0)]
	}
	switch {
	case eingabe != nil:
		n.Eingabe = *eingabe
	case n.Gewaehlt != nil:
		n.Eingabe = eingabeAus(*n.Gewaehlt, re)
	default:
		n.Eingabe = neuerBeleg(re)
	}
	n.Saetze = s.Dienst.Steuersaetze(n.Eingabe.Datum)
	if trip.DarfEntscheiden(wer, re) {
		n.Geaendert = re.Geaendert()
		h, err := s.Dienst.Steuerhinweise(r.Context(), wer, re)
		if err != nil {
			fehlerseite(w, r, err)
			return
		}
		n.Steuer = &steuerSeite{Steuer: re.Steuer(), Reise: re, Hinweise: h, Version: n.Version,
			OhneVorsteuer: re.Berechnung.VorsteuerSatz == 0 && !re.Ausland(), Offen: re.Stand == trip.Eingereicht}
		for _, b := range re.Belege {
			if b.Umsatzsteuer() > 0 {
				n.Steuer.Belege = append(n.Steuer.Belege, b)
			}
		}
	}
	zeige(w, r, status, "trip", re.Ziel, n)
}

// route beschreibt die Länderwechsel einer Auslandsreise.
func (s *Server) route(a trip.Antrag) []string {
	if a.Ausreise.IsZero() {
		return nil
	}
	ort := func(ab time.Time, was, ort, land string) string {
		return fmt.Sprintf("%s %s %s (%s)", ab.Format("2.1., 15:04"), was, ort, s.Dienst.Landname(land))
	}
	hin, zurueck := "Grenze, weiter nach", "Grenze, zurück in Österreich"
	if a.Fahrt == rules.Flug {
		hin, zurueck = "Abflug in Österreich nach", "Landung in Österreich"
	}
	l := []string{ort(a.Ausreise, hin, a.Ziel, a.Land)}
	for _, e := range a.Weitere {
		l = append(l, ort(e.Ab, "weiter nach", e.Ort, e.Land))
	}
	return append(l, a.Einreise.Format("2.1., 15:04 ")+zurueck)
}

func reiseKacheln(r trip.Reise) []kachel {
	e := r.Berechnung
	belege := kachel{Name: "Belege", Wert: r.Belegsumme().String(), Zusatz: "noch keine"}
	if n := len(r.Belege); n > 0 {
		belege.Zusatz = anzahl(n, "Beleg", "Belege")
	}
	summe := kachel{Name: "Erstattung", Wert: r.Erstattung().String(), Zusatz: "inklusive Belege", Summe: true}
	switch r.Stand {
	case trip.Beantragt:
		summe.Zusatz = "ohne Belege"
	case trip.Abgelehnt, trip.Zurueckgezogen, trip.Storniert:
		summe.Zusatz = "wird nicht ausbezahlt"
	case trip.Bezahlt:
		summe.Zusatz = "überwiesen"
	}
	if p := r.Steuer().Summe.Pflichtig; p > 0 && !r.Stand.Entfallen() {
		summe.Zusatz = "davon " + p.String() + " steuerpflichtig"
	}
	return []kachel{dauer(e), taggeld(e), {Name: "Nächtigung und Fahrt", Wert: (e.Naechtigung + e.Fahrt).String(), Zusatz: "pauschal"}, belege, summe}
}

func (s *Server) pruefung(w http.ResponseWriter, r *http.Request) {
	l, err := s.Dienst.ZuBearbeiten(r.Context(), werFragt(r))
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, http.StatusOK, "review", "Genehmigen und prüfen", l)
}

// version ist der Stand des Verlaufs, den die Person vor sich hatte.
func version(r *http.Request) int {
	v, err := strconv.Atoi(r.PostFormValue("version"))
	if err != nil {
		return -1 // passt nie
	}
	return v
}

// schritt führt einen Schritt der reisenden Person aus. Scheitert er an der
// Eingabe, steht nicht davor.
func (s *Server) schritt(tu func(context.Context, trip.Benutzer, string, int, string) error, nicht string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		nr := r.PathValue("nr")
		err := tu(r.Context(), werFragt(r), nr, version(r), r.PostFormValue("bemerkung"))
		if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
			s.zeigeReise(w, r, http.StatusUnprocessableEntity, "", nil, nicht+" "+ef.Text)
			return
		}
		if err != nil {
			fehlerseite(w, r, err)
			return
		}
		http.Redirect(w, r, reiseURL(nr, 0), http.StatusSeeOther)
	}
}

func (s *Server) entscheiden(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	nr := r.PathValue("nr")
	err := s.Dienst.Entscheide(r.Context(), werFragt(r), nr, trip.Entscheidung(r.PostFormValue("schritt")), version(r), r.PostFormValue("bemerkung"))
	if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
		s.zeigeReise(w, r, http.StatusUnprocessableEntity, "", nil, ef.Text)
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(nr, 0), http.StatusSeeOther)
}

// steuer speichert die steuerlichen Angaben des Abrechners.
func (s *Server) steuer(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	a := trip.Steuerangaben{PflichtigAb: r.PostForm.Get("pflichtig_ab"), PflichtigNacht: r.PostForm.Has("pflichtig_nacht"), Abzug: map[int64]*bool{}, Version: version(r)}
	// Nicht angehakte Belege überträgt der Browser nicht, daher die ganze Liste.
	for _, x := range r.PostForm["beleg"] {
		id, _ := strconv.ParseInt(x, 10, 64) // 0 gibt es nie
		ja := slices.Contains(r.PostForm["abzug"], x)
		a.Abzug[id] = &ja
	}
	nr := r.PathValue("nr")
	err := s.Dienst.SteuerSpeichern(r.Context(), werFragt(r), nr, a)
	if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
		s.zeigeReise(w, r, http.StatusUnprocessableEntity, "", nil, "Nicht gespeichert. "+ef.Text)
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(nr, 0)+"#steuer", http.StatusSeeOther)
}

type auswertungSeite struct {
	trip.Auswertung
	Monat, Vorher, Nachher, Name string
}

func (s *Server) auswertung(w http.ResponseWriter, r *http.Request) {
	m, err := time.Parse("2006-01", r.URL.Query().Get("monat"))
	if err != nil {
		jetzt := time.Now().In(wien)
		m = time.Date(jetzt.Year(), jetzt.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	n := auswertungSeite{Monat: m.Format("2006-01"), Vorher: m.AddDate(0, -1, 0).Format("2006-01"), Nachher: m.AddDate(0, 1, 0).Format("2006-01"),
		Name: fmt.Sprintf("%s %d", monate[m.Month()-1], m.Year())}
	if n.Auswertung, err = s.Dienst.Auswertung(r.Context(), werFragt(r), n.Monat); err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, http.StatusOK, "report", "Auswertung "+n.Name, n)
}

// liesBeleg übernimmt das Belegformular. Die Eingabe kommt auch bei einem
// Fehler zurück, damit sie stehen bleibt.
func liesBeleg(r *http.Request) (trip.Beleg, belegEingabe, error) {
	if err := r.ParseForm(); err != nil {
		return trip.Beleg{}, belegEingabe{}, err
	}
	f := r.PostForm
	if r.MultipartForm != nil {
		f = r.MultipartForm.Value
	}
	e := belegEingabe{Art: trip.Art(f.Get("art")), Name: f.Get("bezeichnung"), Datum: f.Get("datum"), Ausland: f.Has("ausland"),
		Waehrung: cmp.Or(f.Get("waehrung"), rules.Euro), Kurs: strings.TrimSpace(f.Get("kurs"))}
	b := trip.Beleg{Art: e.Art, Name: e.Name, Datum: e.Datum, Ausland: e.Ausland}
	var fehler error
	lies := rules.LiesBetrag
	if e.Waehrung != rules.Euro {
		e.Ausland, b.Ausland, b.Fremd, lies = true, true, &trip.Fremdbetrag{Waehrung: e.Waehrung}, rules.LiesFremdbetrag
		if e.Kurs != "" {
			b.Fremd.Kurs, fehler = rules.LiesKurs(e.Kurs)
		}
	}
	for i, betrag := range f["betrag"] {
		x := positionEingabe{Betrag: betrag, Satz: -1} // -1 wird vom Dienst beanstandet
		if l := f["satz"]; i < len(l) {
			if n, err := strconv.Atoi(l[i]); err == nil {
				x.Satz = n
			}
		}
		if l := f["ust"]; i < len(l) {
			x.Steuer = strings.TrimSpace(l[i])
		}
		e.Positionen = append(e.Positionen, x)
		p := trip.Position{Satz: x.Satz}
		var err error
		if p.Brutto, err = lies(x.Betrag); err != nil {
			fehler = cmp.Or(fehler, err)
			continue
		}
		if b.Fremd != nil { // umgerechnet wird die Summe
			b.Fremd.Betrag += p.Brutto
			continue
		}
		if x.Steuer != "" && !e.Ausland {
			if p.Steuer, err = rules.LiesBetrag(x.Steuer); err != nil {
				fehler = cmp.Or(fehler, err)
			}
		} else if x.Satz > 0 {
			p.Steuer = rules.Enthalten(p.Brutto, x.Satz)
		}
		b.Positionen = append(b.Positionen, p)
	}
	if len(e.Positionen) == 0 {
		e.Positionen = []positionEingabe{{}}
	}
	return b, e, fehler
}

const zuGross = "Die Datei ist zu groß, höchstens 10 MB sind möglich."

func (s *Server) belegNeu(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDatei+(64<<10))
	if err := r.ParseMultipartForm(maxDatei); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			s.zeigeReise(w, r, http.StatusRequestEntityTooLarge, "neu", nil, zuGross)
			return
		}
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	b, eingabe, err := liesBeleg(r)
	var datei []byte
	if err == nil {
		datei, err = liesDatei(r)
	}
	var id int64
	if err == nil {
		id, err = s.Dienst.BelegHinzufuegen(r.Context(), werFragt(r), r.PathValue("nr"), b, datei)
	}
	s.nachBeleg(w, r, err, id, "neu", eingabe)
}

func liesDatei(r *http.Request) ([]byte, error) {
	// Die Seite am Handy hat zwei Felder, eines davon bleibt leer.
	for _, kopf := range r.MultipartForm.File["datei"] {
		if kopf.Size == 0 {
			continue
		}
		d, err := kopf.Open()
		if err != nil {
			return nil, err
		}
		defer d.Close()
		return io.ReadAll(d)
	}
	return nil, rules.Eingabefehler{Text: "Bitte ein Foto oder PDF auswählen."}
}

// nachBeleg leitet nach Erfolg weiter oder zeigt das Formular mit dem Fehler.
func (s *Server) nachBeleg(w http.ResponseWriter, r *http.Request, err error, id int64, auswahl string, e belegEingabe) {
	if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
		s.zeigeReise(w, r, http.StatusUnprocessableEntity, auswahl, &e, "Nicht gespeichert. "+ef.Text)
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(r.PathValue("nr"), id), http.StatusSeeOther)
}

func belegID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64) // 0 gibt es nie
	return id
}

func (s *Server) belegAendern(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	b, eingabe, err := liesBeleg(r)
	b.ID = belegID(r)
	if err == nil {
		err = s.Dienst.BelegAendern(r.Context(), werFragt(r), r.PathValue("nr"), b)
	}
	s.nachBeleg(w, r, err, b.ID, r.PathValue("id"), eingabe)
}

func (s *Server) belegLoeschen(w http.ResponseWriter, r *http.Request) {
	s.nachBeleg(w, r, s.Dienst.BelegLoeschen(r.Context(), werFragt(r), r.PathValue("nr"), belegID(r)), 0, "", belegEingabe{})
}

func (s *Server) beispielbeleg(w http.ResponseWriter, r *http.Request) {
	id, err := s.Beispielbeleg(r.Context(), werFragt(r), r.PathValue("nr"))
	s.nachBeleg(w, r, err, id, "", belegEingabe{})
}

func (s *Server) belegDatei(w http.ResponseWriter, r *http.Request) {
	typ, datei, err := s.Dienst.BelegDatei(r.Context(), werFragt(r), r.PathValue("nr"), belegID(r))
	sendeDatei(w, r, typ, datei, err)
}

func sendeDatei(w http.ResponseWriter, r *http.Request, typ string, datei []byte, err error) {
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	// Der PDF-Betrachter des Browsers verträgt keine strengere Richtlinie.
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Length", strconv.Itoa(len(datei)))
	w.Write(datei)
}
