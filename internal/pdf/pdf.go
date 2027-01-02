// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package pdf setzt eine Abrechnung samt Belegen als PDF. Das Aussehen von
// Kopf- und Fußzeile kommt aus dem Auftritt. Woher die Angaben stammen, weiß
// das Paket nicht.
package pdf

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"codeberg.org/go-pdf/fpdf"
)

// Dokument ist der Inhalt einer Abrechnung, fertig formuliert.
type Dokument struct {
	Art      string // steht oben rechts auf jeder Seite
	Nummer   string
	Titel    string
	Warnung  string // z. B. solange die Prüfung fehlt
	Angaben  []Angabe
	Tabellen []Tabelle
	Belege   []Beleg
	Erstellt time.Time // Ortszeit
}

// Angabe ist eine Zeile mit Bezeichnung und Wert.
type Angabe struct{ Name, Wert string }

// Spalte einer Tabelle. Breite ist der Anteil an der Seitenbreite.
type Spalte struct {
	Name   string
	Breite float64
	Rechts bool
	letzte bool
}

// platz ist die Breite für Text, mit Abstand zur nächsten Spalte.
func (p Spalte) platz() float64 {
	if p.letzte {
		return p.Breite * breite
	}
	return p.Breite*breite - 2
}

// Zeile einer Tabelle. Zusatz steht klein darunter.
type Zeile struct {
	Zellen []string
	Zusatz []string
	Summe  bool
}

// Tabelle mit Überschrift.
type Tabelle struct {
	Titel    string
	Spalten  []Spalte
	Zeilen   []Zeile
	Fussnote []string
}

// Beleg ist ein Foto oder PDF, das hinten angefügt wird.
type Beleg struct {
	Titel   string
	Angaben string
	Typ     string
	Datei   func() ([]byte, error)
}

// Maße in Millimetern, A4 hoch.
const (
	links, rechts  = 20.0, 190.0
	breite         = rechts - links
	oben, unten    = 38.0, 268.0 // Bereich für den Inhalt
	logoB, logoH   = 55.0, 15.0
	punkt          = 72 / 25.4
	seitenhoehe    = 297.0
	schrift        = "haus"
	zeilenabstand  = 4.6
	zellenabstand  = 1.5
	kleinerAbstand = 3.7
)

var (
	dunkel = farbe{24, 32, 44}
	grau   = farbe{92, 102, 117}
	linie  = farbe{214, 219, 226}
)

type satz struct {
	*fpdf.Fpdf
	a      Auftritt
	d      Dokument
	seiten int
}

// Erzeuge setzt das ganze PDF.
func (a Auftritt) Erzeuge(ctx context.Context, d Dokument) (_ []byte, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("PDF setzen: %v", p)
		}
	}()
	var l []anlage
	for _, b := range d.Belege {
		x, err := bereiteVor(ctx, b)
		if err != nil {
			return nil, err
		}
		l = append(l, x)
	}
	// Der erste Durchgang zählt nur die Seiten für "Seite 2 von 5".
	s, _ := a.setze(d, l, 0)
	s, ein := a.setze(d, l, s.PageCount())
	var b bytes.Buffer
	if err := s.Output(&b); err != nil {
		return nil, err
	}
	if len(ein) == 0 {
		return b.Bytes(), ctx.Err()
	}
	return fuegeEin(ctx, b.Bytes(), ein)
}

func neu(a Auftritt) *satz {
	s := &satz{Fpdf: fpdf.New("P", "mm", "A4", ""), a: a}
	s.AddUTF8FontFromBytes(schrift, "", a.normal)
	s.AddUTF8FontFromBytes(schrift, "B", a.fett)
	s.SetMargins(links, oben, 210-rechts)
	s.SetAutoPageBreak(false, 0)
	s.SetCellMargin(0)
	return s
}

func leereSeiten(n int) []byte {
	p := fpdf.New("P", "mm", "A4", "")
	for range n {
		p.AddPage()
	}
	var b bytes.Buffer
	p.Output(&b)
	return b.Bytes()
}

