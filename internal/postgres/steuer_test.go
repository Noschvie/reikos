// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package postgres_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/postgres"
	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
)

func dienstMit(t *testing.T, db *postgres.DB, z regeln.Zahlung) *reise.Dienst {
	t.Helper()
	o, err := regeln.NeuOesterreich(regeln.Kalendertag)
	muss(t, err)
	o, err = o.Mit(z)
	muss(t, err)
	return reise.NeuerDienst(o, db)
}

// eingereicht legt eine Reise samt Belegen an und reicht sie ein.
func eingereicht(t *testing.T, d *reise.Dienst, wer, pruefer reise.Benutzer, a reise.Antrag, belege ...reise.Beleg) (string, int) {
	t.Helper()
	ctx := context.Background()
	nr, err := d.Beantrage(ctx, wer, a)
	muss(t, err)
	muss(t, d.Entscheide(ctx, pruefer, nr, reise.Genehmigen, 1, ""))
	for _, b := range belege {
		_, err := d.BelegHinzufuegen(ctx, wer, nr, b, png)
		muss(t, err)
	}
	muss(t, d.ReicheEin(ctx, wer, nr, 2))
	return nr, 3
}

func lade(t *testing.T, d *reise.Dienst, b reise.Benutzer, nr string) reise.Reise {
	t.Helper()
	r, err := d.Reise(context.Background(), b, nr)
	muss(t, err)
	return r
}

// TestUebersicht rechnet eine Inlandsreise von Hand nach: 35 € Taggeld,
// 20 € Nächtigungsgeld, 400 km, Montag 7:30 bis Mittwoch 15:10, Dienstag ein
// Mittagessen gestellt.
func TestUebersicht(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienstMit(t, db, regeln.Zahlung{TagInland: 3500, NachtInland: 2000, Vorsteuer: true})
	rene, anna := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner)
	a := antrag()
	a.Naechtigung, a.Fahrt, a.Kilometer = regeln.Pauschale, regeln.Privatauto, 400
	restaurant := reise.Beleg{Art: reise.ArtSonstige, Name: "Seminar", Datum: "2027-01-19", Positionen: []reise.Position{
		{Satz: 100, Brutto: 2200, Steuer: 200}, {Satz: 200, Brutto: 1200, Steuer: 201}}} // laut Beleg ein Cent mehr
	nr, v := eingereicht(t, d, rene, anna, a, restaurant,
		reise.Beleg{Art: reise.ArtTreibstoff, Datum: "2027-01-20", Positionen: position(6000, 200)},
		reise.Beleg{Art: reise.ArtHotel, Datum: "2027-01-20", Ausland: true, Positionen: position(5000, 100)})

	r := lade(t, d, anna, nr)
	zeile := func(name string, betrag, pflichtig, vorsteuer regeln.Cent) reise.Steuerzeile {
		return reise.Steuerzeile{Name: name, Betrag: betrag, Frei: betrag - pflichtig, Pflichtig: pflichtig, Vorsteuer: vorsteuer}
	}
	soll := reise.Steuer{
		Zeilen: []reise.Steuerzeile{
			zeile("Taggeld", 3500+1750+3500, 500+250+500, 682), // 75,00 € steuerfrei, davon 1/11
			zeile("Nächtigungsgeld", 4000, 600, 309),           // 34,00 € steuerfrei
			zeile("Kilometergeld", 20000, 0, 0),
			zeile("Belege", 2200+1200+6000+5000, 0, 401),
		},
		Summe:  zeile("Summe", 8750+4000+20000+14400, 1850, 682+309+401),
		Saetze: []reise.Satzsumme{{Satz: 200, Brutto: 7200, Enthalten: 1201, Abziehbar: 201}, {Satz: 100, Brutto: 2200, Enthalten: 200, Abziehbar: 200}, {Satz: 0, Brutto: 5000}},
	}
	if s := r.Steuer(); !reflect.DeepEqual(s, soll) {
		t.Errorf("\n ist  %+v\n soll %+v", s, soll)
	}
	if r.Erstattung() != soll.Summe.Betrag {
		t.Errorf("Erstattung %s", r.Erstattung())
	}

	// Ab Dienstag steuerpflichtig, Treibstoff eines Elektroautos abziehbar.
	tank, ja := r.Belege[1].ID, true
	angaben := reise.Steuerangaben{PflichtigAb: "2027-01-19", PflichtigNacht: true, Abzug: map[int64]*bool{tank: &ja}, Version: v}
	muss(t, d.SteuerSpeichern(ctx, anna, nr, angaben))
	r = lade(t, d, anna, nr)
	s := r.Steuer()
	if s.Zeilen[0] != zeile("Taggeld", 8750, 500+1750+3500, 273) || s.Zeilen[1] != zeile("Nächtigungsgeld", 4000, 300+2000, 155) || s.Zeilen[3].Vorsteuer != 1401 {
		t.Errorf("nach der Entscheidung: %+v", s.Zeilen)
	}
	if e := r.Verlauf[len(r.Verlauf)-1]; e.Nach != reise.Eingereicht || e.Bemerkung != "Taggeld und Nächtigungsgeld ab 19.1.2027 steuerpflichtig, Beleg „Treibstoff“ mit Vorsteuer" {
		t.Errorf("Verlauf %+v", e)
	}
	// Mit veralteter Seite oder unpassendem Tag wird nichts gespeichert.
	angaben.PflichtigAb = "2027-01-20"
	if err := d.SteuerSpeichern(ctx, anna, nr, angaben); !errors.Is(err, reise.ErrStand) {
		t.Errorf("veraltete Seite: %v", err)
	}
	angaben.PflichtigAb = "2027-01-21"
	if _, ok := errors.AsType[regeln.Eingabefehler](d.SteuerSpeichern(ctx, anna, nr, angaben)); !ok {
		t.Error("Tag außerhalb der Reise angenommen")
	}
	angaben = reise.Steuerangaben{Version: v + 1, Abzug: map[int64]*bool{tank + 1000: &ja}}
	if err := d.SteuerSpeichern(ctx, anna, nr, angaben); !errors.Is(err, reise.ErrNichtGefunden) {
		t.Errorf("fremder Beleg: %v", err)
	}

	// Die Entscheidung bleibt nach dem Zurückgeben, bis sich die Art ändert.
	muss(t, d.Entscheide(ctx, anna, nr, reise.Zurueckgeben, v+1, "Betrag prüfen"))
	b := r.Belege[1]
	b.Positionen = position(7200, 200)
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	if x := lade(t, d, rene, nr).Belege[1]; !x.Abziehbar() || x.Betrag != 7200 {
		t.Errorf("Entscheidung verloren: %+v", x)
	}
	b.Art = reise.ArtMaut
	muss(t, d.BelegAendern(ctx, rene, nr, b))
	if lade(t, d, rene, nr).Belege[1].Abziehbar() {
		t.Error("Entscheidung gilt für eine andere Art weiter")
	}
}

