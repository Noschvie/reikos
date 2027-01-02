// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package pdf

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	stddraw "image/draw"
	"image/jpeg"
	"image/png"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/image/draw"
)

const (
	maxPixel  = 60_000_000 // je Foto, schützt den Arbeitsspeicher
	maxKante  = 1900       // Pixel, reicht auf A4 für rund 200 dpi
	maxSeiten = 30         // je Beleg
)

// anlage ist ein Beleg, vorbereitet zum Einfügen.
type anlage struct {
	Beleg
	hinweis string // warum der Beleg nicht oder nicht ganz enthalten ist
	foto    []byte // JPEG
	pdf     []byte
	seiten  []types.Dim // Größen der PDF-Seiten in Punkt
}

// bereiteVor liest einen Beleg. Ein unlesbarer Beleg verhindert nicht die
// Abrechnung, an seiner Stelle steht dann ein Hinweis.
func bereiteVor(ctx context.Context, b Beleg) (anlage, error) {
	a := anlage{Beleg: b}
	daten, err := b.Datei()
	if err != nil {
		return a, err
	}
	if b.Typ == "application/pdf" {
		err = a.nimmPDF(ctx, daten)
	} else {
		err = a.nimmFoto(daten)
	}
	if ctx.Err() != nil {
		return a, ctx.Err()
	}
	if err != nil {
		a.foto, a.pdf, a.seiten = nil, nil, nil
		a.hinweis = "Diese Datei lässt sich nicht einfügen, sie ist beschädigt, geschützt oder zu groß. Das Original liegt in reikos bei dieser Reise."
	}
	return a, nil
}

func (a *anlage) nimmFoto(daten []byte) error {
	bild, err := dekodiere(daten)
	if err != nil {
		return err
	}
	bild = drehe(verkleinere(bild, maxKante), ausrichtung(daten))
	var b bytes.Buffer
	if err := jpeg.Encode(&b, bild, &jpeg.Options{Quality: 85}); err != nil {
		return err
	}
	a.foto = b.Bytes()
	return nil
}

func (a *anlage) nimmPDF(ctx context.Context, daten []byte) error {
	// Die Bibliothek fügt PDF 2.0 nicht ein. Seiteninhalte sind gleich aufgebaut.
	if bytes.HasPrefix(daten, []byte("%PDF-2.")) {
		daten = append([]byte("%PDF-1.7"), daten[8:]...)
	}
	groessen, err := seitengroessen(ctx, daten)
	if err != nil {
		return err
	}
	if len(groessen) == 0 {
		return errors.New("PDF ohne Seiten")
	}
	if n := len(groessen); n > maxSeiten {
		groessen = groessen[:maxSeiten]
		a.hinweis = fmt.Sprintf("Enthalten sind die ersten %d von %d Seiten. Das Original liegt in reikos bei dieser Reise.", maxSeiten, n)
	}
	a.pdf, a.seiten = daten, groessen
	// Erst der Versuch zeigt, ob sich alle Seiten einfügen lassen.
	var probe []einfuegung
	for i := range groessen {
		probe = append(probe, einfuegung{seite: i + 1, quelle: daten, quellseite: i + 1, faktor: 1})
	}
	_, err = fuegeEin(ctx, leereSeiten(len(groessen)), probe)
	return err
}

// seitengroessen liefert, wie groß die Seiten in der Anzeige sind, also nach
// Zuschnitt und Drehung.
func seitengroessen(ctx context.Context, daten []byte) (l []types.Dim, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("PDF lesen: %v", p)
		}
	}()
	d, err := api.ReadAndValidate(ctx, bytes.NewReader(daten), einstellungen())
	if err != nil {
		return nil, err
	}
	for nr := 1; nr <= d.PageCount; nr++ {
		_, _, a, err := d.PageDict(ctx, nr, false)
		if err != nil {
			return nil, err
		}
		if a == nil || a.MediaBox == nil {
			return nil, errors.New("PDF-Seite ohne Größe")
		}
		r := a.MediaBox
		if a.CropBox != nil {
			r = a.CropBox
		}
		g := types.Dim{Width: r.Width(), Height: r.Height()}
		if a.Rotate%180 != 0 {
			g.Width, g.Height = g.Height, g.Width
		}
		if g.Width < 1 || g.Height < 1 {
			return nil, errors.New("PDF-Seite ohne Fläche")
		}
		l = append(l, g)
	}
	return l, nil
}

// einfuegung legt eine Seite eines PDF verkleinert auf eine Seite des Berichts.
type einfuegung struct {
	seite      int
	quelle     []byte
	quellseite int
	x, y       float64 // linke untere Ecke in Punkt
	faktor     float64
}

// Ohne das legt die Bibliothek beim Lesen eines Belegs einen Ordner für
// Einstellungen an und ändert dabei globale Variablen.
func init() { api.DisableConfigDir() }

