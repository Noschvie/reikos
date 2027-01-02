// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// Nach der Genehmigung zählt, wie die Reise tatsächlich verlaufen ist.
func TestReiseAendern(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, err := d.Beantrage(ctx, rene, auslandsantrag())
	muss(t, err)
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
	vorher := lade(t, d, rene, nr)

	// Nichts geändert: kein Eintrag, auch keine neue Berechnung.
	muss(t, d.Aendere(ctx, rene, nr, vorher.Angaben(), 2))
	if nachher := lade(t, d, rene, nr); !reflect.DeepEqual(vorher, nachher) {
		t.Errorf("ohne Änderung gespeichert:\n%+v\n%+v", vorher, nachher)
	}

	a := vorher.Angaben()
	a.Ziel, a.Land, a.Projekt, a.Zweck = "Paris", "FR", "erfunden", "Urlaub" // wird nicht übernommen
	a.Bis = a.Bis.Add(2 * time.Hour)
	a.Essen = map[string]rules.Essen{vorher.Berechnung.Tage[0].Datum: {Mittag: true, Abend: true}}
	soll, err := d.Berechne(func() trip.Antrag { b := a; b.Land = vorher.Land; return b }())
	muss(t, err)
	muss(t, d.Aendere(ctx, rene, nr, a, 2))
	r := lade(t, d, anna, nr)
	if r.Ziel != vorher.Ziel || r.Land != vorher.Land || r.Projekt != vorher.Projekt || r.Zweck != vorher.Zweck || r.Adresse != vorher.Adresse {
		t.Errorf("Genehmigtes geändert: %+v", r.Antrag)
	}
	if !r.Bis.Equal(a.Bis) || !reflect.DeepEqual(r.Berechnung, soll) || r.Stand != trip.Genehmigt {
		t.Errorf("%s %+v, erwartet %+v", r.Bis, r.Berechnung, soll)
	}
	e := r.Verlauf[len(r.Verlauf)-1]
	if len(r.Verlauf) != 3 || e.Person != "rene" || e.Nach != trip.Genehmigt {
		t.Fatalf("Verlauf: %+v", r.Verlauf)
	}
	felder := map[string]trip.Aenderung{}
	for _, x := range e.Aenderungen {
		felder[x.Feld] = x
	}
	if x := felder["Rückkehr"]; x.Alt != vorher.Bis.Format("2.1.2006, 15:04") || x.Neu != a.Bis.Format("2.1.2006, 15:04") {
		t.Errorf("Rückkehr: %+v", x)
	}
	if x := felder["Gestellte Essen"]; x.Alt != "19.1.2027 Mittag" || x.Neu != "18.1.2027 Mittag und Abend" {
		t.Errorf("Essen: %+v", x)
	}
	if x := felder["Pauschalen"]; x.Alt != vorher.Berechnung.Pauschalen().String() || x.Neu != soll.Pauschalen().String() {
		t.Errorf("Pauschalen: %+v", x)
	}
	if len(felder) != 3 {
		t.Errorf("Felder: %+v", felder)
	}

	// Wer die alte Fassung vor sich hat, überschreibt die neue nicht.
	if err := d.Aendere(ctx, rene, nr, vorher.Angaben(), 2); !errors.Is(err, trip.ErrStand) {
		t.Errorf("veraltete Version: %v", err)
	}
	if err := d.ReicheEin(ctx, rene, nr, 2, ""); !errors.Is(err, trip.ErrStand) {
		t.Errorf("veraltet eingereicht: %v", err)
	}
	// Zurück auf den Antrag: Im Verlauf bleibt alles, in Summe ist nichts anders.
	muss(t, d.Aendere(ctx, rene, nr, vorher.Angaben(), 3))
	if r := lade(t, d, rene, nr); len(r.Verlauf) != 4 || len(r.Geaendert()) != 0 || !reflect.DeepEqual(r.Berechnung, vorher.Berechnung) {
		t.Errorf("zurückgenommen: %+v %+v", r.Verlauf, r.Geaendert())
	}
	b := vorher.Angaben()
	b.Bis = b.Von
	if _, ok := errors.AsType[rules.Eingabefehler](d.Aendere(ctx, rene, nr, b, 4)); !ok {
		t.Error("Rückkehr bei der Abfahrt angenommen")
	}
}