func TestVorsteuerNurImInland(t *testing.T) {
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	rene, anna := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner)
	for _, f := range []struct {
		name      string
		a         reise.Antrag
		ein       bool
		vorsteuer regeln.Cent
	}{{"Inland", antrag(), true, 682}, {"Ausland", auslandsantrag(), true, 0}, {"ausgeschaltet", antrag(), false, 0}} {
		d := dienstMit(t, db, regeln.Zahlung{Vorsteuer: f.ein})
		nr, _ := eingereicht(t, d, rene, anna, f.a)
		r := lade(t, d, anna, nr)
		if s := r.Steuer().Summe; s.Vorsteuer != f.vorsteuer || s.Pflichtig != 0 {
			t.Errorf("%s: %+v", f.name, s)
		}
		// Die Einstellung gilt nur für neue Reisen.
		if s := lade(t, dienstMit(t, db, regeln.Zahlung{TagInland: 9900, Vorsteuer: !f.ein}), anna, nr).Steuer(); !reflect.DeepEqual(s, r.Steuer()) {
			t.Errorf("%s: geänderte Einstellung wirkt auf alte Reise", f.name)
		}
	}
}

func TestSteuerhinweise(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna, eva := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner), benutzer(t, db, "eva", reise.Reisender)
	wann := func(ort string, woche int) reise.Antrag { // jeweils Montag bis Mittwoch
		a := antrag()
		a.Ziel, a.Von, a.Bis = ort, a.Von.AddDate(0, 0, 7*woche), a.Bis.AddDate(0, 0, 7*woche)
		return a
	}
	eingereicht(t, d, rene, anna, wann("Graz", 0))
	eingereicht(t, d, eva, anna, wann("Linz", 0))
	abgelehnt, err := d.Beantrage(ctx, rene, wann("Linz", 0))
	muss(t, err)
	muss(t, d.Entscheide(ctx, anna, abgelehnt, reise.Ablehnen, 1, "doppelt"))

	hinweise := func(nr string) string {
		h, err := d.Steuerhinweise(ctx, anna, lade(t, d, anna, nr))
		muss(t, err)
		return strings.Join(h, "\n")
	}
	linz, _ := eingereicht(t, d, rene, anna, wann("Linz", 1))
	if h := hinweise(linz); h != "" {
		t.Errorf("fremde oder abgelehnte Reisen gezählt: %s", h)
	}
	essen := reise.Beleg{Art: reise.ArtVerpflegung, Datum: "2027-01-26", Positionen: []reise.Position{{Satz: 100, Brutto: 1100, Steuer: 150}}}
	graz, _ := eingereicht(t, d, rene, anna, wann(" graz ", 1), essen)
	h := hinweise(graz)
	for _, s := range []string{"6 Tage durchgehend oder wöchentlich, davon 3 auf früheren Reisen", "ab 27.1.2027", "kürzt das steuerfreie Taggeld", "1,50 € passt nicht zu 10 % aus 11,00 €"} {
		if !strings.Contains(h, s) {
			t.Errorf("%q fehlt in %s", s, h)
		}
	}
	// München und Zürich werden getrennt gezählt.
	lang := auslandsantrag()
	lang.Bis, lang.Einreise = lang.Bis.AddDate(0, 0, 4), lang.Einreise.AddDate(0, 0, 4)
	nr, _ := eingereicht(t, d, rene, anna, lang)
	if h := hinweise(nr); !strings.Contains(h, "Zürich: 6 Tage") || strings.Contains(h, "München") {
		t.Errorf("mehrere Orte: %s", h)
	}
	if _, err := d.Steuerhinweise(ctx, rene, lade(t, d, rene, graz)); !errors.Is(err, reise.ErrVerboten) {
		t.Errorf("Hinweise für Reisende: %v", err)
	}
}

