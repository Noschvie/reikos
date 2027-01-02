// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
)

const (
	// Zugangsdauer ist die Gültigkeit eines QR-Codes zum Hochladen.
	Zugangsdauer = 10 * time.Minute
	// MaxFotos begrenzt, wie viele Fotos einer Reise auf Angaben warten können.
	MaxFotos = 20
)

// ErrKeinZugang: Den QR-Code gibt es nicht, er ist abgelaufen oder ersetzt,
// oder die Reise nimmt keine Belege mehr an.
var ErrKeinZugang = errors.New("QR-Code nicht gültig")

// ErrZuViele: Es warten schon MaxFotos Fotos auf Angaben.
var ErrZuViele = errors.New("zu viele Fotos ohne Angaben")

// Foto ist eine vom Handy hochgeladene Datei, auch ein PDF, zu der die Angaben
// noch fehlen. In die Erstattung zählt erst der Beleg, der daraus wird.
type Foto struct {
	ID   int64
	Typ  string
	Zeit time.Time
}

// Zugang erlaubt ohne Anmeldung das Hochladen zu genau einer Reise.
type Zugang struct {
	Nummer string // der Reise
	Ablauf time.Time
}

// Fotospeicher legt Zugänge und Fotos ab. Vom Zugang kennt er nur den
// Hashwert, nicht den Schlüssel im QR-Code.
type Fotospeicher interface {
	// ZugangAnlegen ersetzt den bisherigen Zugang der Reise. Ist sie nicht
	// genehmigt, liefert es ErrStand.
	ZugangAnlegen(ctx context.Context, nummer string, schluessel [32]byte, ablauf time.Time) error
	ZugangLoeschen(ctx context.Context, nummer string) error
	// Zugang liefert ErrKeinZugang, wenn er nicht oder nicht mehr gilt.
	Zugang(ctx context.Context, schluessel [32]byte, jetzt time.Time) (Zugang, error)
	// FotoAnlegen prüft den Zugang noch einmal und liefert ErrZuViele, wenn
	// schon MaxFotos warten.
	FotoAnlegen(ctx context.Context, schluessel [32]byte, jetzt time.Time, typ string, datei []byte) error
	FotoLoeschen(ctx context.Context, nummer string, id int64) error
	FotoDatei(ctx context.Context, nummer string, id int64) (typ string, datei []byte, err error)
	// BelegAusFoto legt b mit Typ und Datei des Fotos an und entfernt das Foto.
	BelegAusFoto(ctx context.Context, nummer string, v Vermerk, b Beleg, foto int64) (int64, error)
}

// OeffneZugang erzeugt den Schlüssel für einen neuen QR-Code. Ein früherer
// Code derselben Reise gilt danach nicht mehr.
func (d *Dienst) OeffneZugang(ctx context.Context, wer Benutzer, nr string) (string, Zugang, error) {
	r, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten)
	if err != nil {
		return "", Zugang{}, err
	}
	schluessel := rand.Text()
	z := Zugang{Nummer: r.Nummer, Ablauf: time.Now().Add(Zugangsdauer)}
	return schluessel, z, d.speicher.ZugangAnlegen(ctx, r.Nummer, hash(schluessel), z.Ablauf)
}

// BeendeZugang macht den QR-Code der Reise sofort ungültig.
func (d *Dienst) BeendeZugang(ctx context.Context, wer Benutzer, nr string) error {
	r, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten)
	if err != nil {
		return err
	}
	return d.speicher.ZugangLoeschen(ctx, r.Nummer)
}

func hash(schluessel string) [32]byte { return sha256.Sum256([]byte(schluessel)) }

// Zugang prüft den Schlüssel aus einem QR-Code.
func (d *Dienst) Zugang(ctx context.Context, schluessel string) (Zugang, error) {
	return d.speicher.Zugang(ctx, hash(schluessel), time.Now())
}

// FotoHinzufuegen speichert eine Datei vom Handy. Der Schlüssel aus dem
// QR-Code ersetzt die Anmeldung, mehr als Hochladen erlaubt er nicht.
func (d *Dienst) FotoHinzufuegen(ctx context.Context, schluessel string, datei []byte) error {
	typ, err := dateityp(datei)
	if err != nil {
		return err
	}
	err = d.speicher.FotoAnlegen(ctx, hash(schluessel), time.Now(), typ, datei)
	if errors.Is(err, ErrZuViele) {
		return fehler(fmt.Sprintf("Es warten schon %d Dateien auf ihre Angaben. Bitte zuerst am PC ergänzen.", MaxFotos))
	}
	return err
}

// dateityp erkennt den Typ am Inhalt, nicht am Dateinamen.
func dateityp(datei []byte) (string, error) {
	typ := http.DetectContentType(datei)
	if !slices.Contains([]string{"image/jpeg", "image/png", "application/pdf"}, typ) {
		return "", fehler("Bitte ein Foto (JPEG oder PNG) oder ein PDF auswählen.")
	}
	return typ, nil
}

// BelegAusFoto macht aus einem Foto mit den Angaben in b einen Beleg.
func (d *Dienst) BelegAusFoto(ctx context.Context, wer Benutzer, nr string, foto int64, b Beleg) (int64, error) {
	r, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten)
	if err != nil {
		return 0, err
	}
	b.ID = 0
	if err := d.pruefeBeleg(ctx, &b, r); err != nil {
		return 0, err
	}
	return d.speicher.BelegAusFoto(ctx, nr, belegvermerk(r, wer, nil, &b), b, foto)
}

// FotoLoeschen verwirft ein Foto, aus dem kein Beleg wird.
func (d *Dienst) FotoLoeschen(ctx context.Context, wer Benutzer, nr string, id int64) error {
	if _, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten); err != nil {
		return err
	}
	return d.speicher.FotoLoeschen(ctx, nr, id)
}

// FotoDatei liefert ein Foto nur der reisenden Person. Alle anderen sehen
// erst den Beleg.
func (d *Dienst) FotoDatei(ctx context.Context, wer Benutzer, nr string, id int64) (string, []byte, error) {
	if _, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten); err != nil {
		return "", nil, err
	}
	return d.speicher.FotoDatei(ctx, nr, id)
}
