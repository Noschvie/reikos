// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package pdf

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeberg.org/go-pdf/fpdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

const muster = "../../branding.example"

func ordner(t *testing.T, dateien map[string]string) string {
	t.Helper()
	o := t.TempDir()
	for n, inhalt := range dateien {
		if err := os.WriteFile(filepath.Join(o, n), []byte(inhalt), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

func TestLiesAuftritt(t *testing.T) {
	a, err := LiesAuftritt(muster)
	if err != nil || a.Firma != "Musterfirma GmbH" || a.akzent != (farbe{15, 118, 110}) || a.logo == nil || a.fusszeile == "" {
		t.Errorf("Musterfirma: %q %v %v", a.Firma, a.akzent, err)
	}
	for name, o := range map[string]string{"ohne Ordner": filepath.Join(t.TempDir(), "fehlt"), "nur README": ordner(t, map[string]string{"README.md": "x", ".gitkeep": ""})} {
		if a, err := LiesAuftritt(o); err != nil || a.Firma != "" || a.logo != nil {
			t.Errorf("%s: %+v %v", name, a.Firma, err)
		}
	}
	firma := "\ufeffFirma = A = B\r\n\r\n# Kommentar\r\nFarbe=#FF0080\r\n"
	a, err = LiesAuftritt(ordner(t, map[string]string{"company.txt": firma, "font-regular.ttf": string(schriftNormal)}))
	if err != nil || a.Firma != "A = B" || a.akzent != (farbe{255, 0, 128}) || !bytes.Equal(a.fett, schriftNormal) {
		t.Errorf("Windows-Zeilenenden: %q %v %v", a.Firma, a.akzent, err)
	}
}

// Jeder Fehler nennt die Datei, sonst sucht man am Server lange.
func TestLiesAuftrittFehler(t *testing.T) {
	svg := func(inhalt string) string {
		return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10">` + inhalt + `</svg>`
	}
	for _, f := range []struct {
		name    string
		dateien map[string]string
		fehler  string
	}{
		{"Logo ohne Firma", map[string]string{"company.txt": "", "logo.svg": svg("")}, "company.txt"},
		{"ohne company.txt", map[string]string{"logo.svg": svg("")}, "company.txt fehlt"},
		{"Tippfehler", map[string]string{"company.txt": "Firma = A\nUDI = 1"}, "company.txt, Zeile 2"},
		{"Farbe", map[string]string{"company.txt": "Firma = A\nFarbe = grün"}, "company.txt: Farbe"},
		{"Text im SVG", map[string]string{"company.txt": "Firma = A", "logo.svg": svg("<text>A</text>")}, "logo.svg: das SVG enthält <text>"},
		{"kaputtes SVG", map[string]string{"company.txt": "Firma = A", "logo.svg": "<svg"}, "logo.svg"},
		{"kaputtes PNG", map[string]string{"company.txt": "Firma = A", "logo.png": "x"}, "logo.png"},
		{"zwei Logos", map[string]string{"company.txt": "Firma = A", "logo.svg": svg(`<path d="M0 0H9V9Z"/>`), "logo.png": "x"}, "logo.png: es gibt noch"},
		{"OpenType", map[string]string{"company.txt": "Firma = A", "font-regular.ttf": "OTTO0000"}, "font-regular.ttf"},
		{"kaputte Schrift", map[string]string{"company.txt": "Firma = A", "font-regular.ttf": "\x00\x01\x00\x00\x00\x09abc"}, "font-regular.ttf"},
		{"nur fett", map[string]string{"company.txt": "Firma = A", "font-bold.ttf": string(schriftFett)}, "font-regular.ttf fehlt"},
	} {
		if _, err := LiesAuftritt(ordner(t, f.dateien)); err == nil || !strings.HasPrefix(err.Error(), f.fehler) {
			t.Errorf("%s: %v", f.name, err)
		}
	}
}

func datei(d []byte) func() ([]byte, error) { return func() ([]byte, error) { return d, nil } }

func foto(t *testing.T, b, h int) []byte {
	t.Helper()
	q := image.NewRGBA(image.Rect(0, 0, b, h))
	for y := range h {
		for x := range b {
			q.Set(x, y, color.RGBA{uint8(x), uint8(y), 99, 255})
		}
	}
	var p bytes.Buffer
	if err := jpeg.Encode(&p, q, nil); err != nil {
		t.Fatal(err)
	}
	return p.Bytes()
}

// belegPDF hat abwechselnd hohe und breite Seiten.
func belegPDF(t *testing.T, seiten int) []byte {
	t.Helper()
	p := fpdf.New("P", "mm", "A4", "")
	p.SetFont("Helvetica", "", 20)
	for i := range seiten {
		p.AddPageFormat([]string{"P", "L"}[i%2], fpdf.SizeType{Wd: 210, Ht: 297})
		p.Text(20, 30, "Rechnung")
	}
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func verschluesselt(t *testing.T, oeffnen string) []byte {
	t.Helper()
	k := einstellungen()
	k.UserPW, k.OwnerPW = oeffnen, "geheim"
	var b bytes.Buffer
	if err := api.Encrypt(t.Context(), bytes.NewReader(belegPDF(t, 1)), &b, k); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func beispiel(l ...Beleg) Dokument {
	return Dokument{Art: "Reisekostenabrechnung", Nummer: "R-2027-001", Titel: "Graz, 18. Jänner 2027", Warnung: "Noch nicht geprüft.",
		Angaben:  []Angabe{{"Person", "Test"}, {"Zweck", strings.Repeat("Langes", 40) + " 😀\x00 Ñandú"}, {"Ziel", ""}},
		Tabellen: []Tabelle{{Titel: "Erstattung", Spalten: []Spalte{{Name: "Was", Breite: .7}, {Name: "Betrag", Breite: .3, Rechts: true}}, Zeilen: []Zeile{{Zellen: []string{"Taggeld", "30,00 €"}}, {Summe: true, Zellen: []string{"Summe", "30,00 €"}}}}},
		Belege:   l, Erstellt: time.Date(2027, 1, 20, 9, 0, 0, 0, time.UTC)}
}

func seiten(t *testing.T, d []byte) int {
	t.Helper()
	n, err := api.PageCount(t.Context(), bytes.NewReader(d), einstellungen())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestErzeuge(t *testing.T) {
	a, err := LiesAuftritt(muster)
	if err != nil {
		t.Fatal(err)
	}
	pdf20 := append([]byte("%PDF-2.0"), belegPDF(t, 1)[8:]...)
	for _, f := range []struct {
		name string
		l    []Beleg
		n    int // Seiten samt Deckblatt
	}{
		{"ohne Belege", nil, 1},
		{"Foto", []Beleg{{Typ: "image/jpeg", Datei: datei(foto(t, 300, 2000))}}, 2},
		{"PDF mit drei Seiten und Foto", []Beleg{{Typ: "application/pdf", Datei: datei(belegPDF(t, 3))}, {Typ: "image/jpeg", Datei: datei(foto(t, 40, 30))}}, 5},
		{"PDF 2.0", []Beleg{{Typ: "application/pdf", Datei: datei(pdf20)}}, 2},
		{"gegen Ändern geschützt", []Beleg{{Typ: "application/pdf", Datei: datei(verschluesselt(t, ""))}}, 2},
		{"unlesbar", []Beleg{{Typ: "image/png", Datei: datei([]byte("\x89PNG\r\n\x1a\n"))}, {Typ: "application/pdf", Datei: datei([]byte("%PDF-1.4 x"))}}, 3},
		{"sehr lang", []Beleg{{Typ: "application/pdf", Datei: datei(belegPDF(t, maxSeiten+2))}}, maxSeiten + 1},
	} {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			d, err := a.Erzeuge(t.Context(), beispiel(f.l...))
			if err != nil {
				t.Fatal(err)
			}
			if n := seiten(t, d); n != f.n {
				t.Errorf("%d Seiten, erwartet %d", n, f.n)
			}
		})
	}
	weg := errors.New("Datenbank weg")
	if _, err := a.Erzeuge(t.Context(), beispiel(Beleg{Datei: func() ([]byte, error) { return nil, weg }})); !errors.Is(err, weg) {
		t.Errorf("Lesefehler verschluckt: %v", err)
	}
	ctx, ab := context.WithCancel(t.Context())
	ab()
	if _, err := a.Erzeuge(ctx, beispiel(Beleg{Typ: "application/pdf", Datei: datei(belegPDF(t, 1))})); !errors.Is(err, context.Canceled) {
		t.Errorf("nach Abbruch: %v", err)
	}
}

func TestBereiteVor(t *testing.T) {
	for name, f := range map[string]struct {
		typ     string
		d       []byte
		hinweis bool
		seiten  int
	}{
		"geschützt gegen Ändern": {"application/pdf", verschluesselt(t, ""), false, 1},
		"Passwort zum Öffnen":    {"application/pdf", verschluesselt(t, "auf"), true, 0},
		"zu lang":                {"application/pdf", belegPDF(t, maxSeiten+1), true, maxSeiten},
		"Foto":                   {"image/jpeg", foto(t, 20, 20), false, 0},
	} {
		a, err := bereiteVor(t.Context(), Beleg{Typ: f.typ, Datei: datei(f.d)})
		if err != nil || (a.hinweis != "") != f.hinweis || len(a.seiten) != f.seiten {
			t.Errorf("%s: %q, %d Seiten, %v", name, a.hinweis, len(a.seiten), err)
		}
	}
}

// Viele Zeilen laufen auf weitere Seiten, ohne in die Fußzeile zu geraten.
func TestLangeTabelle(t *testing.T) {
	d := beispiel()
	for range 120 {
		d.Tabellen[0].Zeilen = append(d.Tabellen[0].Zeilen, Zeile{Zellen: []string{"Zeile", "1,00 €"}, Zusatz: []string{"Zusatz"}})
	}
	b, err := Neutral().Erzeuge(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	if n := seiten(t, b); n < 5 || n > 8 {
		t.Errorf("%d Seiten", n)
	}
}

func TestAusrichtung(t *testing.T) {
	for _, o := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		tiff := []byte("II*\x00")
		if o.String() == "BigEndian" {
			tiff = []byte("MM\x00*")
		}
		tiff = o.AppendUint32(tiff, 8)
		tiff = o.AppendUint16(tiff, 1)
		tiff = o.AppendUint16(tiff, 0x0112)
		tiff = o.AppendUint16(tiff, 3)
		tiff = o.AppendUint32(tiff, 1)
		tiff = o.AppendUint16(tiff, 6)
		exif := append([]byte("Exif\x00\x00"), append(tiff, 0, 0)...)
		kopf := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(exif)+2))
		d := append(append(kopf, exif...), foto(t, 30, 20)[2:]...)
		if w := ausrichtung(d); w != 6 {
			t.Errorf("%v: %d", o, w)
		}
		for i := range d { // abgeschnittene Dateien
			ausrichtung(d[:i])
		}
	}
	if ausrichtung(foto(t, 2, 2)) != 1 {
		t.Error("ohne EXIF nicht aufrecht")
	}
}

func TestDrehe(t *testing.T) {
	q := image.NewRGBA(image.Rect(0, 0, 3, 2))
	q.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255}) // oben links
	ecken := map[int]image.Point{1: {0, 0}, 2: {2, 0}, 3: {2, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 2}, 8: {0, 2}}
	for wie := range maps.Keys(ecken) {
		z, p := drehe(q, wie), ecken[wie]
		if z.RGBAAt(p.X, p.Y).R != 255 {
			t.Errorf("Ausrichtung %d: Ecke nicht bei %v", wie, p)
		}
	}
}

// Gescannte Belege sind oft gedreht oder zugeschnitten gespeichert.
func TestSeitengroessen(t *testing.T) {
	var gedreht bytes.Buffer
	p := fpdf.New("P", "pt", "A4", "")
	p.SetPageBox("crop", 10, 10, 300, 200)
	p.AddPage()
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		t.Fatal(err)
	}
	if err := api.Rotate(t.Context(), bytes.NewReader(b.Bytes()), &gedreht, 90, nil, einstellungen()); err != nil {
		t.Fatal(err)
	}
	for i, f := range []struct {
		d    []byte
		b, h float64
	}{{b.Bytes(), 300, 200}, {gedreht.Bytes(), 200, 300}} {
		l, err := seitengroessen(t.Context(), f.d)
		if err != nil || len(l) != 1 || math.Abs(l[0].Width-f.b) > 1 || math.Abs(l[0].Height-f.h) > 1 {
			t.Errorf("%d: %v %v", i, l, err)
		}
	}
}
