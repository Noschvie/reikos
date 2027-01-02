// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/trip"
)

// Jede Reise steht dort, wo jemand am Zug ist, und das Dringendste vorne.
func TestStartseiteAbrechner(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna, otto := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner), benutzer(t, db, "otto", trip.Abrechner)

	am := func(tag, tage int) trip.Antrag {
		a := antrag()
		a.Essen = nil
		a.Von = time.Date(2027, 1, tag, 8, 0, 0, 0, time.UTC)
		a.Bis = a.Von.AddDate(0, 0, tage-1).Add(8 * time.Hour)
		return a
	}
	lege := func(wer trip.Benutzer, a trip.Antrag) string {
		t.Helper()
		nr, err := d.Beantrage(ctx, wer, a)
		muss(t, err)
		return nr
	}
	entscheide := func(nr string, e trip.Entscheidung, version int) {
		t.Helper()
		muss(t, d.Entscheide(ctx, otto, nr, e, version, "Grund"))
	}
	genehmigt := func(a trip.Antrag) string {
		nr := lege(rene, a)
		entscheide(nr, trip.Genehmigen, 1)
		return nr
	}

	spaeter, frueher := lege(rene, am(28, 1)), lege(rene, am(25, 1))
	woanders := am(13, 1)
	woanders.Ziel = "Linz"
	lang, kurz := genehmigt(am(4, 6)), genehmigt(woanders) // sechs Tage am Stück
	muss(t, d.ReicheEin(ctx, rene, lang, 2, ""))
	muss(t, d.ReicheEin(ctx, rene, kurz, 2, ""))
	// Steuerliche Angaben sind kein Wechsel, die Wartezeit läuft weiter.
	muss(t, d.SteuerSpeichern(ctx, otto, lang, trip.Steuerangaben{PflichtigAb: "2027-01-09", Version: 3}))
	zurueck := genehmigt(am(14, 1))
	muss(t, d.ReicheEin(ctx, rene, zurueck, 2, ""))
	entscheide(zurueck, trip.Zurueckgeben, 3)
	vorbei := genehmigt(am(12, 1))
	genehmigt(am(20, 1)) // endet genau jetzt
	entscheide(lege(rene, am(11, 1)), trip.Ablehnen, 1)
	fertig := genehmigt(am(15, 1))
	muss(t, d.ReicheEin(ctx, rene, fertig, 2, ""))
	entscheide(fertig, trip.Abschliessen, 3)
	// Zurückgezogen und storniert ist nirgends offen und zählt auch nicht für
	// die Grenze von 5 Tagen bei der kurzen Reise nach Linz.
	muss(t, d.ZieheZurueck(ctx, rene, lege(rene, am(27, 1)), 1, ""))
	entfaellt := am(4, 6)
	entfaellt.Ziel = "Linz"
	muss(t, d.Storniere(ctx, rene, genehmigt(entfaellt), 2, "abgesagt"))
	eigene := lege(anna, am(26, 1))

	jetzt := time.Date(2027, 1, 20, 16, 0, 0, 0, time.UTC)
	u, err := d.Uebersicht(ctx, anna, jetzt)
	muss(t, err)
	nummern := func(l []trip.Offen) (n []string) {
		for _, o := range l {
			n = append(n, o.Nummer)
		}
		return n
	}
	for name, f := range map[string][2][]string{
		"Anträge":      {nummern(u.Antraege), {frueher, spaeter}},
		"Abrechnungen": {nummern(u.Abrechnungen), {lang, kurz}},
		"ausständig":   {nummern(u.Ausstaendig), {vorbei, zurueck}},
	} {
		if !slices.Equal(f[0], f[1]) {
			t.Errorf("%s: %v, erwartet %v", name, f[0], f[1])
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	if !u.Abrechnungen[0].Frist || u.Abrechnungen[1].Frist {
		t.Error("die Grenze von 5 Tagen gilt nur für die lange Reise")
	}
	if u.Ausstaendig[0].Zurueckgegeben || !u.Ausstaendig[1].Zurueckgegeben {
		t.Error("zurückgegeben falsch erkannt")
	}
	if v := lade(t, d, rene, lang).Verlauf; len(v) != 4 || !u.Abrechnungen[0].Seit.Equal(v[2].Zeit) {
		t.Errorf("wartet seit %s, Verlauf %v", u.Abrechnungen[0].Seit, v)
	}

	u, err = d.Uebersicht(ctx, otto, jetzt)
	muss(t, err)
	if got := nummern(u.Antraege); !slices.Equal(got, []string{frueher, eigene, spaeter}) {
		t.Errorf("Otto sieht %v", got)
	}
	if _, err := d.Uebersicht(ctx, rene, jetzt); !errors.Is(err, trip.ErrVerboten) {
		t.Errorf("als Reisender: %v", err)
	}
}