func (a Auftritt) setze(d Dokument, l []anlage, seiten int) (*satz, []einfuegung) {
	s := neu(a)
	s.d, s.seiten = d, seiten
	s.SetTitle(sauber(d.Art+" "+d.Nummer), true)
	s.SetAuthor(a.Firma, true)
	s.SetCreator("reikos", true)
	s.SetLang("de-AT")
	s.SetCreationDate(d.Erstellt)
	s.SetHeaderFunc(s.kopf)
	s.SetFooterFunc(s.fuss)
	s.AddPage()
	s.deckblatt()
	for _, t := range d.Tabellen {
		s.tabelle(t)
	}
	var ein []einfuegung
	for i, x := range l {
		ein = append(ein, s.beleg(i, x, seiten == 0)...)
	}
	return s, ein
}

func (s *satz) text(stil string, groesse float64, f farbe) {
	s.SetFont(schrift, stil, groesse)
	s.SetTextColor(f[0], f[1], f[2])
}

// zeile schreibt eine Zeile und kürzt, was nicht hineinpasst.
func (s *satz) zeile(x, y, b float64, t, wo string) {
	t = sauber(t)
	if s.GetStringWidth(t) > b {
		r := []rune(t)
		for len(r) > 0 && s.GetStringWidth(string(r)+"…") > b {
			r = r[:len(r)-1]
		}
		t = string(r) + "…"
	}
	s.SetXY(x, y)
	s.CellFormat(b, zeilenabstand, t, "", 0, wo, false, 0, "")
}

// umbrich teilt einen Text auf Zeilen auf, auch überlange Wörter.
func (s *satz) umbrich(t string, b float64) []string {
	var l []string
	akt := ""
	for _, w := range strings.Fields(sauber(t)) {
		if akt != "" && s.GetStringWidth(akt+" "+w) <= b {
			akt += " " + w
			continue
		}
		if akt != "" {
			l = append(l, akt)
		}
		akt = w
		for s.GetStringWidth(akt) > b {
			r := []rune(akt)
			n := len(r)
			for n > 1 && s.GetStringWidth(string(r[:n])) > b {
				n--
			}
			if n == len(r) {
				break
			}
			l, akt = append(l, string(r[:n])), string(r[n:])
		}
	}
	return append(l, akt)
}

func (s *satz) strich(y, dicke float64, f farbe) {
	s.SetDrawColor(f[0], f[1], f[2])
	s.SetLineWidth(dicke)
	s.Line(links, y, rechts, y)
}

func (s *satz) kopf() {
	const y = 12.0
	name := s.a.Firma
	switch {
	case s.a.logo != nil:
		f := min(logoB/s.a.logoB, logoH/s.a.logoH)
		b, h := s.a.logoB*f, s.a.logoH*f
		o := fpdf.ImageOptions{ImageType: "PNG"}
		s.RegisterImageOptionsReader("logo", o, bytes.NewReader(s.a.logo))
		s.ImageOptions("logo", links, y+(logoH-h)/2, b, h, false, o, 0, "")
	case name != "":
		s.text("B", 14, s.a.akzent)
		s.zeile(links, y+5, 95, name, "L")
	}
	wo, x, b := "R", links+100, breite-100
	if s.a.logo == nil && name == "" {
		wo, x, b = "L", links, breite
	}
	s.text("B", 12, dunkel)
	s.zeile(x, y+3, b, s.d.Art, wo)
	s.text("", 9, grau)
	s.zeile(x, y+8.5, b, s.d.Nummer, wo)
	s.strich(30, 0.7, s.a.akzent)
}

func (s *satz) fuss() {
	s.strich(276, 0.2, linie)
	s.text("", 7.5, grau)
	s.zeile(links+120, 278, breite-120, fmt.Sprintf("Seite %d von %d", s.PageNo(), s.seiten), "R")
	s.zeile(links+120, 281.7, breite-120, "Erstellt am "+s.d.Erstellt.Format("2.1.2006, 15:04"), "R")
	kennung := ""
	if s.a.firmenbuch != "" {
		kennung = "FN " + strings.TrimPrefix(s.a.firmenbuch, "FN ")
	}
	y := 278.0
	for _, t := range []string{verbinde(s.a.Firma, s.a.anschrift), verbinde(kennung, vor("UID ", s.a.uid)), s.a.fusszeile} {
		if t != "" {
			s.zeile(links, y, 118, t, "L")
			y += 3.7
		}
	}
}

