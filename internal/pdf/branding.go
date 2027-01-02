// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package pdf

import (
	"bufio"
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"codeberg.org/go-pdf/fpdf"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

//go:embed fonts/regular.ttf
var schriftNormal []byte

//go:embed fonts/bold.ttf
var schriftFett []byte

// farbe ist Rot, Grün und Blau von 0 bis 255.
type farbe [3]int

// Auftritt ist das Aussehen aller PDF: neutral oder das der Firma.
type Auftritt struct {
	Firma     string // leer = neutrales Layout
	anschrift string
	firmenbuch,
	uid string
	fusszeile    string
	akzent       farbe
	logo         []byte // leer = Name der Firma als Text
	logoB, logoH float64
	normal, fett []byte
}

// Neutral ist das Layout ohne Firmenauftritt.
func Neutral() Auftritt {
	return Auftritt{akzent: farbe{71, 85, 105}, normal: schriftNormal, fett: schriftFett}
}

const firmendatei = "company.txt"

var (
	logos     = []string{"logo.svg", "logo.png", "logo.jpg"}
	schriften = []string{"font-regular.ttf", "font-bold.ttf"}
)

// LiesAuftritt liest den Firmenauftritt aus einem Ordner. Gibt es ihn nicht
// oder ist er leer, gilt das neutrale Layout. Fehler nennen die Datei, damit
// niemand unbemerkt Abrechnungen ohne Logo oder mit falschen Angaben erzeugt.
func LiesAuftritt(ordner string) (Auftritt, error) {
	a := Neutral()
	dateien := map[string][]byte{}
	liste, err := os.ReadDir(ordner)
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	for _, d := range liste {
		n := d.Name()
		switch {
		case n == "README.md" || strings.HasPrefix(n, "."):
		case n == firmendatei || slices.Contains(logos, n) || slices.Contains(schriften, n):
			if dateien[n], err = os.ReadFile(filepath.Join(ordner, n)); err != nil {
				return a, err
			}
		default:
			slog.Warn("Firmenauftritt: Datei wird nicht verwendet", "datei", n, "möglich", slices.Concat([]string{firmendatei}, logos, schriften))
		}
	}
	if len(dateien) == 0 {
		return a, nil
	}
	if dateien[firmendatei] == nil {
		return a, fmt.Errorf("%s fehlt in %s", firmendatei, ordner)
	}
	if err := a.liesFirma(dateien[firmendatei]); err != nil {
		return a, err
	}
	for _, n := range logos {
		switch {
		case dateien[n] == nil:
		case a.logo != nil:
			return a, fmt.Errorf("%s: es gibt noch ein zweites Logo, bitte nur eines ablegen", n)
		default:
			if err := a.liesLogo(n, dateien[n]); err != nil {
				return a, fmt.Errorf("%s: %w", n, err)
			}
		}
	}
	if r := dateien[schriften[0]]; r != nil {
		// Ohne eigenen fetten Schnitt bleibt alles in der normalen Hausschrift.
		a.normal, a.fett = r, r
	}
	if f := dateien[schriften[1]]; f != nil {
		if dateien[schriften[0]] == nil {
			return a, fmt.Errorf("%s fehlt, es gibt nur %s", schriften[0], schriften[1])
		}
		a.fett = f
	}
	for _, n := range schriften {
		if dateien[n] == nil {
			continue
		}
		if err := pruefeSchrift(dateien[n]); err != nil {
			return a, fmt.Errorf("%s: %w", n, err)
		}
	}
	return a, nil
}

// liesFirma liest Zeilen der Form "Name = Wert". Mit # beginnen Kommentare.
func (a *Auftritt) liesFirma(text []byte) error {
	var ton string
	felder := map[string]*string{"Firma": &a.Firma, "Anschrift": &a.anschrift, "Firmenbuchnummer": &a.firmenbuch, "UID": &a.uid, "Farbe": &ton, "Fußzeile": &a.fusszeile}
	s := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(text, []byte("\ufeff"))))
	for nr := 1; s.Scan(); nr++ {
		z := strings.TrimSpace(s.Text())
		if z == "" || strings.HasPrefix(z, "#") {
			continue
		}
		name, wert, ok := strings.Cut(z, "=")
		ziel := felder[strings.TrimSpace(name)]
		if !ok || ziel == nil {
			return fmt.Errorf("%s, Zeile %d: erwartet wird Firma, Anschrift, Firmenbuchnummer, UID, Farbe oder Fußzeile, dann = und der Wert (Text in UTF-8)", firmendatei, nr)
		}
		*ziel = sauber(wert)
	}
	if err := s.Err(); err != nil {
		return fmt.Errorf("%s: %w", firmendatei, err)
	}
	if a.Firma == "" {
		return fmt.Errorf("%s: die Zeile Firma = … fehlt", firmendatei)
	}
	if ton != "" {
		n, err := strconv.ParseUint(strings.TrimPrefix(ton, "#"), 16, 32)
		if err != nil || len(ton) != 7 || ton[0] != '#' {
			return fmt.Errorf("%s: Farbe %q ist keine Angabe wie #1F6F8B", firmendatei, ton)
		}
		a.akzent = farbe{int(n >> 16), int(n >> 8 & 255), int(n & 255)}
	}
	return nil
}