func einstellungen() *model.Configuration {
	k := model.NewStatelessConfiguration()
	k.ValidationMode = model.ValidationRelaxed
	return k
}

func fuegeEin(ctx context.Context, ziel []byte, l []einfuegung) (_ []byte, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("PDF einfügen: %v", p)
		}
	}()
	m := map[int][]*model.Watermark{}
	for _, e := range l {
		art := fmt.Sprintf("scalefactor:%.5f abs, rotation:0, position:bl, offset:%.2f %.2f", e.faktor, e.x, e.y)
		w, err := api.PDFWatermarkForReadSeeker(ctx, bytes.NewReader(e.quelle), e.quellseite, art, true, false, types.POINTS)
		if err != nil {
			return nil, err
		}
		m[e.seite] = append(m[e.seite], w)
	}
	var b bytes.Buffer
	err = api.AddWatermarksSliceMap(ctx, bytes.NewReader(ziel), &b, m, einstellungen())
	return b.Bytes(), err
}

// dekodiere liest ein Foto, dessen Größe in den Arbeitsspeicher passt.
func dekodiere(daten []byte) (image.Image, error) {
	k, _, err := image.DecodeConfig(bytes.NewReader(daten))
	if err != nil {
		return nil, err
	}
	if k.Width < 1 || k.Height < 1 || k.Width > maxPixel/k.Height {
		return nil, fmt.Errorf("Bild mit %d × %d Pixeln ist zu groß", k.Width, k.Height)
	}
	b, _, err := image.Decode(bytes.NewReader(daten))
	return b, err
}

func weiss(b, h int) *image.RGBA {
	z := image.NewRGBA(image.Rect(0, 0, b, h))
	stddraw.Draw(z, z.Bounds(), image.NewUniform(color.White), image.Point{}, stddraw.Src)
	return z
}

// verkleinere begrenzt die längere Kante und legt Durchsichtiges auf Weiß.
func verkleinere(q image.Image, kante int) *image.RGBA {
	b, h := q.Bounds().Dx(), q.Bounds().Dy()
	if l := max(b, h); l > kante {
		b, h = max(1, b*kante/l), max(1, h*kante/l)
	}
	z := weiss(b, h)
	draw.CatmullRom.Scale(z, z.Bounds(), q, q.Bounds(), draw.Over, nil)
	return z
}

func alsPNG(b image.Image) ([]byte, error) {
	var p bytes.Buffer
	err := png.Encode(&p, b)
	return p.Bytes(), err
}

// ausrichtung liest aus den EXIF-Angaben eines JPEG, wie das Handy gehalten
// wurde: 1 bis 8, 1 heißt aufrecht oder unbekannt.
func ausrichtung(d []byte) int {
	if len(d) < 2 || d[0] != 0xFF || d[1] != 0xD8 {
		return 1
	}
	for d = d[2:]; len(d) >= 4 && d[0] == 0xFF && d[1] != 0xDA; {
		n := int(binary.BigEndian.Uint16(d[2:]))
		if n < 2 || len(d) < 2+n {
			return 1
		}
		if t := d[4 : 2+n]; d[1] == 0xE1 && bytes.HasPrefix(t, []byte("Exif\x00\x00")) {
			return ausTIFF(t[6:])
		}
		d = d[2+n:]
	}
	return 1
}

func ausTIFF(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var o binary.ByteOrder = binary.BigEndian
	if t[0] == 'I' {
		o = binary.LittleEndian
	}
	ab := int64(o.Uint32(t[4:]))
	if ab+2 > int64(len(t)) {
		return 1
	}
	e := t[ab+2:]
	for range o.Uint16(t[ab:]) {
		if len(e) < 12 {
			return 1
		}
		if o.Uint16(e) == 0x0112 {
			if w := int(o.Uint16(e[8:])); w >= 1 && w <= 8 {
				return w
			}
			return 1
		}
		e = e[12:]
	}
	return 1
}

// drehe stellt ein Bild nach seiner EXIF-Ausrichtung auf.
func drehe(q *image.RGBA, wie int) *image.RGBA {
	if wie == 1 {
		return q
	}
	b, h := q.Bounds().Dx(), q.Bounds().Dy()
	zb, zh := b, h
	if wie >= 5 {
		zb, zh = h, b
	}
	z := image.NewRGBA(image.Rect(0, 0, zb, zh))
	for y := range h {
		for x := range b {
			nx, ny := x, y
			switch wie {
			case 2:
				nx = b - 1 - x
			case 3:
				nx, ny = b-1-x, h-1-y
			case 4:
				ny = h - 1 - y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, b-1-x
			case 8:
				nx, ny = y, b-1-x
			}
			z.SetRGBA(nx, ny, q.RGBAAt(x, y))
		}
	}
	return z
}