func vor(was, t string) string {
	if t == "" {
		return ""
	}
	return was + t
}

func verbinde(l ...string) string {
	var v []string
	for _, t := range l {
		if t != "" {
			v = append(v, t)
		}
	}
	return strings.Join(v, " · ")
}

// platz beginnt eine neue Seite, wenn h nicht mehr hineinpasst.
func (s *satz) platz(h float64) bool {
	if s.GetY()+h <= unten {
		return false
	}
	s.AddPage()
	s.SetY(oben)
	return true
}

func (s *satz) deckblatt() {
	y := oben
	s.text("B", 17, dunkel)
	for _, z := range s.umbrich(s.d.Titel, breite) {
		s.zeile(links, y, breite, z, "L")
		y += 7.5
	}
	y += 1.5
	if s.d.Warnung != "" {
		s.text("B", 9.5, farbe{146, 64, 14})
		l := s.umbrich(s.d.Warnung, breite-8)
		h := float64(len(l))*zeilenabstand + 4
		s.SetFillColor(254, 243, 199)
		s.Rect(links, y, breite, h, "F")
		for i, z := range l {
			s.zeile(links+4, y+2+float64(i)*zeilenabstand, breite-8, z, "L")
		}
		y += h + 4
	}
	// Zwei Spalten, zeilenweise gefüllt.
	const spalte, name = breite/2 + 2, 27.0
	for i := 0; i < len(s.d.Angaben); i += 2 {
		hoehe := 0
		for j, a := range s.d.Angaben[i:min(i+2, len(s.d.Angaben))] {
			x := links + float64(j)*spalte
			s.text("", 9, grau)
			s.zeile(x, y, name, a.Name, "L")
			s.text("", 9, dunkel)
			l := s.umbrich(a.Wert, breite/2-2-name)
			for k, z := range l {
				s.zeile(x+name, y+float64(k)*zeilenabstand, breite/2-2-name, z, "L")
			}
			hoehe = max(hoehe, len(l))
		}
		y += float64(hoehe)*zeilenabstand + 1
	}
	s.SetY(y + 3)
}

func (s *satz) tabelle(t Tabelle) {
	kopf := func() {
		y := s.GetY()
		x := links
		s.text("", 8, grau)
		for _, p := range t.Spalten {
			s.zeile(x, y, p.platz(), p.Name, wohin(p))
			x += p.Breite * breite
		}
		s.strich(y+5.5, 0.3, grau)
		s.SetY(y + 6)
	}
	t.Spalten = slices.Clone(t.Spalten)
	t.Spalten[len(t.Spalten)-1].letzte = true
	s.platz(28) // Überschrift nie allein am Seitenende
	s.text("B", 11.5, dunkel)
	s.zeile(links, s.GetY(), breite, t.Titel, "L")
	s.SetY(s.GetY() + 7)
	kopf()
	for _, z := range t.Zeilen {
		stil, groesse := "", 9.0
		if z.Summe {
			stil, groesse = "B", 10
		}
		s.text(stil, groesse, dunkel)
		var zellen [][]string
		hoehe := 1
		for i, c := range z.Zellen {
			l := s.umbrich(c, t.Spalten[i].platz())
			zellen, hoehe = append(zellen, l), max(hoehe, len(l))
		}
		s.text("", 7.5, grau)
		var zusatz []string
		for _, c := range z.Zusatz {
			zusatz = append(zusatz, s.umbrich(c, breite-8)...)
		}
		h := float64(hoehe)*zeilenabstand + float64(len(zusatz))*kleinerAbstand + 2*zellenabstand
		if s.platz(h) {
			kopf()
		}
		y := s.GetY()
		if z.Summe {
			s.SetFillColor(aufgehellt(s.a.akzent))
			s.Rect(links-2, y, breite+4, h, "F")
			s.strich(y, 0.4, s.a.akzent)
		}
		s.text(stil, groesse, dunkel)
		x := links
		for i, l := range zellen {
			for k, c := range l {
				s.zeile(x, y+zellenabstand+float64(k)*zeilenabstand, t.Spalten[i].platz(), c, wohin(t.Spalten[i]))
			}
			x += t.Spalten[i].Breite * breite
		}
		s.text("", 7.5, grau)
		for k, c := range zusatz {
			s.zeile(links+4, y+zellenabstand+float64(hoehe)*zeilenabstand+float64(k)*kleinerAbstand, breite-8, c, "L")
		}
		if !z.Summe {
			s.strich(y+h, 0.15, linie)
		}
		s.SetY(y + h)
	}
	s.SetY(s.GetY() + 1.5)
	for _, f := range t.Fussnote {
		s.text("", 7.5, grau)
		for _, z := range s.umbrich(f, breite) {
			s.platz(kleinerAbstand)
			s.text("", 7.5, grau)
			s.zeile(links, s.GetY(), breite, z, "L")
			s.SetY(s.GetY() + kleinerAbstand)
		}
	}
	s.SetY(s.GetY() + 5)
}

