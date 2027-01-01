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

	"github.com/Noschvie/reikos/internal/anmeldung"
	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
)

//go:embed static
var statisch embed.FS

//go:embed vorlagen
var vorlagenDateien embed.FS

const maxDatei = 10 << 20

var vorlagen = ladeVorlagen("anmelden", "liste", "neu", "pruefung", "reise", "fehlerseite")

func ladeVorlagen(namen ...string) map[string]*template.Template {
	m := map[string]*template.Template{}
	for _, n := range namen {
		m[n] = template.Must(template.New(n).Funcs(hilfen).ParseFS(vorlagenDateien, "vorlagen/rahmen.html", "vorlagen/"+n+".html"))
	}
	return m
}

// Server beantwortet alle Anfragen.
type Server struct {
	// Dienst führt die Schritte aus.
	Dienst *reise.Dienst
	// Anmeldung stellt fest, wer anfragt.
	Anmeldung *anmeldung.Dienst
	// SichereCookies verlangt HTTPS für das Sitzungscookie.
	SichereCookies bool
	// NachAnmeldung wird, falls gesetzt, nach jeder Anmeldung aufgerufen.
	NachAnmeldung func(context.Context, reise.Benutzer) error
	// Gesund prüft, ob die Datenbank antwortet.
	Gesund func(context.Context) error
	// Beispielbeleg legt einen Musterbeleg an. nil blendet den Knopf aus.
	Beispielbeleg func(ctx context.Context, b reise.Benutzer, nummer string) (int64, error)
}

