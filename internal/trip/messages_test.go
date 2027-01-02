// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

func (m *merker) Abrechner(context.Context) ([]trip.Benutzer, error) {
	return []trip.Benutzer{{ID: anna.ID, Email: "anna@example.com"}, {ID: 77, Email: "otto@example.com"}}, nil
}

func (m *merker) ReiseAendern(_ context.Context, r trip.Reise, v trip.Vermerk) error {
	m.vermerkt = append(m.vermerkt, v)
	return nil
}

// muenchen ist eine gespeicherte Auslandsreise von rene, die erst beginnt.
func muenchen(t *testing.T, d *trip.Dienst, stand trip.Stand) trip.Reise {
	t.Helper()
	a := nachMuenchen()
	jahr := time.Now().Year() + 1 - a.Von.Year()
	for _, z := range []*time.Time{&a.Von, &a.Bis, &a.Ausreise, &a.Einreise} {
		*z = z.AddDate(jahr, 0, 0)
	}
	a.Essen = nil
	e, err := d.Berechne(a)
	if err != nil {
		t.Fatal(err)
	}
	wer := rene
	wer.Name, wer.Email = "Rene", "rene@example.com"
	return trip.Reise{Nummer: "R-1", Stand: stand, Inhaber: wer, Antrag: a, Berechnung: e, Verlauf: []trip.Eintrag{{}}}
}

func empfaenger(l []trip.Nachricht) (an []string) {
	for _, n := range l {
		an = append(an, n.An)
	}
	return an
}

// Wer am Zug ist, bekommt eine E-Mail, und die A1-Stelle nur, was sie angeht.
func TestWerBekommtEmail(t *testing.T) {
	ctx := context.Background()
	d, m := neu(t)
	d.Melde(trip.Meldungen{Adresse: "https://reisen.example.com", A1: "a1@example.com"})
	entscheide := func(e trip.Entscheidung) func() error {
		return func() error { return d.Entscheide(ctx, anna, "R-1", e, 1, "weil") }
	}
	for _, f := range []struct {
		name    string
		stand   trip.Stand
		tu      func() error
		an      []string
		betreff string
	}{
		{"genehmigen", trip.Beantragt, entscheide(trip.Genehmigen), []string{"rene@example.com", "a1@example.com"}, "Reise genehmigt: Rene, München"},
		{"ablehnen", trip.Beantragt, entscheide(trip.Ablehnen), []string{"rene@example.com"}, "Reise abgelehnt"},
		{"zurückgeben", trip.Eingereicht, entscheide(trip.Zurueckgeben), []string{"rene@example.com"}, "Abrechnung zurückgegeben"},
		{"abschließen", trip.Eingereicht, entscheide(trip.Abschliessen), []string{"rene@example.com"}, "Abrechnung geprüft"},
		{"wieder öffnen", trip.Geprueft, entscheide(trip.Wiederoeffnen), []string{"rene@example.com"}, "Abrechnung wieder geöffnet"},
		{"einreichen", trip.Genehmigt, func() error { return d.ReicheEin(ctx, rene, "R-1", 1, "weil") }, []string{"anna@example.com", "otto@example.com"}, "Abrechnung zu prüfen"},
		{"zurückziehen", trip.Beantragt, func() error { return d.ZieheZurueck(ctx, rene, "R-1", 1, "weil") }, nil, ""},
		{"stornieren", trip.Genehmigt, func() error { return d.Storniere(ctx, rene, "R-1", 1, "weil") }, []string{"a1@example.com"}, "A1-Bescheinigung nicht mehr nötig"},
	} {
		m.r, m.gewechselt = muenchen(t, d, f.stand), nil
		if err := f.tu(); err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
		l := m.gewechselt[0].Nachrichten
		if !slices.Equal(empfaenger(l), f.an) {
			t.Errorf("%s: an %v, erwartet %v", f.name, empfaenger(l), f.an)
			continue
		}
		if len(l) > 0 && !strings.HasPrefix(l[0].Betreff, f.betreff) {
			t.Errorf("%s: %q", f.name, l[0].Betreff)
		}
		for _, n := range l {
			a1 := n.An == "a1@example.com"
			if a1 == strings.Contains(n.Text, "https://reisen.example.com/reisen/R-1") || a1 == strings.Contains(n.Text, "Bemerkung: weil") {
				t.Errorf("%s an %s:\n%s", f.name, n.An, n.Text)
			}
			if a1 && !strings.Contains(n.Text, m.r.Adresse) {
				t.Errorf("%s ohne Adresse:\n%s", f.name, n.Text)
			}
		}
	}

	// Ohne Einstellung geht nichts hinaus.
	d, m = neu(t)
	m.r = muenchen(t, d, trip.Beantragt)
	if err := d.Entscheide(ctx, anna, "R-1", trip.Genehmigen, 1, ""); err != nil || m.gewechselt[0].Nachrichten != nil {
		t.Errorf("ausgeschaltet: %+v %v", m.gewechselt, err)
	}
}