func TestAuswertung(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienstMit(t, db, regeln.Zahlung{TagInland: 3500, Vorsteuer: true})
	rene, anna, otto := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner), benutzer(t, db, "otto", reise.Abrechner)
	for _, wer := range []reise.Benutzer{rene, anna} {
		nr, v := eingereicht(t, d, wer, otto, antrag())
		muss(t, d.Entscheide(ctx, otto, nr, reise.Abschliessen, v, ""))
	}
	eingereicht(t, d, rene, otto, antrag()) // noch nicht geprüft
	a, err := d.Auswertung(ctx, anna, "2027-01")
	muss(t, err)
	if s := a.Steuer.Summe; len(a.Reisen) != 2 || s.Betrag != 2*8750 || s.Pflichtig != 2*1250 || s.Vorsteuer != 2*682 {
		t.Errorf("%d Reisen, %+v", len(a.Reisen), s)
	}
	if a, err = d.Auswertung(ctx, anna, "2027-02"); err != nil || len(a.Reisen) != 0 {
		t.Errorf("anderer Monat: %d %v", len(a.Reisen), err)
	}
	if _, err = d.Auswertung(ctx, rene, "2027-01"); !errors.Is(err, reise.ErrVerboten) {
		t.Errorf("als Reisender: %v", err)
	}
}