func wohin(p Spalte) string {
	if p.Rechts {
		return "R"
	}
	return "L"
}

func aufgehellt(f farbe) (int, int, int) {
	h := func(c int) int { return c + (255-c)*90/100 }
	return h(f[0]), h(f[1]), h(f[2])
}

// beleg setzt einen Beleg auf eigene Seiten. PDF-Seiten bleiben hier leer und
// werden danach eingefügt.
func (s *satz) beleg(nr int, a anlage, nurZaehlen bool) []einfuegung {
	var ein []einfuegung
	for i := range max(1, len(a.seiten)) {
		s.AddPage()
		titel := a.Titel
		if len(a.seiten) > 1 {
			titel += fmt.Sprintf(", Blatt %d von %d", i+1, len(a.seiten))
		}
		s.text("B", 11.5, dunkel)
		s.zeile(links, 34, breite, titel, "L")
		s.text("", 8.5, grau)
		s.zeile(links, 39, breite, a.Angaben, "L")
		y := 46.0
		if a.hinweis != "" && i == 0 {
			s.text("", 9, dunkel)
			for _, z := range s.umbrich(a.hinweis, breite) {
				s.zeile(links, y, breite, z, "L")
				y += zeilenabstand
			}
			y += 2
		}
		if nurZaehlen {
			continue
		}
		hoehe := 273 - y
		switch {
		case a.foto != nil:
			name, o := fmt.Sprintf("beleg%d", nr), fpdf.ImageOptions{ImageType: "JPEG"}
			info := s.RegisterImageOptionsReader(name, o, bytes.NewReader(a.foto))
			if s.Err() {
				continue
			}
			info.SetDpi(100) // kleine Bilder nicht unscharf aufblasen
			pb, ph := info.Extent()
			f := min(breite/pb, hoehe/ph, 1)
			s.ImageOptions(name, links+(breite-pb*f)/2, y, pb*f, ph*f, false, o, 0, "")
		case a.pdf != nil:
			g := a.seiten[i]
			f := min(breite*punkt/g.Width, hoehe*punkt/g.Height, 1)
			b, h := g.Width*f/punkt, g.Height*f/punkt
			x := links + (breite-b)/2
			s.SetDrawColor(linie[0], linie[1], linie[2])
			s.SetLineWidth(0.2)
			s.Rect(x, y, b, h, "D")
			ein = append(ein, einfuegung{s.PageNo(), a.pdf, i + 1, x * punkt, (seitenhoehe - y - h) * punkt, f})
		}
	}
	return ein
}

// sauber entfernt Zeichen, die sich nicht setzen lassen.
func sauber(t string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		case r > 0xFFFF: // z. B. Emojis
			return '□'
		}
		return r
	}, t)), " ")
}
