package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/anmeldung"
	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
	"github.com/Noschvie/reikos/internal/sqlite"
)

var png = []byte("\x89PNG\r\n\x1a\nrest")

func oeffne(t *testing.T, pfad string) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Oeffne(pfad)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func muss(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func antrag() reise.Antrag {
	return reise.Antrag{Ziel: "Graz", Projekt: reise.Projekte[0], Zweck: "Workshop",
		Von: time.Date(2027, 1, 18, 7, 30, 0, 0, time.UTC), Bis: time.Date(2027, 1, 20, 15, 10, 0, 0, time.UTC),
		Fahrt: regeln.Bahn, Naechtigung: regeln.Hotel, Essen: map[string]regeln.Essen{"2027-01-19": {Mittag: true}}}
}

func benutzer(t *testing.T, db *sqlite.DB, kennung string, rolle reise.Rolle) reise.Benutzer {
	t.Helper()
	b, err := db.BenutzerSpeichern(context.Background(), anmeldung.Person{Anbieter: "test", Kennung: kennung, Name: kennung, Rolle: rolle})
	muss(t, err)
	return b
}

func dienst(t *testing.T, db *sqlite.DB) *reise.Dienst {
	t.Helper()
	o, err := regeln.NeuOesterreich()
	muss(t, err)
	return reise.NeuerDienst(o, db)
}

func TestAblauf(t *testing.T) {
	ctx := context.Background()
	pfad := filepath.Join(t.TempDir(), "mit leer?zeichen.db")
	db := oeffne(t, pfad)
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner)

	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	if nr != "R-2027-001" {
		t.Errorf("Nummer %s", nr)
	}
	taxi := reise.Beleg{Art: reise.ArtTaxi, Betrag: 1840, Steuer: 10}
	if _, err := d.BelegHinzufuegen(ctx, rene, nr, taxi, png); !errors.Is(err, reise.ErrStand) {
		t.Errorf("Beleg vor Genehmigung: %v", err)
	}
	if err := d.ReicheEin(ctx, rene, nr, 1); !errors.Is(err, reise.ErrStand) {
		t.Errorf("Einreichen vor Genehmigung: %v", err)
	}
	muss(t, d.Entscheide(ctx, anna, nr, reise.Genehmigen, 1, ""))
	id, err := d.BelegHinzufuegen(ctx, rene, nr, taxi, png)
	muss(t, err)
	if _, err := d.BelegHinzufuegen(ctx, rene, nr, taxi, []byte("<html><script>")); err == nil {
		t.Error("HTML als Beleg angenommen")
	}
	muss(t, d.BelegAendern(ctx, rene, nr, reise.Beleg{ID: id, Art: reise.ArtTaxi, Name: "Taxi", Betrag: 2000, Steuer: 20}))

	// Nach dem Neustart muss alles noch da sein.
	db.Close()
	d = dienst(t, oeffne(t, pfad))
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	if r.Berechnung.Taggeld != 3000+1500+3000 || r.Erstattung() != 7500+2000 {
		t.Errorf("Taggeld %s, Erstattung %s", r.Berechnung.Taggeld, r.Erstattung())
	}
	if !r.Berechnung.Tage[1].Essen.Mittag {
		t.Error("gestelltes Essen ging verloren")
	}
	if got := r.Fehlende(); !reflect.DeepEqual(got, []string{"Hotelrechnung", "Bahnticket"}) {
		t.Errorf("fehlende Belege %v", got)
	}
	if typ, datei, err := d.BelegDatei(ctx, rene, nr, id); err != nil || typ != "image/png" || string(datei) != string(png) {
		t.Errorf("Datei %s %q %v", typ, datei, err)
	}

	gesperrt := func(wann string) {
		t.Helper()
		_, neu := d.BelegHinzufuegen(ctx, rene, nr, taxi, png)
		for name, err := range map[string]error{
			"hinzufügen": neu,
			"ändern":     d.BelegAendern(ctx, rene, nr, reise.Beleg{ID: id, Art: reise.ArtTaxi, Betrag: 1}),
			"löschen":    d.BelegLoeschen(ctx, rene, nr, id),
		} {
			if !errors.Is(err, reise.ErrStand) {
				t.Errorf("%s %s: %v", name, wann, err)
			}
		}
	}
	muss(t, d.ReicheEin(ctx, rene, nr, 2))
	gesperrt("nach dem Einreichen")
	var ef regeln.Eingabefehler
	if err := d.Entscheide(ctx, anna, nr, reise.Zurueckgeben, 3, " "); !errors.As(err, &ef) {
		t.Errorf("Zurückgeben ohne Bemerkung: %v", err)
	}
	muss(t, d.Entscheide(ctx, anna, nr, reise.Zurueckgeben, 3, "Hotelrechnung fehlt"))
	muss(t, d.BelegAendern(ctx, rene, nr, reise.Beleg{ID: id, Art: reise.ArtTaxi, Betrag: 2100}))
	muss(t, d.ReicheEin(ctx, rene, nr, 4))
	// Anna hat noch die Seite von vor dem Zurückgeben offen.
	if err := d.Entscheide(ctx, anna, nr, reise.Abschliessen, 3, ""); !errors.Is(err, reise.ErrStand) {
		t.Errorf("Abschließen mit veralteter Seite: %v", err)
	}
	muss(t, d.Entscheide(ctx, anna, nr, reise.Abschliessen, 5, ""))
	gesperrt("nach der Prüfung")

	r, err = d.Reise(ctx, rene, nr)
	muss(t, err)
	var verlauf []string
	for _, e := range r.Verlauf {
		verlauf = append(verlauf, e.Person+" "+string(e.Nach))
	}
	if soll := []string{"rene beantragt", "anna genehmigt", "rene eingereicht", "anna genehmigt", "rene eingereicht", "anna geprueft"}; !reflect.DeepEqual(verlauf, soll) {
		t.Errorf("Verlauf %v", verlauf)
	}
	if r.Verlauf[3].Bemerkung != "Hotelrechnung fehlt" {
		t.Errorf("Bemerkung %q", r.Verlauf[3].Bemerkung)
	}
}