// Handler verbindet Adressen und Funktionen.
func (s *Server) Handler() http.Handler {
	// Alles in m verlangt eine Anmeldung, auch später ergänzte Adressen.
	m := http.NewServeMux()
	m.Handle("GET /{$}", http.RedirectHandler("/reisen", http.StatusSeeOther))
	m.HandleFunc("GET /reisen", s.liste)
	m.HandleFunc("GET /reisen/neu", s.neu)
	m.HandleFunc("POST /reisen/vorschau", s.vorschau)
	m.HandleFunc("POST /reisen", s.beantrage)
	m.HandleFunc("GET /reisen/{nr}", s.reise)
	m.HandleFunc("POST /reisen/{nr}/einreichen", s.einreichen)
	m.HandleFunc("POST /reisen/{nr}/entscheidung", s.entscheiden)
	m.HandleFunc("POST /reisen/{nr}/belege", s.belegNeu)
	m.HandleFunc("POST /reisen/{nr}/belege/{id}", s.belegAendern)
	m.HandleFunc("POST /reisen/{nr}/belege/{id}/loeschen", s.belegLoeschen)
	m.HandleFunc("GET /reisen/{nr}/belege/{id}/datei", s.belegDatei)
	m.HandleFunc("GET /pruefung", s.pruefung)
	if s.Beispielbeleg != nil {
		m.HandleFunc("POST /reisen/{nr}/beispielbeleg", s.beispielbeleg)
	}

	offen := http.NewServeMux()
	offen.Handle("GET /static/", http.FileServerFS(statisch))
	offen.HandleFunc("GET /gesund", s.gesund)
	offen.HandleFunc("GET /anmelden", s.anmeldeseite)
	offen.HandleFunc("POST /anmelden", s.anmelden)
	offen.HandleFunc("POST /abmelden", s.abmelden)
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
	wer, _ := r.Context().Value(benutzerSchluessel{}).(reise.Benutzer)
	sende(w, status, seite, "rahmen", map[string]any{
		"Seite": seite, "Titel": titel, "Inhalt": inhalt, "Dunkel": err == nil && c.Value == "dunkel",
		"Wer": wer, "Prueft": wer.Rolle == reise.Abrechner,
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
	case errors.Is(err, reise.ErrNichtGefunden):
		status, text = http.StatusNotFound, "Das gibt es nicht (mehr)."
	case errors.Is(err, reise.ErrStand):
		status, text = http.StatusConflict, "Die Reise hat sich inzwischen geändert. Bitte öffne sie neu."
	case errors.Is(err, reise.ErrVerboten):
		status, text = http.StatusForbidden, "Dafür fehlt dir die Berechtigung."
	default:
		slog.Error("Anfrage", "pfad", r.URL.Path, "fehler", err)
	}
	zeige(w, r, status, "fehlerseite", "Fehler", text)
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
	zeige(w, r, http.StatusOK, "liste", "Meine Reisen", l)
}

type kachel struct {
	Name, Wert, Zusatz string
	Summe              bool
}

type option struct {
	Wert, Name string
	Gewaehlt   bool
}

type neuSeite struct {
	Antrag        reise.Antrag
	Ergebnis      regeln.Ergebnis
	Gerechnet     bool
	Fehler        string
	Kacheln       []kachel
	Vorschlaege   []reise.Ziel
	Regionen      []region
	AusreiseTag   string
	EinreiseTag   string
	Projekte      []string
	Fahrten       []option
	Naechtigungen []option
}

type region struct {
	Name    string
	Laender []regeln.Land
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
	reise.Etappe
	Wahl landwahl
}

// Zeile baut eine Formularzeile. Ohne Angabe ist sie leer.
func (n neuSeite) Zeile(e ...reise.Etappe) etappenZeile {
	var z etappenZeile
	if len(e) > 0 {
		z.Etappe = e[0]
	}
	z.Wahl = n.Wahl("", "weiter_land", z.Land)
	return z
}

// neuSeite rechnet den Antrag durch und stellt alles für die Anzeige zusammen.
func (s *Server) neuSeite(a reise.Antrag) neuSeite {
	n := neuSeite{Antrag: a, Projekte: reise.Projekte, Vorschlaege: slices.Clone(reise.Ziele)}
	for _, l := range s.Dienst.Laender() {
		if i := len(n.Regionen) - 1; i < 0 || n.Regionen[i].Name != l.Region {
			n.Regionen = append(n.Regionen, region{Name: l.Region})
		}
		letzte := &n.Regionen[len(n.Regionen)-1]
		letzte.Laender = append(letzte.Laender, l)
		for _, ort := range l.Orte {
			n.Vorschlaege = append(n.Vorschlaege, reise.Ziel{Ort: ort, Land: l.Schluessel})
		}
	}
	// Meist liegt die Grenze am ersten und am letzten Reisetag.
	n.AusreiseTag = format("2006-01-02")(cmp.Or(a.Ausreise, a.Von))
	n.EinreiseTag = format("2006-01-02")(cmp.Or(a.Einreise, a.Bis))
	for _, f := range []option{{Wert: string(regeln.Bahn), Name: "Bahn"}, {Wert: string(regeln.Flug), Name: "Flug"}, {Wert: string(regeln.Privatauto), Name: "Privatauto"}, {Wert: string(regeln.Dienstwagen), Name: "Dienstwagen"}} {
		f.Gewaehlt = f.Wert == string(a.Fahrt)
		n.Fahrten = append(n.Fahrten, f)
	}
	for _, f := range []option{{Wert: string(regeln.Hotel), Name: "Hotel mit Beleg"}, {Wert: string(regeln.Pauschale), Name: "Pauschale"}, {Wert: string(regeln.Gestellt), Name: "Quartier gestellt"}} {
		f.Gewaehlt = f.Wert == string(a.Naechtigung)
		n.Naechtigungen = append(n.Naechtigungen, f)
	}
	e, err := s.Dienst.Berechne(a)
	n.Ergebnis, n.Gerechnet = e, err == nil
	if err != nil {
		n.Fehler = err.Error()
	}
	n.Kacheln = antragKacheln(a, e, n.Gerechnet)
	return n
}

func antragKacheln(a reise.Antrag, e regeln.Ergebnis, ok bool) []kachel {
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
	case a.Naechtigung == regeln.Pauschale && e.NachtSatz == 0:
		nacht.Zusatz = "je Nacht nach Land"
	case a.Naechtigung == regeln.Pauschale:
		nacht.Zusatz = e.NachtSatz.String() + " je Nacht"
	case a.Naechtigung == regeln.Hotel:
		nacht.Wert, nacht.Zusatz = "Beleg", "Hotelrechnung, keine Pauschale"
		offen = append(offen, "Hotel")
	}
	fahrt := kachel{Name: "Fahrt", Wert: e.Fahrt.String(), Zusatz: "Dienstwagen"}
	switch a.Fahrt {
	case regeln.Privatauto:
		fahrt.Zusatz = fmt.Sprintf("%d km zu %s", a.Kilometer, e.KMSatz)
	case regeln.Bahn:
		fahrt.Wert, fahrt.Zusatz = "Beleg", "Ticket hochladen"
		offen = append(offen, "Bahn")
	case regeln.Flug:
		fahrt.Wert, fahrt.Zusatz = "Beleg", "Ticket hochladen"
		offen = append(offen, "Flug")
	}
	summe := kachel{Name: "Pauschalen gesamt", Wert: e.Pauschalen().String(), Zusatz: "keine Belege nötig", Summe: true}
	if len(offen) > 0 {
		summe.Zusatz = "dazu " + strings.Join(offen, " und ") + " laut Beleg"
	}
	return []kachel{dauer(e), taggeld(e), nacht, fahrt, summe}
}