func TestEmailAntrag(t *testing.T) {
	ctx := context.Background()
	d, m := neu(t)
	d.Melde(trip.Meldungen{})
	if _, err := d.Beantrage(ctx, rene, nachGraz()); err != nil {
		t.Fatal(err)
	}
	l := m.gemeldet
	if !slices.Equal(empfaenger(l), []string{"anna@example.com", "otto@example.com"}) || !strings.Contains(l[0].Betreff, "(R-2027-001)") || strings.Contains(l[0].Text, "http") {
		t.Errorf("%+v", l)
	}
	// Den eigenen Antrag genehmigt jemand anderer.
	if _, err := d.Beantrage(ctx, anna, nachGraz()); err != nil || !slices.Equal(empfaenger(m.gemeldet), []string{"otto@example.com"}) {
		t.Errorf("%v %v", empfaenger(m.gemeldet), err)
	}
	// Erneut senden meldet, eine Änderung an einem wartenden Antrag nicht.
	for stand, n := range map[trip.Stand]int{trip.Abgelehnt: 1, trip.Beantragt: 0} {
		d.Melde(trip.Meldungen{Abrechnung: "team@example.com"})
		m.r, m.vermerkt = muenchen(t, d, stand), nil
		a := m.r.Angaben()
		a.Zweck = "Neuer Zweck"
		if err := d.Aendere(ctx, rene, "R-1", a, 1); err != nil {
			t.Fatal(err)
		}
		l := m.vermerkt[0].Nachrichten
		if len(l) != n || n == 1 && (l[0].An != "team@example.com" || !strings.Contains(l[0].Text, "Neuer Zweck")) {
			t.Errorf("%s: %+v", stand, l)
		}
	}
}

// Die A1-Stelle braucht Tage und Orte, keine Uhrzeiten, und nur vor dem Ende.
func TestA1Berichtigung(t *testing.T) {
	d, m := neu(t)
	d.Melde(trip.Meldungen{A1: "a1@example.com"})
	zuerich := func(a *trip.Antrag) {
		a.Weitere = []trip.Etappe{{Ab: a.Ausreise.Add(time.Hour), Ort: "Zürich", Land: "CH"}}
	}
	for _, f := range []struct {
		name   string
		jahre  int
		aendre func(*trip.Antrag)
		soll   int
	}{
		{"nur eine Uhrzeit", 0, func(a *trip.Antrag) { a.Bis = a.Bis.Add(time.Minute) }, 0},
		{"ein Tag mehr", 0, func(a *trip.Antrag) { a.Bis = a.Bis.AddDate(0, 0, 1) }, 1},
		{"weiterer Ort", 0, zuerich, 1},
		{"Reise schon vorbei", -3, zuerich, 0},
	} {
		m.r, m.vermerkt = muenchen(t, d, trip.Genehmigt), nil
		for _, z := range []*time.Time{&m.r.Von, &m.r.Bis, &m.r.Ausreise, &m.r.Einreise} {
			*z = z.AddDate(f.jahre, 0, 0)
		}
		a := m.r.Angaben()
		a.Essen = nil
		f.aendre(&a)
		if err := d.Aendere(context.Background(), rene, "R-1", a, 1); err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
		l := m.vermerkt[0].Nachrichten
		if len(l) != f.soll || f.soll == 1 && !strings.HasPrefix(l[0].Betreff, "A1-Bescheinigung: Angaben geändert") {
			t.Errorf("%s: %+v", f.name, l)
		}
	}
}

func TestBrauchtA1(t *testing.T) {
	d, _ := neu(t)
	gefunden := 0
	for _, l := range d.Laender() {
		if (trip.Antrag{Land: l.Schluessel}).BrauchtA1() && !strings.Contains(l.Schluessel, "-") {
			gefunden++
		}
	}
	if gefunden != 31 { // 26 EU ohne Österreich, 3 EWR, Schweiz, Vereinigtes Königreich
		t.Errorf("%d Länder im Regelwerk", gefunden)
	}
	for land, soll := range map[string]bool{rules.Inland: false, "US": false, "RU": false, "DE-GRENZORT": true, "GB-LONDON": true} {
		if (trip.Antrag{Land: land}).BrauchtA1() != soll {
			t.Errorf("%s: %v", land, !soll)
		}
	}
	if !(trip.Antrag{Land: "US", Weitere: []trip.Etappe{{Land: "FR-PARIS"}}}).BrauchtA1() {
		t.Error("weiterer Ort zählt nicht")
	}
}