// TestRechte prüft jede Aktion für jede Art von Person.
func TestRechte(t *testing.T) {
	ctx := context.Background()
	db := oeffne(t, filepath.Join(t.TempDir(), "a.db"))
	d := dienst(t, db)
	rene, fremd := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "fremd", reise.Reisender)
	anna, otto := benutzer(t, db, "anna", reise.Abrechner), benutzer(t, db, "otto", reise.Abrechner)
	taxi := reise.Beleg{Art: reise.ArtTaxi, Betrag: 100}

	// neu liefert eine genehmigte oder eingereichte Reise mit einem Beleg.
	neu := func(wem reise.Benutzer, stand reise.Stand) (string, int64, int) {
		t.Helper()
		nr, err := d.Beantrage(ctx, wem, antrag())
		muss(t, err)
		if stand == reise.Beantragt {
			return nr, 0, 1
		}
		muss(t, d.Entscheide(ctx, otto, nr, reise.Genehmigen, 1, ""))
		id, err := d.BelegHinzufuegen(ctx, wem, nr, taxi, png)
		muss(t, err)
		if stand == reise.Genehmigt {
			return nr, id, 2
		}
		muss(t, d.ReicheEin(ctx, wem, nr, 2))
		return nr, id, 3
	}
	entscheide := func(e reise.Entscheidung) func(reise.Benutzer, string, int64, int) error {
		return func(b reise.Benutzer, nr string, _ int64, v int) error { return d.Entscheide(ctx, b, nr, e, v, "weil") }
	}
	ok, nein, unsichtbar := error(nil), reise.ErrVerboten, reise.ErrNichtGefunden
	for _, f := range []struct {
		name  string
		stand reise.Stand
		tu    func(reise.Benutzer, string, int64, int) error
		// erwartet für: Inhaber, anderer Reisender, Abrechner
		inhaber, anderer, abrechner error
	}{
		{"ansehen", reise.Beantragt, func(b reise.Benutzer, nr string, _ int64, _ int) error { _, err := d.Reise(ctx, b, nr); return err }, ok, unsichtbar, ok},
		{"Beleg ansehen", reise.Genehmigt, func(b reise.Benutzer, nr string, id int64, _ int) error {
			_, _, err := d.BelegDatei(ctx, b, nr, id)
			return err
		}, ok, unsichtbar, ok},
		{"Beleg hinzufügen", reise.Genehmigt, func(b reise.Benutzer, nr string, _ int64, _ int) error {
			_, err := d.BelegHinzufuegen(ctx, b, nr, taxi, png)
			return err
		}, ok, unsichtbar, nein},
		{"Beleg ändern", reise.Genehmigt, func(b reise.Benutzer, nr string, id int64, _ int) error {
			x := taxi
			x.ID = id
			return d.BelegAendern(ctx, b, nr, x)
		}, ok, unsichtbar, nein},
		{"Beleg löschen", reise.Genehmigt, func(b reise.Benutzer, nr string, id int64, _ int) error { return d.BelegLoeschen(ctx, b, nr, id) }, ok, unsichtbar, nein},
		{"einreichen", reise.Genehmigt, func(b reise.Benutzer, nr string, _ int64, v int) error { return d.ReicheEin(ctx, b, nr, v) }, ok, unsichtbar, nein},
		{"genehmigen", reise.Beantragt, entscheide(reise.Genehmigen), nein, unsichtbar, ok},
		{"ablehnen", reise.Beantragt, entscheide(reise.Ablehnen), nein, unsichtbar, ok},
		{"zurückgeben", reise.Eingereicht, entscheide(reise.Zurueckgeben), nein, unsichtbar, ok},
		{"abschließen", reise.Eingereicht, entscheide(reise.Abschliessen), nein, unsichtbar, ok},
	} {
		for _, p := range []struct {
			wer  string
			b    reise.Benutzer
			soll error
		}{{"Inhaber", rene, f.inhaber}, {"anderer Reisender", fremd, f.anderer}, {"Abrechner", anna, f.abrechner}} {
			nr, id, v := neu(rene, f.stand)
			if err := f.tu(p.b, nr, id, v); !errors.Is(err, p.soll) {
				t.Errorf("%s als %s: %v, erwartet %v", f.name, p.wer, err, p.soll)
			}
		}
	}

	// Vier-Augen-Prinzip: Abrechner entscheiden nie über eigene Reisen.
	for e, stand := range map[reise.Entscheidung]reise.Stand{
		reise.Genehmigen: reise.Beantragt, reise.Ablehnen: reise.Beantragt, reise.Zurueckgeben: reise.Eingereicht, reise.Abschliessen: reise.Eingereicht,
	} {
		nr, _, v := neu(anna, stand)
		if err := d.Entscheide(ctx, anna, nr, e, v, "weil"); !errors.Is(err, reise.ErrVerboten) {
			t.Errorf("%s der eigenen Reise: %v", e, err)
		}
	}

	if _, err := d.ZuBearbeiten(ctx, rene); !errors.Is(err, reise.ErrVerboten) {
		t.Errorf("Prüfliste als Reisender: %v", err)
	}
	if l, err := d.Eigene(ctx, fremd); err != nil || len(l) != 0 {
		t.Errorf("fremde Reisen in der eigenen Liste: %d %v", len(l), err)
	}
	l, err := d.ZuBearbeiten(ctx, anna)
	muss(t, err)
	wartet := true
	for _, r := range l {
		if r.Inhaber.ID == anna.ID {
			t.Errorf("eigene Reise %s in der Prüfliste", r.Nummer)
		}
		w := r.Stand == reise.Beantragt || r.Stand == reise.Eingereicht
		if w && !wartet {
			t.Errorf("%s wartet, steht aber nicht vorne", r.Nummer)
		}
		wartet = w
	}
}