func TestReiseAendernRechte(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna, otto := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner), benutzer(t, db, "otto", trip.Reisender)
	for _, stand := range []trip.Stand{trip.Beantragt, trip.Genehmigt, trip.Abgelehnt, trip.Zurueckgezogen, trip.Storniert, trip.Eingereicht, trip.Geprueft, trip.Bezahlt} {
		nr, _ := bis(t, db, d, rene, anna, stand)
		r := lade(t, d, rene, nr)
		a := r.Angaben()
		a.Bis = a.Bis.Add(time.Hour)
		for wer, soll := range map[trip.Benutzer]error{anna: trip.ErrVerboten, otto: trip.ErrNichtGefunden} {
			if err := d.Aendere(ctx, wer, nr, a, len(r.Verlauf)); !errors.Is(err, soll) {
				t.Errorf("%s in %s: %v", wer.Name, stand, err)
			}
		}
		err := d.Aendere(ctx, rene, nr, a, len(r.Verlauf))
		if nach, ok := map[trip.Stand]trip.Stand{trip.Beantragt: trip.Beantragt, trip.Genehmigt: trip.Genehmigt,
			trip.Abgelehnt: trip.Beantragt, trip.Zurueckgezogen: trip.Beantragt}[stand]; ok {
			muss(t, err)
			if n := lade(t, d, rene, nr); n.Stand != nach || !n.Bis.Equal(a.Bis) || len(n.Verlauf) != len(r.Verlauf)+1 {
				t.Errorf("in %s: %+v", stand, n)
			}
			continue
		}
		if !errors.Is(err, trip.ErrStand) {
			t.Errorf("in %s: %v", stand, err)
		}
		if n := lade(t, d, rene, nr); !reflect.DeepEqual(r, n) {
			t.Errorf("in %s trotzdem geändert", stand)
		}
	}
}

// Ab dem ersten Einreichen steht jede Änderung an Belegen im Verlauf.
func TestBelegeImVerlauf(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, id := bis(t, db, d, rene, anna, trip.Genehmigt)
	b := taxi(1900)
	b.ID = id
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	if r := lade(t, d, rene, nr); len(r.Verlauf) != 2 {
		t.Errorf("Entwurf im Verlauf: %+v", r.Verlauf)
	}
	muss(t, d.ReicheEin(ctx, rene, nr, 2, " Beleg kommt nach "))
	if r := lade(t, d, anna, nr); r.Verlauf[2].Bemerkung != "Beleg kommt nach" {
		t.Errorf("Bemerkung: %+v", r.Verlauf[2])
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Zurueckgeben, 3, "Betrag?"))

	muss(t, d.BelegAendern(ctx, rene, nr, b)) // unverändert
	b.Positionen = position(1840, 100)
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	zweiter, err := d.BelegHinzufuegen(ctx, rene, nr, taxi(500), png)
	muss(t, err)
	r := lade(t, d, rene, nr)
	if len(r.Verlauf) != 6 {
		t.Fatalf("Verlauf: %+v", r.Verlauf)
	}
	soll := []trip.Aenderung{
		{Feld: "Beleg „Taxi“", Alt: "Taxi, 18.1.2027, 19,00 € (10 %, USt 1,73 €)", Neu: "Taxi, 18.1.2027, 18,40 € (10 %, USt 1,67 €)", Beleg: id},
		{Feld: "Beleg „Taxi“", Neu: "Taxi, 18.1.2027, 5,00 € (10 %, USt 0,45 €)", Beleg: zweiter},
	}
	if g := r.Geaendert(); !reflect.DeepEqual(g, soll) {
		t.Errorf("%+v\nerwartet %+v", g, soll)
	}
	muss(t, d.BelegLoeschen(ctx, rene, nr, zweiter))
	r = lade(t, d, rene, nr)
	if g := r.Geaendert(); !reflect.DeepEqual(g, soll[:1]) || r.Verlauf[6].Aenderungen[0].Alt != soll[1].Neu {
		t.Errorf("gelöscht: %+v %+v", g, r.Verlauf)
	}
}