func (a *Auftritt) liesLogo(name string, daten []byte) (err error) {
	var bild image.Image
	if filepath.Ext(name) == ".svg" {
		bild, err = zeichneSVG(daten)
	} else {
		bild, err = dekodiere(daten)
	}
	if err != nil {
		return err
	}
	bild = verkleinere(bild, 1600)
	a.logoB, a.logoH = float64(bild.Bounds().Dx()), float64(bild.Bounds().Dy())
	a.logo, err = alsPNG(bild)
	return err
}

// zeichneSVG macht aus einem SVG ein Bild, das auch gedruckt scharf ist.
func zeichneSVG(daten []byte) (_ image.Image, err error) {
	const rat = "bitte als logo.png mit mindestens 1000 Pixeln Breite ablegen"
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("das SVG lässt sich nicht zeichnen (%v), %s", p, rat)
		}
	}()
	// Diese Teile würden sonst fehlen, ohne dass es jemand merkt.
	for _, t := range []string{"<text", "<image", "<foreignObject"} {
		if bytes.Contains(daten, []byte(t)) {
			return nil, fmt.Errorf("das SVG enthält %s>. Text bitte in Pfade umwandeln oder %s", t, rat)
		}
	}
	icon, err := oksvg.ReadIconStream(bytes.NewReader(daten), oksvg.StrictErrorMode)
	if err != nil {
		return nil, fmt.Errorf("das SVG lässt sich nicht zeichnen (%w), %s", err, rat)
	}
	b, h := icon.ViewBox.W, icon.ViewBox.H
	if b <= 0 || h <= 0 {
		return nil, errors.New("dem SVG fehlt die Angabe viewBox")
	}
	f := 1600 / max(b, h)
	pb, ph := max(1, int(b*f)), max(1, int(h*f))
	icon.SetTarget(0, 0, float64(pb), float64(ph))
	bild := weiss(pb, ph)
	icon.Draw(rasterx.NewDasher(pb, ph, rasterx.NewScannerGV(pb, ph, bild, bild.Bounds())), 1)
	return bild, nil
}

// pruefeSchrift erzeugt ein Probedokument, denn manche Schriften scheitern
// erst beim Einbetten.
func pruefeSchrift(s []byte) (err error) {
	const rat = "nötig ist eine TrueType-Schrift (.ttf), deren Lizenz das Einbetten erlaubt"
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("Schrift nicht lesbar, %s", rat)
		}
	}()
	// OpenType mit CFF-Umrissen beginnt mit "OTTO", auch wenn die Datei .ttf heißt.
	if !bytes.HasPrefix(s, []byte{0, 1, 0, 0}) && !bytes.HasPrefix(s, []byte("true")) {
		return errors.New("keine TrueType-Schrift, " + rat)
	}
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("probe", "", s)
	p.SetFont("probe", "", 10)
	p.AddPage()
	p.Cell(0, 5, "ÄÖÜäöüß 0123456789 €")
	var b bytes.Buffer
	if err := cmp.Or(p.Error(), p.Output(&b)); err != nil {
		return fmt.Errorf("%w, %s", err, rat)
	}
	return nil
}
