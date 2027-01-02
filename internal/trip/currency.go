// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
)

// ErrKeinKurs: Die Kursquelle antwortet nicht oder kennt keinen Kurs.
var ErrKeinKurs = errors.New("kein Wechselkurs verfügbar")

// Kursquelle liefert Wechselkurse.
type Kursquelle interface {
	// Kurs liefert den letzten Kurs bis zu diesem Tag und sein Datum
	// ("2027-01-18"), sonst ErrKeinKurs.
	Kurs(ctx context.Context, waehrung string, tag time.Time) (k rules.Kurs, vom string, err error)
}

// Fremdbetrag hält fest, wie ein Beleg in Euro umgerechnet wurde.
type Fremdbetrag struct {
	Waehrung string     `json:"waehrung"` // "USD"
	Betrag   rules.Cent `json:"betrag"`   // in Hundertsteln der fremden Währung
	Kurs     rules.Kurs `json:"kurs"`
	// KursVom ist der Tag des Kurses der Europäischen Zentralbank. Leer heißt:
	// Der Kurs ist von Hand eingetragen.
	KursVom string `json:"kurs_vom,omitempty"`
}

// VonHand sagt, ob die reisende Person den Kurs selbst eingetragen hat.
func (f Fremdbetrag) VonHand() bool { return f.KursVom == "" }

// Summe schreibt den Betrag mit Währung, z. B. "1.234,50 USD".
func (f Fremdbetrag) Summe() string {
	return strings.TrimSuffix(f.Betrag.String(), "€") + f.Waehrung
}

// Kurstext schreibt z. B. "1 € = 1,0990 USD, EZB-Kurs vom 20.11.2026".
func (f Fremdbetrag) Kurstext() string {
	s := fmt.Sprintf("1 € = %s %s, ", f.Kurs, f.Waehrung)
	if f.VonHand() {
		return s + "Kurs von Hand eingetragen"
	}
	return s + "EZB-Kurs vom " + tagesdatum(f.KursVom)
}

// HoleKurse legt fest, woher Wechselkurse kommen. Ohne Quelle müssen sie von
// Hand eingetragen werden.
func (d *Dienst) HoleKurse(q Kursquelle) { d.kurse = q }

// rechneUm ergänzt bei einem Beleg in fremder Währung den Kurs und setzt den
// Betrag in Euro. Ein einmal geholter Kurs bleibt, solange Währung und
// Belegdatum gleich bleiben.
func (d *Dienst) rechneUm(ctx context.Context, b *Beleg, r Reise, tag time.Time) error {
	if b.Fremd == nil {
		return nil
	}
	if r.Stand != Genehmigt {
		return ErrStand // nicht erst einen Kurs holen
	}
	f := *b.Fremd
	w, ok := rules.SucheWaehrung(f.Waehrung)
	if !ok {
		return fehler("Bitte die Währung auswählen.")
	}
	if f.Betrag <= 0 {
		return fehler("Der Betrag muss größer als null sein.")
	}
	f.KursVom = ""
	if f.Kurs == 0 {
		i := slices.IndexFunc(r.Belege, func(x Beleg) bool { return x.ID == b.ID })
		if i >= 0 && r.Belege[i].Datum == b.Datum && r.Belege[i].Fremd != nil && r.Belege[i].Fremd.Waehrung == f.Waehrung && !r.Belege[i].Fremd.VonHand() {
			f.Kurs, f.KursVom = r.Belege[i].Fremd.Kurs, r.Belege[i].Fremd.KursVom
		} else {
			if !w.Tageskurs {
				return fehler(fmt.Sprintf("Für %s gibt es keinen Kurs der Europäischen Zentralbank. Bitte den Kurs selbst eintragen.", w.Code))
			}
			err := ErrKeinKurs
			if d.kurse != nil {
				if heute := time.Now(); tag.After(heute) {
					tag = heute
				}
				f.Kurs, f.KursVom, err = d.kurse.Kurs(ctx, w.Code, tag)
			}
			if errors.Is(err, ErrKeinKurs) {
				return fehler(fmt.Sprintf("Für %s ist gerade kein Kurs abrufbar. Bitte den Kurs selbst eintragen oder es später noch einmal versuchen.", w.Code))
			}
			if err != nil {
				return err
			}
		}
	}
	euro, err := f.Kurs.InEuro(f.Betrag)
	if err != nil {
		return err
	}
	// Österreichische Umsatzsteuer steht nur auf Belegen in Euro.
	b.Fremd, b.Ausland, b.Positionen = &f, true, []Position{{Brutto: euro}}
	return nil
}