func TestBelegGehoertZurReise(t *testing.T) {
	ctx := context.Background()
	db := oeffne(t, filepath.Join(t.TempDir(), "a.db"))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner)
	var nr [2]string
	for i := range nr {
		var err error
		nr[i], err = d.Beantrage(ctx, rene, antrag())
		muss(t, err)
		muss(t, d.Entscheide(ctx, anna, nr[i], reise.Genehmigen, 1, ""))
	}
	id, err := d.BelegHinzufuegen(ctx, rene, nr[0], reise.Beleg{Art: reise.ArtTaxi, Betrag: 1}, png)
	muss(t, err)
	if _, _, err := d.BelegDatei(ctx, rene, nr[1], id); !errors.Is(err, reise.ErrNichtGefunden) {
		t.Errorf("lesen über andere Reise: %v", err)
	}
	if err := d.BelegLoeschen(ctx, rene, nr[1], id); !errors.Is(err, reise.ErrNichtGefunden) {
		t.Errorf("löschen über andere Reise: %v", err)
	}
	muss(t, d.BelegLoeschen(ctx, rene, nr[0], id))
}

// Eine Änderung der Sätze darf beantragte Reisen nicht verändern.
func TestBerechnungBleibtFest(t *testing.T) {
	ctx := context.Background()
	db := oeffne(t, filepath.Join(t.TempDir(), "a.db"))
	rene, anna := benutzer(t, db, "rene", reise.Reisender), benutzer(t, db, "anna", reise.Abrechner)
	nr, err := dienst(t, db).Beantrage(ctx, rene, antrag())
	muss(t, err)
	d := reise.NeuerDienst(anderesRegelwerk{}, db)
	muss(t, d.Entscheide(ctx, anna, nr, reise.Genehmigen, 1, ""))
	muss(t, d.ReicheEin(ctx, rene, nr, 2))
	muss(t, d.Entscheide(ctx, anna, nr, reise.Abschliessen, 3, ""))
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	if r.Berechnung.Taggeld != 7500 {
		t.Errorf("Taggeld hat sich geändert: %s", r.Berechnung.Taggeld)
	}
}