func TestBelegPruefung(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner)
	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	muss(t, d.Entscheide(ctx, anna, nr, reise.Genehmigen, 1, ""))
	for name, aendere := range map[string]func(*reise.Beleg){
		"Art unbekannt":          func(b *reise.Beleg) { b.Art = "x" },
		"ohne Datum":             func(b *reise.Beleg) { b.Datum = "" },
		"Tippfehler im Jahr":     func(b *reise.Beleg) { b.Datum = "2017-01-18" },
		"ohne Betrag":            func(b *reise.Beleg) { b.Positionen = nil },
		"Betrag null":            func(b *reise.Beleg) { b.Positionen = position(0, 100) },
		"zu viele Beträge":       func(b *reise.Beleg) { b.Positionen = make([]reise.Position, 7) },
		"deutscher Satz":         func(b *reise.Beleg) { b.Positionen = position(1900, 190) },
		"Satz galt noch nicht":   func(b *reise.Beleg) { b.Datum, b.Positionen = "2026-06-30", position(1000, 49) },
		"Steuer bei 0 %":         func(b *reise.Beleg) { b.Positionen[0] = reise.Position{Brutto: 1000, Steuer: 1} },
		"Steuer über dem Betrag": func(b *reise.Beleg) { b.Positionen[0].Steuer = 1100 },
		"Steuer negativ":         func(b *reise.Beleg) { b.Positionen[0].Steuer = -1 },
	} {
		b := reise.Beleg{Art: reise.ArtTaxi, Datum: "2027-01-18", Positionen: position(1100, 100)}
		aendere(&b)
		_, err := d.BelegHinzufuegen(ctx, rene, nr, b, png)
		if _, ok := errors.AsType[regeln.Eingabefehler](err); !ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Das Update darf an Reisen und Belegen aus der vorigen Version nichts ändern.
func TestMigrationVonVersion2(t *testing.T) {
	ctx := context.Background()
	adresse := pgtest.Adresse(t)
	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(ctx)
	for _, datei := range []string{"001_start.sql", "002_ausland.sql"} {
		b, err := os.ReadFile("schritte/" + datei)
		muss(t, err)
		_, err = c.Exec(ctx, string(b))
		muss(t, err)
	}
	_, err = c.Exec(ctx, `
		CREATE TABLE schritte (nummer integer PRIMARY KEY, zeit timestamptz NOT NULL DEFAULT now());
		INSERT INTO schritte (nummer) VALUES (1), (2);
		INSERT INTO benutzer (anbieter, kennung, name, rolle) VALUES ('test', 'rene', 'rene', 'reisender');
		INSERT INTO reisen (nummer, inhaber, stand, ziel, projekt, zweck, adresse, von, bis, fahrt, kilometer, naechtigung, berechnung, land)
		VALUES ('R-2027-001', 1, 'eingereicht', 'Graz', 'p', 'z', '', '2027-01-18 08:00', '2027-01-19 20:00', 'bahn', 0, 'pauschal',
			'{"Methode":"kalendertag","Tage":[{"Datum":"2027-01-18","Zwoelftel":12,"Betrag":3000,"Anteile":[{"Land":"AT","Zwoelftel":12,"Satz":3000,"Betrag":3000}]},
			{"Datum":"2027-01-19","Zwoelftel":12,"Betrag":3000,"Anteile":[{"Land":"AT","Zwoelftel":12,"Satz":3000,"Betrag":3000}]}],
			"Nachtliste":[{"Datum":"2027-01-19","Land":"AT","Satz":1700}],"Naechte":1,"TagSatz":3000,"NachtSatz":1700,"Taggeld":6000,"Naechtigung":1700}', 'AT');
		INSERT INTO belege (reise, art, name, betrag, steuer, typ, datei)
		SELECT 1, 'sonstige', 'b', betrag, steuer, 'image/png', '' FROM generate_series(1, 400) betrag, unnest(ARRAY[0, 10, 13, 20]) steuer`)
	muss(t, err)
	db := pgtest.Oeffne(t, adresse)
	r, err := db.Reise(ctx, "R-2027-001")
	muss(t, err)
	if s := r.Steuer().Summe; r.Berechnung.Pauschalen() != 7700 || r.Belegsumme() != 4*400*401/2 || s.Pflichtig != 0 {
		t.Errorf("Pauschalen %s, Belege %s, %+v", r.Berechnung.Pauschalen(), r.Belegsumme(), s)
	}
	if s := r.Steuer(); s.Zeilen[0].Vorsteuer != 0 || s.Zeilen[1].Vorsteuer != 0 {
		t.Errorf("Vorsteuer aus alten Pauschalen: %+v", s.Zeilen)
	}
	if len(r.Belege) != 1600 {
		t.Fatalf("%d Belege", len(r.Belege))
	}
	for _, b := range r.Belege {
		p := b.Positionen[0]
		n := 100 + p.Satz/10
		alt := regeln.Cent((2*int(b.Betrag)*p.Satz/10 + n) / (2 * n)) // so rechnete die vorige Version
		if len(b.Positionen) != 1 || p.Brutto != b.Betrag || p.Steuer != alt || b.Umsatzsteuer() != alt || b.Datum != "" {
			t.Fatalf("%+v, vorher %s", b, alt)
		}
	}
	if !r.Von.Equal(time.Date(2027, 1, 18, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("Beginn %s", r.Von)
	}
}
