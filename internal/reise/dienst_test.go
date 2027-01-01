// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package reise_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
)

// merker ist ein Speicher für eine einzige Reise. Er hält fest, was der
// Dienst nach allen Prüfungen schreiben wollte. Ablauf und Gleichzeitigkeit
// prüfen die Tests in internal/postgres.
type merker struct {
	reise.Speicher
	r          reise.Reise
	angelegt   []reise.Reise
	gewechselt []reise.Wechsel
	belege     []reise.Beleg
}

func (m *merker) Reise(context.Context, string) (reise.Reise, error) { return m.r, nil }

func (m *merker) Anlegen(_ context.Context, r reise.Reise) (string, error) {
	m.angelegt = append(m.angelegt, r)
	return "R-2027-001", nil
}

func (m *merker) Wechsle(_ context.Context, _ string, w reise.Wechsel) error {
	m.gewechselt = append(m.gewechselt, w)
	return nil
}

func (m *merker) BelegAnlegen(_ context.Context, _ string, _ reise.Stand, b reise.Beleg, _ []byte) (int64, error) {
	m.belege = append(m.belege, b)
	return 1, nil
}

func (m *merker) BelegAendern(_ context.Context, _ string, _ reise.Stand, b reise.Beleg) error {
	m.belege = append(m.belege, b)
	return nil
}

var (
	rene = reise.Benutzer{ID: 1, Name: "Rene Reisender", Rolle: reise.Reisender}
	anna = reise.Benutzer{ID: 2, Name: "Anna Abrechner", Rolle: reise.Abrechner}
)

func neu(t *testing.T) (*reise.Dienst, *merker) {
	t.Helper()
	o, err := regeln.NeuOesterreich(regeln.Kalendertag)
	if err != nil {
		t.Fatal(err)
	}
	m := &merker{r: reise.Reise{Inhaber: rene, Stand: reise.Genehmigt, Antrag: nachGraz()}}
	return reise.NeuerDienst(o, m), m
}

func zeit(tag, stunde, minute int) time.Time {
	return time.Date(2027, 1, tag, stunde, minute, 0, 0, time.UTC)
}

func nachGraz() reise.Antrag {
	return reise.Antrag{Ziel: "Graz", Land: regeln.Inland, Projekt: reise.Projekte[0], Zweck: "Workshop",
		Von: zeit(18, 7, 30), Bis: zeit(20, 15, 10), Fahrt: regeln.Bahn, Naechtigung: regeln.Hotel}
}

func nachMuenchen() reise.Antrag {
	a := nachGraz()
	a.Ziel, a.Land, a.Adresse = "München", "DE", "Muster GmbH, Beispielstraße 1"
	a.Ausreise, a.Einreise = zeit(18, 10, 20), zeit(20, 12, 15)
	return a
}

// eingabefehler sagt, ob die reisende Person den Fehler selbst beheben kann.
func eingabefehler(err error) bool {
	_, ok := errors.AsType[regeln.Eingabefehler](err)
	return ok
}

// 200 Zeichen sind erlaubt, gezählt werden Zeichen und nicht Bytes.
func TestTextlaengen(t *testing.T) {
	ctx := context.Background()
	d, m := neu(t)
	weiter := func(ort string) reise.Antrag {
		a := nachMuenchen()
		a.Weitere = []reise.Etappe{{Ab: zeit(19, 13, 0), Ort: ort, Land: "CH"}}
		return a
	}
	for name, mit := range map[string]func(string) error{
		"Ziel":  func(s string) error { a := nachGraz(); a.Ziel = s; _, err := d.Beantrage(ctx, rene, a); return err },
		"Zweck": func(s string) error { a := nachGraz(); a.Zweck = s; _, err := d.Beantrage(ctx, rene, a); return err },
		"Adresse": func(s string) error {
			a := nachMuenchen()
			a.Adresse = s
			_, err := d.Beantrage(ctx, rene, a)
			return err
		},
		"weiterer":    func(s string) error { _, err := d.Beantrage(ctx, rene, weiter(s)); return err },
		"Bezeichnung": func(s string) error { b := taxi(); b.Name = s; return d.BelegAendern(ctx, rene, "x", b) },
	} {
		if err := mit(strings.Repeat("ß", 200)); err != nil {
			t.Errorf("%s mit 200 Zeichen: %v", name, err)
		}
		if err := mit(strings.Repeat("ß", 201)); !eingabefehler(err) {
			t.Errorf("%s mit 201 Zeichen: %v", name, err)
		}
	}
	m.r.Stand = reise.Eingereicht
	if err := d.Entscheide(ctx, anna, "x", reise.Zurueckgeben, 1, strings.Repeat("ß", 1000)); err != nil {
		t.Errorf("Bemerkung mit 1000 Zeichen: %v", err)
	}
	if err := d.Entscheide(ctx, anna, "x", reise.Zurueckgeben, 1, strings.Repeat("ß", 1001)); !eingabefehler(err) {
		t.Errorf("Bemerkung mit 1001 Zeichen: %v", err)
	}
}