type anderesRegelwerk struct{}

func (anderesRegelwerk) Berechne(regeln.Anfrage) (regeln.Ergebnis, error) {
	return regeln.Ergebnis{Taggeld: 1}, nil
}

func TestNummernGleichzeitig(t *testing.T) {
	db := oeffne(t, filepath.Join(t.TempDir(), "a.db"))
	d, rene := dienst(t, db), benutzer(t, db, "rene", reise.Reisender)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := d.Beantrage(context.Background(), rene, antrag()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	liste, err := d.Eigene(context.Background(), rene)
	muss(t, err)
	if len(liste) != 20 || liste[0].Nummer != "R-2027-020" {
		t.Errorf("%d Reisen, letzte %s", len(liste), liste[0].Nummer)
	}
}

func TestPflichtangaben(t *testing.T) {
	db := oeffne(t, filepath.Join(t.TempDir(), "a.db"))
	d, rene := dienst(t, db), benutzer(t, db, "rene", reise.Reisender)
	for name, aendere := range map[string]func(*reise.Antrag){
		"Zweck leer":           func(a *reise.Antrag) { a.Zweck = "  " },
		"Ausland ohne Adresse": func(a *reise.Antrag) { a.Ziel = "München" },
		"Ziel unbekannt":       func(a *reise.Antrag) { a.Ziel = "Atlantis" },
		"Projekt unbekannt":    func(a *reise.Antrag) { a.Projekt = "x" },
		"Fahrt unbekannt":      func(a *reise.Antrag) { a.Fahrt = "ufo" },
		"Nächtigung unbekannt": func(a *reise.Antrag) { a.Naechtigung = "" },
	} {
		a := antrag()
		aendere(&a)
		var ef regeln.Eingabefehler
		if _, err := d.Beantrage(context.Background(), rene, a); !errors.As(err, &ef) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUmsatzsteuer(t *testing.T) {
	for _, f := range []struct {
		betrag, steuer int
		soll           regeln.Cent
	}{{11000, 10, 1000}, {1840, 10, 167}, {12000, 20, 2000}, {999, 0, 0}} {
		if got := (reise.Beleg{Betrag: regeln.Cent(f.betrag), Steuer: f.steuer}).Umsatzsteuer(); got != f.soll {
			t.Errorf("%+v: %s", f, got)
		}
	}
}