// Liegt der steuerpflichtige Tag nach der Änderung außerhalb der Reise,
// entscheidet der Abrechner neu.
func TestSteuertagNachAenderung(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, _ := bis(t, db, d, rene, anna, trip.Eingereicht)
	r := lade(t, d, rene, nr)
	letzter := r.Berechnung.Tage[len(r.Berechnung.Tage)-1].Datum
	muss(t, d.SteuerSpeichern(ctx, anna, nr, trip.Steuerangaben{PflichtigAb: letzter, Version: 3}))
	muss(t, d.Entscheide(ctx, anna, nr, trip.Zurueckgeben, 4, "Zeiten?"))
	a := r.Angaben()
	a.Von = a.Von.Add(time.Hour)
	muss(t, d.Aendere(ctx, rene, nr, a, 5))
	if r := lade(t, d, anna, nr); r.PflichtigAb != letzter {
		t.Errorf("Tag in der Reise verloren: %q", r.PflichtigAb)
	}
	a.Bis = a.Bis.AddDate(0, 0, -1)
	muss(t, d.Aendere(ctx, rene, nr, a, 6))
	r = lade(t, d, anna, nr)
	l := r.Verlauf[6].Aenderungen
	if r.PflichtigAb != "" || l[len(l)-1].Feld != "Steuerpflichtig ab" {
		t.Errorf("%q %+v", r.PflichtigAb, l)
	}
}

// Vor der Genehmigung lässt sich alles ändern, auch das Ziel. Wer den Antrag
// vorher geöffnet hat, genehmigt nicht die neue Fassung.
func TestAntragAendern(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	vorher := lade(t, d, rene, nr)
	muss(t, d.Aendere(ctx, rene, nr, vorher.Angaben(), 1)) // unverändert
	a := auslandsantrag()
	muss(t, d.Aendere(ctx, rene, nr, a, 1))
	r := lade(t, d, anna, nr)
	if r.Nummer != nr || r.Ziel != a.Ziel || r.Land != a.Land || r.Zweck != a.Zweck || r.Adresse != a.Adresse || !r.Ausreise.Equal(a.Ausreise) || len(r.Verlauf) != 2 {
		t.Errorf("nicht übernommen: %+v", r)
	}
	if x := r.Verlauf[1].Aenderungen[0]; x.Feld != "Ziel" || x.Alt == x.Neu {
		t.Errorf("Verlauf: %+v", r.Verlauf[1])
	}
	if g := r.Geaendert(); g != nil {
		t.Errorf("vor der ersten Entscheidung: %+v", g)
	}
	if err := d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""); !errors.Is(err, trip.ErrStand) {
		t.Errorf("alte Fassung genehmigt: %v", err)
	}
	a.Zweck = " "
	if err := d.Aendere(ctx, rene, nr, a, 2); err == nil {
		t.Error("ohne Zweck gespeichert")
	}

	// Nach der Ablehnung zählt nur, was seither geändert wurde.
	muss(t, d.Entscheide(ctx, anna, nr, trip.Ablehnen, 2, "Zweck?"))
	a.Zweck = "Abnahme beim Kunden"
	muss(t, d.Aendere(ctx, rene, nr, a, 3))
	r = lade(t, d, anna, nr)
	soll := []trip.Aenderung{{Feld: "Reisezweck", Alt: auslandsantrag().Zweck, Neu: a.Zweck}}
	if g := r.Geaendert(); r.Stand != trip.Beantragt || !reflect.DeepEqual(g, soll) {
		t.Errorf("%s %+v", r.Stand, g)
	}
	// Zurückziehen und unverändert neu senden.
	muss(t, d.ZieheZurueck(ctx, rene, nr, 4, " doch nicht "))
	muss(t, d.Aendere(ctx, rene, nr, lade(t, d, rene, nr).Angaben(), 5))
	r = lade(t, d, anna, nr)
	if r.Stand != trip.Beantragt || len(r.Verlauf) != 6 || r.Verlauf[4].Bemerkung != "doch nicht" || len(r.Verlauf[5].Aenderungen) != 0 {
		t.Errorf("neu gesendet: %+v", r.Verlauf)
	}
	// Ab der Genehmigung beginnt der Vergleich neu.
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 6, ""))
	if g := lade(t, d, anna, nr).Geaendert(); len(g) != 0 {
		t.Errorf("nach der Genehmigung: %+v", g)
	}
}