// PostgreSQL speichert weder Nullzeichen noch ungültiges UTF-8. Das muss als
// Eingabefehler enden, nicht als Störung.
func TestUnlesbareZeichen(t *testing.T) {
	ctx := context.Background()
	d, m := neu(t)
	for _, s := range []string{"a\x00b", "a\xffb"} {
		for name, err := range map[string]error{
			"Ziel":    func() error { a := nachGraz(); a.Ziel = s; _, err := d.Beantrage(ctx, rene, a); return err }(),
			"Zweck":   func() error { a := nachGraz(); a.Zweck = s; _, err := d.Beantrage(ctx, rene, a); return err }(),
			"Adresse": func() error { a := nachMuenchen(); a.Adresse = s; _, err := d.Beantrage(ctx, rene, a); return err }(),
			"weiterer Ort": func() error {
				a := nachMuenchen()
				a.Weitere = []reise.Etappe{{Ab: zeit(19, 13, 0), Ort: s, Land: "CH"}}
				_, err := d.Beantrage(ctx, rene, a)
				return err
			}(),
			"Bezeichnung": func() error { b := taxi(); b.Name = s; return d.BelegAendern(ctx, rene, "x", b) }(),
			"Bemerkung":   d.Entscheide(ctx, anna, "x", reise.Genehmigen, 1, s),
		} {
			if !eingabefehler(err) {
				t.Errorf("%s %q: %v", name, s, err)
			}
		}
	}
	if len(m.angelegt)+len(m.gewechselt)+len(m.belege) > 0 {
		t.Error("trotzdem gespeichert")
	}
}

// Gespeichert wird nur, was zur Art der Reise passt.
func TestAntragWirdBereinigt(t *testing.T) {
	d, m := neu(t)
	a := nachMuenchen()
	a.Ziel, a.Zweck, a.Kilometer = "  München ", "\tPartnertreffen\n", 870
	a.Weitere = []reise.Etappe{{Ab: zeit(19, 13, 0), Ort: " Zürich ", Land: "CH"}}
	inland := a
	inland.Land, inland.Ziel, inland.Fahrt = regeln.Inland, "Salzburg", regeln.Privatauto
	for _, x := range []reise.Antrag{a, inland} {
		if _, err := d.Beantrage(context.Background(), rene, x); err != nil {
			t.Fatal(err)
		}
	}
	if a.Weitere[0].Ort != " Zürich " {
		t.Error("die Eingabe der aufrufenden Seite wurde verändert")
	}
	aus, in := m.angelegt[0], m.angelegt[1]
	if aus.Ziel != "München" || aus.Zweck != "Partnertreffen" || aus.Weitere[0].Ort != "Zürich" {
		t.Errorf("Leerzeichen: %+v", aus.Antrag)
	}
	if aus.Kilometer != 0 || in.Kilometer != 870 || in.Berechnung.Fahrt != 43500 {
		t.Errorf("Kilometer %d mit der Bahn, %d mit dem Auto, %s", aus.Kilometer, in.Kilometer, in.Berechnung.Fahrt)
	}
	if in.Adresse != "" || !in.Ausreise.IsZero() || !in.Einreise.IsZero() || in.Weitere != nil {
		t.Errorf("Angaben zur Grenze bei einer Inlandsreise: %+v", in.Antrag)
	}
	for _, r := range m.angelegt {
		if r.Stand != reise.Beantragt || r.Inhaber != rene {
			t.Errorf("angelegt als %s für %s", r.Stand, r.Inhaber.Name)
		}
	}
}

