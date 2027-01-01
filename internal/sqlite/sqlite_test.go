package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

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

	nr, err := d.Beantrage(ctx, antrag())
	muss(t, err)
	if nr != "R-2027-001" {
		t.Errorf("Nummer %s", nr)
	}
	taxi := reise.Beleg{Art: reise.ArtTaxi, Betrag: 1840, Steuer: 10}
	if _, err := d.BelegHinzufuegen(ctx, nr, taxi, png); !errors.Is(err, reise.ErrStand) {
		t.Errorf("Beleg vor Genehmigung: %v", err)
	}
	if err := d.ReicheEin(ctx, nr); !errors.Is(err, reise.ErrStand) {
		t.Errorf("Einreichen vor Genehmigung: %v", err)
	}
	muss(t, d.Genehmige(ctx, nr))
	id, err := d.BelegHinzufuegen(ctx, nr, taxi, png)
	muss(t, err)
	if _, err := d.BelegHinzufuegen(ctx, nr, taxi, []byte("<html><script>")); err == nil {
		t.Error("HTML als Beleg angenommen")
	}
	muss(t, d.BelegAendern(ctx, nr, reise.Beleg{ID: id, Art: reise.ArtTaxi, Name: "Taxi", Betrag: 2000, Steuer: 20}))

	// Nach dem Neustart muss alles noch da sein.
	db.Close()
	d = dienst(t, oeffne(t, pfad))
	r, err := d.Reise(ctx, nr)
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
	if typ, datei, err := d.BelegDatei(ctx, nr, id); err != nil || typ != "image/png" || string(datei) != string(png) {
		t.Errorf("Datei %s %q %v", typ, datei, err)
	}

	muss(t, d.ReicheEin(ctx, nr))
	for name, err := range map[string]error{
		"ändern":     d.BelegAendern(ctx, nr, reise.Beleg{ID: id, Art: reise.ArtTaxi, Betrag: 1}),
		"löschen":    d.BelegLoeschen(ctx, nr, id),
		"genehmigen": d.Genehmige(ctx, nr),
	} {
		if !errors.Is(err, reise.ErrStand) {
			t.Errorf("%s nach dem Einreichen: %v", name, err)
		}
	}
}

func TestBelegGehoertZurReise(t *testing.T) {
	ctx := context.Background()
	d := dienst(t, oeffne(t, filepath.Join(t.TempDir(), "a.db")))
	a, err := d.Beantrage(ctx, antrag())
	muss(t, err)
	b, err := d.Beantrage(ctx, antrag())
	muss(t, err)
	muss(t, d.Genehmige(ctx, a))
	muss(t, d.Genehmige(ctx, b))
	id, err := d.BelegHinzufuegen(ctx, a, reise.Beleg{Art: reise.ArtTaxi, Betrag: 1}, png)
	muss(t, err)
	if _, _, err := d.BelegDatei(ctx, b, id); !errors.Is(err, reise.ErrNichtGefunden) {
		t.Errorf("lesen über fremde Reise: %v", err)
	}
	if err := d.BelegLoeschen(ctx, b, id); !errors.Is(err, reise.ErrNichtGefunden) {
		t.Errorf("löschen über fremde Reise: %v", err)
	}
	muss(t, d.BelegLoeschen(ctx, a, id))
}

// Eine Änderung der Sätze darf beantragte Reisen nicht verändern.
func TestBerechnungBleibtFest(t *testing.T) {
	ctx := context.Background()
	db := oeffne(t, filepath.Join(t.TempDir(), "a.db"))
	nr, err := dienst(t, db).Beantrage(ctx, antrag())
	muss(t, err)
	d := reise.NeuerDienst(anderesRegelwerk{}, db)
	muss(t, d.Genehmige(ctx, nr))
	muss(t, d.ReicheEin(ctx, nr))
	r, err := d.Reise(ctx, nr)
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
	d := dienst(t, oeffne(t, filepath.Join(t.TempDir(), "a.db")))
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := d.Beantrage(context.Background(), antrag()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	liste, err := d.Reisen(context.Background())
	muss(t, err)
	if len(liste) != 20 || liste[0].Nummer != "R-2027-020" {
		t.Errorf("%d Reisen, letzte %s", len(liste), liste[0].Nummer)
	}
}

func TestPflichtangaben(t *testing.T) {
	d := dienst(t, oeffne(t, filepath.Join(t.TempDir(), "a.db")))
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
		if _, err := d.Beantrage(context.Background(), a); !errors.As(err, &ef) {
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
