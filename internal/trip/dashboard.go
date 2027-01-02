// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"context"
	"slices"
	"time"
)

// Beginn sagt, seit wann eine Reise in ihrem jetzigen Stand ist.
type Beginn struct {
	Seit           time.Time
	Zurueckgegeben bool // der Abrechner hat die Abrechnung zurückgegeben
}

// Offen ist eine Reise, bei der noch etwas zu tun ist.
type Offen struct {
	Reise
	Beginn
	// Frist: Am Einsatzort ist eine steuerliche Grenze überschritten.
	Frist bool
}

// einreichTage: Spätestens sechs Wochen nach dem Ende der Reise muss die
// Abrechnung eingereicht sein (Vorgabe des Dienstgebers).
const einreichTage = 6 * 7

// Einreichfrist ist der letzte Tag, an dem die Abrechnung rechtzeitig ist.
// Später ist das Einreichen trotzdem möglich.
func (r Reise) Einreichfrist() time.Time {
	return r.Bis.Truncate(24*time.Hour).AddDate(0, 0, einreichTage)
}

// Uebersicht ist die Startseite für Abrechner.
type Uebersicht struct {
	Antraege     []Offen // zu genehmigen, der früheste Reisebeginn zuerst
	Abrechnungen []Offen // zu prüfen, die am längsten wartende zuerst
	Ausstaendig  []Offen // Reise vorbei, aber nicht eingereicht, die älteste zuerst
}

// Uebersicht liefert einem Abrechner, was bei den Reisen der anderen offen
// ist. jetzt ist Ortszeit ohne Zeitzone, wie die Zeiten der Reisen.
func (d *Dienst) Uebersicht(ctx context.Context, b Benutzer, jetzt time.Time) (Uebersicht, error) {
	if b.Rolle != Abrechner {
		return Uebersicht{}, ErrVerboten
	}
	alle, err := d.speicher.Reisen(ctx)
	if err != nil {
		return Uebersicht{}, err
	}
	beginn, err := d.speicher.Beginne(ctx)
	if err != nil {
		return Uebersicht{}, err
	}
	var u Uebersicht
	for _, r := range alle {
		if !DarfEntscheiden(b, r) {
			continue
		}
		o := Offen{Reise: r, Beginn: beginn[r.Nummer]}
		switch {
		case r.Stand == Beantragt:
			u.Antraege = append(u.Antraege, o)
		case r.Stand == Eingereicht:
			o.Frist = len(fristhinweise(r, alle)) > 0
			u.Abrechnungen = append(u.Abrechnungen, o)
		case r.Stand == Genehmigt && r.Bis.Before(jetzt):
			u.Ausstaendig = append(u.Ausstaendig, o)
		}
	}
	slices.SortStableFunc(u.Antraege, func(x, y Offen) int { return x.Von.Compare(y.Von) })
	slices.SortStableFunc(u.Abrechnungen, func(x, y Offen) int { return x.Seit.Compare(y.Seit) })
	slices.SortStableFunc(u.Ausstaendig, func(x, y Offen) int { return x.Bis.Compare(y.Bis) })
	return u, nil
}