func TestStornieren(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna, otto := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner), benutzer(t, db, "otto", trip.Reisender)
	nr, beleg := bis(t, db, d, rene, anna, trip.Genehmigt)
	eingabe := func(was string, err error) {
		t.Helper()
		if _, ok := errors.AsType[rules.Eingabefehler](err); !ok {
			t.Errorf("%s: %v", was, err)
		}
	}
	eingabe("mit Beleg", d.Storniere(ctx, rene, nr, 2, "abgesagt"))
	// Kommt der Beleg erst nach der Prüfung im Dienst dazu, hält der Speicher auf.
	if err := db.Wechsle(ctx, nr, trip.Wechsel{Von: trip.Genehmigt, Nach: trip.Storniert, Version: 2, Person: rene.ID, OhneBelege: true}); !errors.Is(err, trip.ErrStand) {
		t.Errorf("Speicher mit Beleg: %v", err)
	}
	muss(t, d.BelegLoeschen(ctx, rene, nr, beleg))
	eingabe("ohne Grund", d.Storniere(ctx, rene, nr, 2, " "))
	for wer, soll := range map[trip.Benutzer]error{anna: trip.ErrVerboten, otto: trip.ErrNichtGefunden} {
		if err := d.Storniere(ctx, wer, nr, 2, "abgesagt"); !errors.Is(err, soll) {
			t.Errorf("%s storniert: %v", wer.Name, err)
		}
		if err := d.ZieheZurueck(ctx, wer, nr, 2, ""); !errors.Is(err, soll) {
			t.Errorf("%s zieht zurück: %v", wer.Name, err)
		}
	}
	if err := d.Storniere(ctx, rene, nr, 1, "abgesagt"); !errors.Is(err, trip.ErrStand) {
		t.Errorf("veraltete Version: %v", err)
	}
	muss(t, d.Storniere(ctx, rene, nr, 2, " abgesagt "))
	if r := lade(t, d, anna, nr); r.Stand != trip.Storniert || r.Verlauf[2].Bemerkung != "abgesagt" {
		t.Errorf("%+v", r)
	}
}

// Nach dem Wiederöffnen fehlt die Reise in der Auswertung, bis sie erneut
// geprüft ist. Der Verlauf hält alte und neue Erstattung fest.
func TestWiederOeffnen(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna, otto := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner), benutzer(t, db, "otto", trip.Abrechner)
	nr, beleg := bis(t, db, d, rene, anna, trip.Geprueft)
	alt := lade(t, d, anna, nr).Erstattung()
	summe := func(soll rules.Cent) {
		t.Helper()
		a, err := d.Auswertung(ctx, anna, trip.Filter{Zeitraum: "2027-01"})
		muss(t, err)
		if a.Steuer.Summe.Betrag != soll {
			t.Errorf("Auswertung: %s, erwartet %s", a.Steuer.Summe.Betrag, soll)
		}
	}
	summe(alt)
	if err := d.Entscheide(ctx, rene, nr, trip.Wiederoeffnen, 4, "Betrag falsch"); !errors.Is(err, trip.ErrVerboten) {
		t.Errorf("als Reisender: %v", err)
	}
	muss(t, d.Entscheide(ctx, otto, nr, trip.Wiederoeffnen, 4, "Betrag falsch"))
	summe(0)
	if r := lade(t, d, anna, nr); !r.WiederGeoeffnet() || r.Verlauf[4].Bemerkung != "Betrag falsch" {
		t.Errorf("%+v", r.Verlauf)
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Zurueckgeben, 5, "Bitte Betrag berichtigen"))
	b := taxi(1500)
	b.ID = beleg
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	muss(t, d.ReicheEin(ctx, rene, nr, 7, ""))
	r := lade(t, d, anna, nr)
	g := r.Geaendert()
	if len(g) != 2 || g[0] != (trip.Aenderung{Feld: "Geprüfte Erstattung", Alt: alt.String(), Neu: "offen"}) || g[1].Beleg != beleg {
		t.Errorf("seit der Prüfung: %+v", g)
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Abschliessen, 8, ""))
	neu := alt - 340
	summe(neu)
	soll := []trip.Aenderung{{Feld: "Geprüfte Erstattung", Alt: alt.String(), Neu: neu.String()}}
	if r = lade(t, d, anna, nr); r.WiederGeoeffnet() || !reflect.DeepEqual(r.Verlauf[8].Aenderungen, soll) {
		t.Errorf("%+v", r.Verlauf[8])
	}

	// Die eigene Abrechnung öffnet jemand anderer.
	eigene, _ := bis(t, db, d, anna, otto, trip.Geprueft)
	if err := d.Entscheide(ctx, anna, eigene, trip.Wiederoeffnen, 4, "weil"); !errors.Is(err, trip.ErrVerboten) {
		t.Errorf("eigene Reise: %v", err)
	}
}
