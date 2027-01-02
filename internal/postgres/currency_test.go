// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// kurse ist eine Quelle mit festem Kurs, die Abfragen mitzählt.
type kurse struct {
	kurs     rules.Kurs // 0 = nicht abrufbar
	gefragt  int
	zuletzt  time.Time
	waehrung string
}

func (k *kurse) Kurs(_ context.Context, w string, tag time.Time) (rules.Kurs, string, error) {
	k.gefragt++
	k.waehrung, k.zuletzt = w, tag
	if k.kurs == 0 {
		return 0, "", trip.ErrKeinKurs
	}
	return k.kurs, tag.Format(time.DateOnly), nil
}

func TestFremdwaehrung(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	q := &kurse{kurs: 1099000}
	d.HoleKurse(q)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	a := antrag()
	a.Von, a.Bis, a.Essen = a.Von.AddDate(0, -2, 0), a.Bis.AddDate(0, -2, 0), nil // November 2026
	nr, err := d.Beantrage(ctx, rene, a)
	muss(t, err)
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))

	hotel := func(waehrung string, betrag rules.Cent, kurs rules.Kurs) trip.Beleg {
		return trip.Beleg{Art: trip.ArtHotel, Datum: "2026-11-18", Fremd: &trip.Fremdbetrag{Waehrung: waehrung, Betrag: betrag, Kurs: kurs}}
	}
	id, err := d.BelegHinzufuegen(ctx, rene, nr, hotel("USD", 12000, 0), png)
	muss(t, err)
	pruefe := func(betrag rules.Cent, soll trip.Fremdbetrag, gefragt int) {
		t.Helper()
		b := lade(t, d, rene, nr).Belege[0]
		if b.Betrag != betrag || !b.Ausland || b.Umsatzsteuer() != 0 || b.Fremd == nil || *b.Fremd != soll || q.gefragt != gefragt || !reflect.DeepEqual(b.Positionen, []trip.Position{{Brutto: betrag}}) {
			t.Errorf("%+v %+v, %d Abfragen", b, b.Fremd, q.gefragt)
		}
	}
	pruefe(10919, trip.Fremdbetrag{Waehrung: "USD", Betrag: 12000, Kurs: 1099000, KursVom: "2026-11-18"}, 1)

	// Ein neuer Betrag behält den festgehaltenen Kurs, ein neues Datum nicht.
	q.kurs = 1200000
	b := hotel("USD", 24000, 0)
	b.ID = id
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	pruefe(21838, trip.Fremdbetrag{Waehrung: "USD", Betrag: 24000, Kurs: 1099000, KursVom: "2026-11-18"}, 1)
	b.Datum = "2026-11-19"
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	pruefe(20000, trip.Fremdbetrag{Waehrung: "USD", Betrag: 24000, Kurs: 1200000, KursVom: "2026-11-19"}, 2)

	// Nicht abrufbar: Die alten Angaben bleiben, ein eigener Kurs geht.
	q.kurs = 0
	b.Fremd = &trip.Fremdbetrag{Waehrung: "CAD", Betrag: 24000}
	if err := d.BelegAendern(ctx, rene, nr, b); err == nil || !strings.Contains(err.Error(), "Für CAD ist gerade kein Kurs abrufbar") {
		t.Errorf("ohne Kurs: %v", err)
	}
	pruefe(20000, trip.Fremdbetrag{Waehrung: "USD", Betrag: 24000, Kurs: 1200000, KursVom: "2026-11-19"}, 3)
	b.Fremd = &trip.Fremdbetrag{Waehrung: "CAD", Betrag: 24000, Kurs: 1500000, KursVom: "2026-11-19"} // das Datum kommt nie von außen
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	pruefe(16000, trip.Fremdbetrag{Waehrung: "CAD", Betrag: 24000, Kurs: 1500000}, 3)

	// Ohne Abfrage abgelehnt.
	for name, x := range map[string]trip.Beleg{"unbekannt": hotel("XXX", 100, 0), "Euro": hotel("EUR", 100, 0), "ohne EZB-Kurs": hotel("AED", 100, 0), "null": hotel("USD", 0, 0), "zu hoch": hotel("USD", 99_999_999_999, 1)} {
		if _, err := d.BelegHinzufuegen(ctx, rene, nr, x, png); err == nil || q.gefragt != 3 {
			t.Errorf("%s: %v, %d Abfragen", name, err, q.gefragt)
		}
	}
	if _, err := d.BelegHinzufuegen(ctx, rene, nr, hotel("USD", 100, 0), []byte("Text")); err == nil || q.gefragt != 3 {
		t.Errorf("falsche Datei: %v, %d Abfragen", err, q.gefragt)
	}

	// Der Abrechner wird auf den eigenen Kurs hingewiesen.
	muss(t, d.ReicheEin(ctx, rene, nr, 2, ""))
	h, err := d.Steuerhinweise(ctx, anna, lade(t, d, anna, nr))
	muss(t, err)
	if s := strings.Join(h, "\n"); !strings.Contains(s, "1 € = 1,5000 CAD ist von Hand eingetragen") {
		t.Errorf("Hinweise %q", s)
	}
	b.Fremd.Kurs = 0
	if err := d.BelegAendern(ctx, rene, nr, b); err != trip.ErrStand || q.gefragt != 3 {
		t.Errorf("nach dem Einreichen: %v, %d Abfragen", err, q.gefragt)
	}

	// Zurückgegeben: wieder in Euro. Der Verlauf zeigt Betrag und Kurs.
	muss(t, d.Entscheide(ctx, anna, nr, trip.Zurueckgeben, 3, "Bitte Betrag laut Kreditkarte"))
	b.Fremd, b.Positionen = nil, position(16123, 0)
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	r := lade(t, d, rene, nr)
	if x := r.Belege[0]; x.Fremd != nil || x.Betrag != 16123 {
		t.Errorf("in Euro: %+v", x)
	}
	if e := r.Verlauf[len(r.Verlauf)-1].Aenderungen; len(e) != 1 || !strings.Contains(e[0].Alt, "240,00 CAD (1 € = 1,5000 CAD, Kurs von Hand eingetragen), 160,00 €") || strings.Contains(e[0].Neu, "CAD") {
		t.Errorf("Verlauf %+v", e)
	}
}

// Belege können mit einem Datum in der Zukunft erfasst werden. Kurse nicht.
func TestKursNieAusDerZukunft(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	q := &kurse{kurs: 1099000}
	d.HoleKurse(q)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	a := antrag()
	jahre := time.Now().Year() + 1 - a.Von.Year()
	a.Von, a.Bis, a.Essen = a.Von.AddDate(jahre, 0, 0), a.Bis.AddDate(jahre, 0, 0), nil
	nr, err := d.Beantrage(ctx, rene, a)
	muss(t, err)
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
	_, err = d.BelegHinzufuegen(ctx, rene, nr, trip.Beleg{Art: trip.ArtFlug, Datum: a.Von.Format(time.DateOnly), Fremd: &trip.Fremdbetrag{Waehrung: "USD", Betrag: 100}}, png)
	muss(t, err)
	if q.zuletzt.After(time.Now()) {
		t.Errorf("Kurs vom %s abgefragt", q.zuletzt)
	}
}