func dauer(e regeln.Ergebnis) kachel {
	k := kachel{Name: "Dauer", Wert: anzahl(len(e.Tage), "Tag", "Tage"), Zusatz: "keine Nächtigung"}
	if e.Naechte > 0 {
		k.Zusatz = anzahl(e.Naechte, "Nacht", "Nächte")
	}
	return k
}

func taggeld(e regeln.Ergebnis) kachel {
	k := kachel{Name: "Taggeld", Wert: e.Taggeld.String(), Zusatz: e.TagSatz.String() + " je vollem Tag"}
	if e.TagSatz == 0 {
		k.Zusatz = "mehrere Sätze, siehe Tagesplan"
		if e.Taggeld == 0 {
			k.Zusatz = "erst ab mehr als 3 Stunden"
		}
	}
	return k
}

func (s *Server) neu(w http.ResponseWriter, r *http.Request) {
	// Vorschlag: nächste Woche Montag bis Mittwoch.
	jetzt := time.Now()
	mo := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day(), 0, 0, 0, 0, time.UTC)
	mo = mo.AddDate(0, 0, 7-(int(mo.Weekday())+6)%7)
	zeige(w, r, http.StatusOK, "neu", "Neue Reise", s.neuSeite(reise.Antrag{
		Ziel: reise.Ziele[0].Ort, Land: reise.Ziele[0].Land, Projekt: reise.Projekte[0], Kilometer: reise.Ziele[0].Kilometer,
		Von: mo.Add(7*time.Hour + 30*time.Minute), Bis: mo.AddDate(0, 0, 2).Add(15 * time.Hour),
		Fahrt: regeln.Bahn, Naechtigung: regeln.Hotel,
	}))
}

