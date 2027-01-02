// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// handySeite zeigt am PC den QR-Code und was vom Handy ankommt.
type handySeite struct {
	Reise    trip.Reise
	Link     string
	Code     qrBild
	Sekunden int // bis zum Ablauf
	Ablauf   time.Time
	Lokal    bool // die Adresse gilt nur auf diesem PC
}

// qrBild ist ein QR-Code als Pfad für SVG, samt hellem Rand.
type qrBild struct {
	Seite int
	Pfad  string
}

func zeichneQR(text string) (qrBild, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return qrBild{}, err
	}
	const rand = 4 // so breit verlangt es die Norm
	var p strings.Builder
	for y := range c.Size {
		for x := range c.Size {
			if c.Black(x, y) {
				fmt.Fprintf(&p, "M%d %dh1v1h-1z", x+rand, y+rand)
			}
		}
	}
	return qrBild{c.Size + 2*rand, p.String()}, nil
}

// basis liefert die Adresse für den QR-Code. Eine eingestellte geht vor, außer
// sie zeigt auf den eigenen Rechner: Das Handy käme damit nie an.
func (s *Server) basis(r *http.Request) (adresse string, lokal bool) {
	if u, err := url.Parse(s.Basis); err == nil && u.Host != "" && !eigenerRechner(u.Hostname()) {
		return s.Basis, false
	}
	u := url.URL{Scheme: "http", Host: r.Host}
	if s.SichereCookies {
		u.Scheme = "https"
	}
	return u.String(), eigenerRechner(u.Hostname())
}

func eigenerRechner(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

// handy erzeugt einen QR-Code. Die Seite ist die einzige Stelle, an der der
// Schlüssel steht, gespeichert wird nur sein Hashwert.
func (s *Server) handy(w http.ResponseWriter, r *http.Request) {
	schluessel, z, err := s.Dienst.OeffneZugang(r.Context(), werFragt(r), r.PathValue("nr"))
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	n := handySeite{Ablauf: z.Ablauf, Sekunden: int(time.Until(z.Ablauf).Seconds())}
	n.Link, n.Lokal = s.basis(r)
	n.Link += "/handy/" + schluessel
	if n.Code, err = zeichneQR(n.Link); err == nil {
		n.Reise, err = s.Dienst.Reise(r.Context(), werFragt(r), z.Nummer)
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, http.StatusOK, "phone", "Mit dem Handy fotografieren", n)
}

func (s *Server) handyBeenden(w http.ResponseWriter, r *http.Request) {
	nr := r.PathValue("nr")
	if err := s.Dienst.BeendeZugang(r.Context(), werFragt(r), nr); err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, reiseURL(nr, 0), http.StatusSeeOther)
}

// fotos liefert nur die Liste, das Skript lädt sie laufend nach.
func (s *Server) fotos(w http.ResponseWriter, r *http.Request) {
	re, err := s.Dienst.Reise(r.Context(), werFragt(r), r.PathValue("nr"))
	if err == nil && !trip.DarfBearbeiten(werFragt(r), re) {
		err = trip.ErrVerboten
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	sende(w, http.StatusOK, "phone", "eingang", re)
}

func (s *Server) fotoErfassen(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	b, eingabe, err := liesBeleg(r)
	var id int64
	if err == nil {
		id, err = s.Dienst.BelegAusFoto(r.Context(), werFragt(r), r.PathValue("nr"), belegID(r), b)
	}
	s.nachBeleg(w, r, err, id, "foto-"+r.PathValue("id"), eingabe)
}

func (s *Server) fotoLoeschen(w http.ResponseWriter, r *http.Request) {
	s.nachBeleg(w, r, s.Dienst.FotoLoeschen(r.Context(), werFragt(r), r.PathValue("nr"), belegID(r)), 0, "", belegEingabe{})
}

func (s *Server) fotoDatei(w http.ResponseWriter, r *http.Request) {
	typ, datei, err := s.Dienst.FotoDatei(r.Context(), werFragt(r), r.PathValue("nr"), belegID(r))
	sendeDatei(w, r, typ, datei, err)
}

// hochladeSeite sieht, wer den QR-Code öffnet. Von der Reise steht hier nur
// die Nummer.
type hochladeSeite struct {
	Nummer     string
	Ablauf     time.Time
	Angekommen bool
	Fehler     string
}

func (s *Server) zeigeHochladen(w http.ResponseWriter, r *http.Request, status int, z trip.Zugang, fehler string) {
	zeige(w, r, status, "upload", "Beleg hochladen", hochladeSeite{z.Nummer, z.Ablauf, fehler == "" && r.URL.Query().Has("angekommen"), fehler})
}

// zugang prüft den Schlüssel aus der Adresse und zeigt sonst, warum es nicht
// weitergeht.
func (s *Server) zugang(w http.ResponseWriter, r *http.Request) (trip.Zugang, bool) {
	z, err := s.Dienst.Zugang(r.Context(), r.PathValue("schluessel"))
	if err != nil {
		s.hochladefehler(w, r, z, err)
	}
	return z, err == nil
}

func (s *Server) hochladefehler(w http.ResponseWriter, r *http.Request, z trip.Zugang, err error) {
	if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
		s.zeigeHochladen(w, r, http.StatusUnprocessableEntity, z, "Nicht hochgeladen. "+ef.Text)
		return
	}
	if errors.Is(err, trip.ErrKeinZugang) {
		s.zeigeHochladen(w, r, http.StatusGone, trip.Zugang{}, "Dieser QR-Code gilt nicht mehr. Bitte am PC bei der Reise einen neuen anzeigen.")
		return
	}
	fehlerseite(w, r, err)
}

func (s *Server) hochladeseite(w http.ResponseWriter, r *http.Request) {
	if z, ok := s.zugang(w, r); ok {
		s.zeigeHochladen(w, r, http.StatusOK, z, "")
	}
}

func (s *Server) hochladen(w http.ResponseWriter, r *http.Request) {
	// Ohne gültigen Schlüssel wird die Datei gar nicht erst gelesen.
	z, ok := s.zugang(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDatei+(64<<10))
	if err := r.ParseMultipartForm(maxDatei); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			s.zeigeHochladen(w, r, http.StatusRequestEntityTooLarge, z, zuGross)
			return
		}
		http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	schluessel := r.PathValue("schluessel")
	datei, err := liesDatei(r)
	if err == nil {
		err = s.Dienst.FotoHinzufuegen(r.Context(), schluessel, datei)
	}
	if err != nil {
		s.hochladefehler(w, r, z, err)
		return
	}
	http.Redirect(w, r, "/handy/"+url.PathEscape(schluessel)+"?angekommen", http.StatusSeeOther)
}