func TestEtappen(t *testing.T) {
	ort := func(tag, stunde int, land string) reise.Etappe {
		return reise.Etappe{Ab: zeit(tag, stunde, 0), Ort: "Ort", Land: land}
	}
	var zehn []reise.Etappe
	for i := range 10 {
		zehn = append(zehn, ort(19, 6+i, []string{"CH", "DE"}[i%2]))
	}
	d, _ := neu(t)
	for name, f := range map[string]struct {
		etappen []reise.Etappe
		ok      bool
	}{
		"zehn weitere Orte":        {zehn, true},
		"elf weitere Orte":         {append(zehn[:10:10], ort(20, 8, "CH")), false},
		"vor der Ausreise":         {[]reise.Etappe{ort(18, 9, "CH")}, false},
		"nach der Einreise":        {[]reise.Etappe{ort(20, 13, "CH")}, false},
		"falsche Reihenfolge":      {[]reise.Etappe{ort(19, 15, "CH"), ort(19, 14, "FR")}, false},
		"unbekanntes Land":         {[]reise.Etappe{ort(19, 15, "XX")}, false},
		"zwischendurch ein Inland": {[]reise.Etappe{ort(19, 9, "AT"), ort(19, 15, "DE")}, true},
	} {
		a := nachMuenchen()
		a.Weitere = f.etappen
		if _, err := d.Beantrage(context.Background(), rene, a); f.ok && err != nil || !f.ok && !eingabefehler(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func taxi() reise.Beleg {
	return reise.Beleg{ID: 1, Art: reise.ArtTaxi, Datum: "2027-01-18", Positionen: []reise.Position{{Satz: 100, Brutto: 1840, Steuer: 167}}}
}

// Entscheidend ist der Inhalt der Datei, nicht ihr Name.
func TestDateitypen(t *testing.T) {
	d, m := neu(t)
	for name, f := range map[string]struct{ inhalt, typ string }{
		"PNG":             {"\x89PNG\r\n\x1a\nrest", "image/png"},
		"JPEG":            {"\xff\xd8\xff\xe0rest", "image/jpeg"},
		"PDF":             {"%PDF-1.7\nrest", "application/pdf"},
		"leer":            {"", ""},
		"Text":            {"Rechnung 18,40", ""},
		"HTML":            {"<!DOCTYPE html><script>alert(1)</script>", ""},
		"SVG":             {`<?xml version="1.0"?><svg onload="alert(1)"/>`, ""},
		"GIF":             {"GIF89a", ""},
		"WebP":            {"RIFF\x00\x00\x00\x00WEBPVP8 ", ""}, // pdf-Export könnte es nicht einbetten
		"ZIP":             {"PK\x03\x04", ""},
		"PDF nach HTML":   {"<html>%PDF-1.7", ""},
		"PNG abgebrochen": {"\x89PNG", ""},
	} {
		m.belege = nil
		_, err := d.BelegHinzufuegen(context.Background(), rene, "x", taxi(), []byte(f.inhalt))
		if f.typ == "" {
			if !eingabefehler(err) || len(m.belege) > 0 {
				t.Errorf("%s angenommen: %v", name, err)
			}
		} else if err != nil || m.belege[0].Typ != f.typ {
			t.Errorf("%s: %+v %v", name, m.belege, err)
		}
	}
}

func TestBelegangaben(t *testing.T) {
	d, m := neu(t)
	for name, f := range map[string]struct {
		aendere func(*reise.Beleg)
		ok      bool
	}{
		"ein Cent":            {func(b *reise.Beleg) { b.Positionen = []reise.Position{{Satz: 100, Brutto: 1}} }, true},
		"null":                {func(b *reise.Beleg) { b.Positionen = []reise.Position{{Satz: 100, Brutto: 0}} }, false},
		"negativ":             {func(b *reise.Beleg) { b.Positionen = []reise.Position{{Satz: 100, Brutto: -1}} }, false},
		"Art fehlt":           {func(b *reise.Beleg) { b.Art = "" }, false},
		"Art unbekannt":       {func(b *reise.Beleg) { b.Art = "krankenkosten" }, false},
		"Art großgeschrieben": {func(b *reise.Beleg) { b.Art = "Taxi" }, false},
	} {
		b := taxi()
		f.aendere(&b)
		if err := d.BelegAendern(context.Background(), rene, "x", b); f.ok && err != nil || !f.ok && !eingabefehler(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Ohne Bezeichnung steht die Art dort.
	for _, a := range reise.Arten {
		m.belege = nil
		b := taxi()
		b.Art, b.Name = a.Art, "  "
		if err := d.BelegAendern(context.Background(), rene, "x", b); err != nil || m.belege[0].Name != a.Name {
			t.Errorf("%s: %+v %v", a.Art, m.belege, err)
		}
	}
}

func TestEntscheidungen(t *testing.T) {
	d, m := neu(t)
	for e, f := range map[reise.Entscheidung]struct {
		von, nach  reise.Stand
		begruenden bool
	}{
		reise.Genehmigen:   {reise.Beantragt, reise.Genehmigt, false},
		reise.Ablehnen:     {reise.Beantragt, reise.Abgelehnt, true},
		reise.Zurueckgeben: {reise.Eingereicht, reise.Genehmigt, true},
		reise.Abschliessen: {reise.Eingereicht, reise.Geprueft, false},
	} {
		m.gewechselt = nil
		err := d.Entscheide(context.Background(), anna, "x", e, 4, " \n ")
		if f.begruenden != eingabefehler(err) || f.begruenden != (len(m.gewechselt) == 0) {
			t.Errorf("%s ohne Bemerkung: %v", e, err)
		}
		m.gewechselt = nil
		soll := []reise.Wechsel{{Von: f.von, Nach: f.nach, Version: 4, Person: anna.ID, Bemerkung: "weil"}}
		if err := d.Entscheide(context.Background(), anna, "x", e, 4, " weil "); err != nil || !reflect.DeepEqual(m.gewechselt, soll) {
			t.Errorf("%s: %+v %v", e, m.gewechselt, err)
		}
	}
	m.gewechselt = nil
	for _, e := range []reise.Entscheidung{"", "bezahlen", "GENEHMIGEN"} {
		if err := d.Entscheide(context.Background(), anna, "x", e, 4, "weil"); err == nil || len(m.gewechselt) > 0 {
			t.Errorf("%q angenommen", e)
		}
	}
}

func TestErstattungUndFehlendeBelege(t *testing.T) {
	d, _ := neu(t)
	for _, f := range []struct {
		name     string
		fahrt    regeln.Fahrt
		nacht    regeln.Naechtigung
		tage     int
		belege   []reise.Beleg
		soll     regeln.Cent
		fehlende []string
	}{
		// Je Tag mehr als 11 Stunden: 30,00 €.
		{"Hotel und Bahn, nichts da", regeln.Bahn, regeln.Hotel, 2, nil, 6000, []string{"Hotelrechnung", "Bahnticket"}},
		{"nur das Hotel da", regeln.Bahn, regeln.Hotel, 2, []reise.Beleg{{Art: reise.ArtHotel, Betrag: 11900}}, 17900, []string{"Bahnticket"}},
		{"beides da, zwei Tickets", regeln.Bahn, regeln.Hotel, 2, []reise.Beleg{{Art: reise.ArtHotel, Betrag: 11900}, {Art: reise.ArtBahn, Betrag: 4210}, {Art: reise.ArtBahn, Betrag: 4215}}, 26325, nil},
		{"Flug, Taxi ersetzt kein Ticket", regeln.Flug, regeln.Gestellt, 2, []reise.Beleg{{Art: reise.ArtTaxi, Betrag: 1840}}, 7840, []string{"Flugticket"}},
		{"Nächtigungsgeld braucht keine Rechnung", regeln.Dienstwagen, regeln.Pauschale, 2, nil, 7700, nil},
		{"Auto: 200 km", regeln.Privatauto, regeln.Hotel, 1, nil, 13000, nil},
		{"Tagesreise braucht kein Hotel", regeln.Bahn, regeln.Hotel, 1, nil, 3000, []string{"Bahnticket"}},
	} {
		a := nachGraz()
		a.Von, a.Bis, a.Fahrt, a.Naechtigung, a.Kilometer = zeit(18, 7, 0), zeit(17+f.tage, 20, 0), f.fahrt, f.nacht, 200
		e, err := d.Berechne(a)
		if err != nil {
			t.Fatal(err)
		}
		r := reise.Reise{Antrag: a, Berechnung: e, Belege: f.belege}
		if got := r.Erstattung(); got != f.soll {
			t.Errorf("%s: %s, erwartet %s", f.name, got, f.soll)
		}
		if got := r.Fehlende(); !reflect.DeepEqual(got, f.fehlende) {
			t.Errorf("%s: fehlende %v, erwartet %v", f.name, got, f.fehlende)
		}
	}
}