// liesAntrag übernimmt die Formularfelder. Unlesbare Zeiten bleiben leer und
// werden vom Regelwerk beanstandet.
func liesAntrag(w http.ResponseWriter, r *http.Request) (reise.Antrag, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		return reise.Antrag{}, err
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
	a := reise.Antrag{
		Ziel: f.Get("ziel"), Land: f.Get("land"), Ausreise: zeit("ausreise"), Einreise: zeit("einreise"), Projekt: f.Get("projekt"), Zweck: f.Get("zweck"), Adresse: f.Get("adresse"),
		Von: zeit("von"), Bis: zeit("bis"), Kilometer: km,
		Fahrt: regeln.Fahrt(f.Get("fahrt")), Naechtigung: regeln.Naechtigung(f.Get("naechtigung")),
		Essen: map[string]regeln.Essen{},
	}
	for i, ort := range f["weiter_ort"] {
		ab, err := time.Parse("2006-01-02T15:04", feld("weiter_tag", i)+"T"+feld("weiter_zeit", i))
		if err != nil {
			ab = time.Time{}
		}
		a.Weitere = append(a.Weitere, reise.Etappe{Ab: ab, Ort: ort, Land: feld("weiter_land", i)})
	}
	for _, d := range f["mittag"] {
		a.Essen[d] = regeln.Essen{Mittag: true}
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
	sende(w, http.StatusOK, "neu", "vorschau", s.neuSeite(a))
}

func (s *Server) beantrage(w http.ResponseWriter, r *http.Request) {
	a, err := liesAntrag(w, r)
	if err != nil {
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	nr, err := s.Dienst.Beantrage(r.Context(), werFragt(r), a)
	if ef, ok := errors.AsType[regeln.Eingabefehler](err); ok {
		n := s.neuSeite(a)
		n.Fehler = "Noch nicht gesendet. " + ef.Text
		zeige(w, r, http.StatusUnprocessableEntity, "neu", "Neue Reise", n)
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

// belegEingabe hält den Betrag als Text, damit Tippfehler stehen bleiben.
type belegEingabe struct {
	Art    reise.Art
	Name   string
	Betrag string
	Steuer int
}

type reiseSeite struct {
	Reise       reise.Reise
	Kacheln     []kachel
	Route       []string
	Fremd       bool // gehört jemand anderem
	Wartet      bool // auf die Genehmigung
	Offen       bool // Belege können erfasst werden
	Entscheiden bool // die angemeldete Person ist am Zug
	Version     int
	Fehlende    string
	Zuletzt     *hinweis
	Fehler      string
	Gewaehlt    *reise.Beleg
	Eingabe     belegEingabe
	Arten       any
	Saetze      []int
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
		Wartet:      re.Stand == reise.Beantragt,
		Offen:       re.Stand == reise.Genehmigt && reise.DarfBearbeiten(wer, re),
		Entscheiden: (re.Stand == reise.Beantragt || re.Stand == reise.Eingereicht) && reise.DarfEntscheiden(wer, re),
		Fehlende:    strings.Join(re.Fehlende(), ", "),
		Arten:       reise.Arten, Saetze: reise.Steuersaetze, Beispiele: s.Beispielbeleg != nil,
	}
	if i := len(re.Verlauf) - 1; i >= 0 && re.Verlauf[i].Bemerkung != "" {
		e := re.Verlauf[i]
		n.Zuletzt = &hinweis{e.Person, e.Bemerkung, e.Nach == reise.Abgelehnt}
	}
	if beleg != "neu" && len(re.Belege) > 0 {
		i := slices.IndexFunc(re.Belege, func(b reise.Beleg) bool { return strconv.FormatInt(b.ID, 10) == beleg })
		n.Gewaehlt = &re.Belege[max(i, 0)]
	}
	switch {
	case eingabe != nil:
		n.Eingabe = *eingabe
	case n.Gewaehlt != nil:
		g := n.Gewaehlt
		n.Eingabe = belegEingabe{g.Art, g.Name, strings.TrimSuffix(g.Betrag.String(), " €"), g.Steuer}
	case !re.Ausland():
		n.Eingabe.Steuer = 10
	}
	zeige(w, r, status, "reise", re.Ziel, n)
}

// route beschreibt die Länderwechsel einer Auslandsreise.
func (s *Server) route(a reise.Antrag) []string {
	if a.Ausreise.IsZero() {
		return nil
	}
	ort := func(ab time.Time, was, ort, land string) string {
		return fmt.Sprintf("%s %s %s (%s)", ab.Format("2.1., 15:04"), was, ort, s.Dienst.Landname(land))
	}
	hin, zurueck := "Grenze, weiter nach", "Grenze, zurück in Österreich"
	if a.Fahrt == regeln.Flug {
		hin, zurueck = "Abflug in Österreich nach", "Landung in Österreich"
	}
	l := []string{ort(a.Ausreise, hin, a.Ziel, a.Land)}
	for _, e := range a.Weitere {
		l = append(l, ort(e.Ab, "weiter nach", e.Ort, e.Land))
	}
	return append(l, a.Einreise.Format("2.1., 15:04 ")+zurueck)
}

func reiseKacheln(r reise.Reise) []kachel {
	e := r.Berechnung
	belege := kachel{Name: "Belege", Wert: r.Belegsumme().String(), Zusatz: "noch keine"}
	if n := len(r.Belege); n > 0 {
		belege.Zusatz = anzahl(n, "Beleg", "Belege")
	}
	summe := kachel{Name: "Erstattung", Wert: r.Erstattung().String(), Zusatz: "inklusive Belege", Summe: true}
	switch r.Stand {
	case reise.Beantragt, reise.Abgelehnt:
		summe.Zusatz = "ohne Belege"
	case reise.Bezahlt:
		summe.Zusatz = "überwiesen"
	}
	return []kachel{dauer(e), taggeld(e), {Name: "Nächtigung und Fahrt", Wert: (e.Naechtigung + e.Fahrt).String(), Zusatz: "pauschal"}, belege, summe}
}

func (s *Server) pruefung(w http.ResponseWriter, r *http.Request) {
	l, err := s.Dienst.ZuBearbeiten(r.Context(), werFragt(r))
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, http.StatusOK, "pruefung", "Genehmigen und prüfen", l)
}

// version ist der Stand des Verlaufs, den die Person vor sich hatte.
func version(r *http.Request) int {
	v, err := strconv.Atoi(r.PostFormValue("version"))
	if err != nil {
		return -1 // passt nie
	}
	return v
}

func (s *Server) einreichen(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	nr := r.PathValue("nr")
	if err := s.Dienst.ReicheEin(r.Context(), werFragt(r), nr, version(r)); err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(nr, 0), http.StatusSeeOther)
}

func (s *Server) entscheiden(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	nr := r.PathValue("nr")
	err := s.Dienst.Entscheide(r.Context(), werFragt(r), nr, reise.Entscheidung(r.PostFormValue("schritt")), version(r), r.PostFormValue("bemerkung"))
	if ef, ok := errors.AsType[regeln.Eingabefehler](err); ok {
		s.zeigeReise(w, r, http.StatusUnprocessableEntity, "", nil, ef.Text)
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(nr, 0), http.StatusSeeOther)
}

func liesBeleg(r *http.Request) (reise.Beleg, belegEingabe, error) {
	steuer, err := strconv.Atoi(r.PostFormValue("steuer"))
	if err != nil {
		steuer = -1 // wird vom Dienst beanstandet
	}
	e := belegEingabe{reise.Art(r.PostFormValue("art")), r.PostFormValue("bezeichnung"), r.PostFormValue("betrag"), steuer}
	c, err := liesBetrag(e.Betrag)
	return reise.Beleg{Art: e.Art, Name: e.Name, Betrag: c, Steuer: steuer}, e, err
}

func (s *Server) belegNeu(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDatei+(64<<10))
	const zuGross = "Die Datei ist zu groß, höchstens 10 MB sind möglich."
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
	d, kopf, err := r.FormFile("datei")
	if err != nil || kopf.Size == 0 {
		return nil, regeln.Eingabefehler{Text: "Bitte ein Foto oder PDF auswählen."}
	}
	defer d.Close()
	return io.ReadAll(d)
}

// nachBeleg leitet nach Erfolg weiter oder zeigt das Formular mit dem Fehler.
func (s *Server) nachBeleg(w http.ResponseWriter, r *http.Request, err error, id int64, auswahl string, e belegEingabe) {
	if ef, ok := errors.AsType[regeln.Eingabefehler](err); ok {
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
