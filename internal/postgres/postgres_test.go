// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/postgres"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

var png = []byte("\x89PNG\r\n\x1a\nrest")

func muss(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func position(brutto rules.Cent, satz int) []trip.Position {
	return []trip.Position{{Satz: satz, Brutto: brutto, Steuer: rules.Enthalten(brutto, satz)}}
}

func antrag() trip.Antrag {
	return trip.Antrag{Ziel: "Graz", Land: rules.Inland, Projekt: "2041 Kundenportal", Zweck: "Workshop",
		Von: time.Date(2027, 1, 18, 7, 30, 0, 0, time.UTC), Bis: time.Date(2027, 1, 20, 15, 10, 0, 0, time.UTC),
		Fahrt: rules.Bahn, Naechtigung: rules.Hotel, Essen: map[string]rules.Essen{"2027-01-19": {Mittag: true}}}
}

// auslandsantrag führt nach München und Zürich.
func auslandsantrag() trip.Antrag {
	a := antrag()
	a.Ziel, a.Land, a.Adresse = "München", "DE", "Muster GmbH"
	a.Ausreise = time.Date(2027, 1, 18, 10, 20, 0, 0, time.UTC)
	a.Weitere = []trip.Etappe{{Ab: time.Date(2027, 1, 19, 13, 0, 0, 0, time.UTC), Ort: "Zürich", Land: "CH"}}
	a.Einreise = time.Date(2027, 1, 20, 12, 15, 0, 0, time.UTC)
	return a
}

func benutzer(t *testing.T, db *postgres.DB, kennung string, rolle trip.Rolle) trip.Benutzer {
	t.Helper()
	b, err := db.BenutzerSpeichern(context.Background(), auth.Person{Anbieter: "test", Kennung: kennung, Name: kennung, Rolle: rolle})
	muss(t, err)
	return b
}

// projektFuer legt das Projekt aus antrag an.
func projektFuer(t *testing.T, db *postgres.DB) {
	t.Helper()
	if err := db.ProjektAnlegen(context.Background(), trip.Projekt{Nummer: "2041", Name: "Kundenportal"}); !errors.Is(err, trip.ErrVorhanden) { // nach einem Neustart
		muss(t, err)
	}
}

func dienst(t *testing.T, db *postgres.DB) *trip.Dienst {
	t.Helper()
	o, err := rules.NeuOesterreich(rules.Kalendertag)
	muss(t, err)
	projektFuer(t, db)
	return trip.NeuerDienst(o, db)
}

func TestAblauf(t *testing.T) {
	ctx := context.Background()
	adresse := pgtest.Adresse(t)
	db := pgtest.Oeffne(t, adresse)
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)

	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	if nr != "R-2027-001" {
		t.Errorf("Nummer %s", nr)
	}
	taxi := trip.Beleg{Art: trip.ArtTaxi, Datum: "2027-01-18", Positionen: position(1840, 100)}
	if _, err := d.BelegHinzufuegen(ctx, rene, nr, taxi, png); !errors.Is(err, trip.ErrStand) {
		t.Errorf("Beleg vor Genehmigung: %v", err)
	}
	if err := d.ReicheEin(ctx, rene, nr, 1, ""); !errors.Is(err, trip.ErrStand) {
		t.Errorf("Einreichen vor Genehmigung: %v", err)
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
	id, err := d.BelegHinzufuegen(ctx, rene, nr, taxi, png)
	muss(t, err)
	if _, err := d.BelegHinzufuegen(ctx, rene, nr, taxi, []byte("<html><script>")); err == nil {
		t.Error("HTML als Beleg angenommen")
	}
	muss(t, d.BelegAendern(ctx, rene, nr, trip.Beleg{ID: id, Art: trip.ArtTaxi, Name: "Taxi", Datum: "2027-01-18", Positionen: position(2000, 200)}))

	// Nach dem Neustart muss alles noch da sein.
	db.Close()
	d = dienst(t, pgtest.Oeffne(t, adresse))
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
			"ändern":     d.BelegAendern(ctx, rene, nr, trip.Beleg{ID: id, Art: trip.ArtTaxi, Datum: "2027-01-18", Positionen: position(1, 0)}),
			"löschen":    d.BelegLoeschen(ctx, rene, nr, id),
		} {
			if !errors.Is(err, trip.ErrStand) {
				t.Errorf("%s %s: %v", name, wann, err)
			}
		}
	}
	muss(t, d.ReicheEin(ctx, rene, nr, 2, ""))
	gesperrt("nach dem Einreichen")
	var ef rules.Eingabefehler
	if err := d.Entscheide(ctx, anna, nr, trip.Zurueckgeben, 3, " "); !errors.As(err, &ef) {
		t.Errorf("Zurückgeben ohne Bemerkung: %v", err)
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Zurueckgeben, 3, "Hotelrechnung fehlt"))
	muss(t, d.BelegAendern(ctx, rene, nr, trip.Beleg{ID: id, Art: trip.ArtTaxi, Datum: "2027-01-18", Positionen: position(2100, 0)}))
	muss(t, d.ReicheEin(ctx, rene, nr, 5, ""))
	// Anna hat noch die Seite von vor dem Zurückgeben offen.
	if err := d.Entscheide(ctx, anna, nr, trip.Abschliessen, 3, ""); !errors.Is(err, trip.ErrStand) {
		t.Errorf("Abschließen mit veralteter Seite: %v", err)
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Abschliessen, 6, ""))
	gesperrt("nach der Prüfung")

	r, err = d.Reise(ctx, rene, nr)
	muss(t, err)
	var verlauf []string
	for _, e := range r.Verlauf {
		verlauf = append(verlauf, e.Person+" "+string(e.Nach))
	}
	if soll := []string{"rene beantragt", "anna genehmigt", "rene eingereicht", "anna genehmigt", "rene genehmigt", "rene eingereicht", "anna geprueft"}; !reflect.DeepEqual(verlauf, soll) {
		t.Errorf("Verlauf %v", verlauf)
	}
	if r.Verlauf[3].Bemerkung != "Hotelrechnung fehlt" {
		t.Errorf("Bemerkung %q", r.Verlauf[3].Bemerkung)
	}
}

// TestRechte prüft jede Aktion für jede Art von Person.
func TestRechte(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, fremd := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "fremd", trip.Reisender)
	anna, otto := benutzer(t, db, "anna", trip.Abrechner), benutzer(t, db, "otto", trip.Abrechner)
	taxi := trip.Beleg{Art: trip.ArtTaxi, Datum: "2027-01-18", Positionen: position(100, 0)}

	// neu liefert eine genehmigte oder eingereichte Reise mit einem Beleg.
	neu := func(wem trip.Benutzer, stand trip.Stand) (string, int64, int) {
		t.Helper()
		nr, err := d.Beantrage(ctx, wem, antrag())
		muss(t, err)
		if stand == trip.Beantragt {
			return nr, 0, 1
		}
		muss(t, d.Entscheide(ctx, otto, nr, trip.Genehmigen, 1, ""))
		id, err := d.BelegHinzufuegen(ctx, wem, nr, taxi, png)
		muss(t, err)
		if stand == trip.Genehmigt {
			return nr, id, 2
		}
		muss(t, d.ReicheEin(ctx, wem, nr, 2, ""))
		return nr, id, 3
	}
	entscheide := func(e trip.Entscheidung) func(trip.Benutzer, string, int64, int) error {
		return func(b trip.Benutzer, nr string, _ int64, v int) error { return d.Entscheide(ctx, b, nr, e, v, "weil") }
	}
	ok, nein, unsichtbar := error(nil), trip.ErrVerboten, trip.ErrNichtGefunden
	for _, f := range []struct {
		name  string
		stand trip.Stand
		tu    func(trip.Benutzer, string, int64, int) error
		// erwartet für: Inhaber, anderer Reisender, Abrechner
		inhaber, anderer, abrechner error
	}{
		{"ansehen", trip.Beantragt, func(b trip.Benutzer, nr string, _ int64, _ int) error { _, err := d.Reise(ctx, b, nr); return err }, ok, unsichtbar, ok},
		{"Beleg ansehen", trip.Genehmigt, func(b trip.Benutzer, nr string, id int64, _ int) error {
			_, _, err := d.BelegDatei(ctx, b, nr, id)
			return err
		}, ok, unsichtbar, ok},
		{"Beleg hinzufügen", trip.Genehmigt, func(b trip.Benutzer, nr string, _ int64, _ int) error {
			_, err := d.BelegHinzufuegen(ctx, b, nr, taxi, png)
			return err
		}, ok, unsichtbar, nein},
		{"Beleg ändern", trip.Genehmigt, func(b trip.Benutzer, nr string, id int64, _ int) error {
			x := taxi
			x.ID = id
			return d.BelegAendern(ctx, b, nr, x)
		}, ok, unsichtbar, nein},
		{"Beleg löschen", trip.Genehmigt, func(b trip.Benutzer, nr string, id int64, _ int) error { return d.BelegLoeschen(ctx, b, nr, id) }, ok, unsichtbar, nein},
		{"einreichen", trip.Genehmigt, func(b trip.Benutzer, nr string, _ int64, v int) error { return d.ReicheEin(ctx, b, nr, v, "") }, ok, unsichtbar, nein},
		{"genehmigen", trip.Beantragt, entscheide(trip.Genehmigen), nein, unsichtbar, ok},
		{"ablehnen", trip.Beantragt, entscheide(trip.Ablehnen), nein, unsichtbar, ok},
		{"zurückgeben", trip.Eingereicht, entscheide(trip.Zurueckgeben), nein, unsichtbar, ok},
		{"abschließen", trip.Eingereicht, entscheide(trip.Abschliessen), nein, unsichtbar, ok},
		{"Steuer festlegen", trip.Eingereicht, func(b trip.Benutzer, nr string, _ int64, v int) error {
			return d.SteuerSpeichern(ctx, b, nr, trip.Steuerangaben{PflichtigAb: "2027-01-19", Version: v})
		}, nein, unsichtbar, ok},
		{"Steuer vor dem Einreichen", trip.Genehmigt, func(b trip.Benutzer, nr string, _ int64, v int) error {
			return d.SteuerSpeichern(ctx, b, nr, trip.Steuerangaben{PflichtigAb: "2027-01-19", Version: v})
		}, nein, unsichtbar, trip.ErrStand},
	} {
		for _, p := range []struct {
			wer  string
			b    trip.Benutzer
			soll error
		}{{"Inhaber", rene, f.inhaber}, {"anderer Reisender", fremd, f.anderer}, {"Abrechner", anna, f.abrechner}} {
			nr, id, v := neu(rene, f.stand)
			if err := f.tu(p.b, nr, id, v); !errors.Is(err, p.soll) {
				t.Errorf("%s als %s: %v, erwartet %v", f.name, p.wer, err, p.soll)
			}
		}
	}

	// Vier-Augen-Prinzip: Abrechner entscheiden nie über eigene Reisen.
	for e, stand := range map[trip.Entscheidung]trip.Stand{
		trip.Genehmigen: trip.Beantragt, trip.Ablehnen: trip.Beantragt, trip.Zurueckgeben: trip.Eingereicht, trip.Abschliessen: trip.Eingereicht,
	} {
		nr, _, v := neu(anna, stand)
		if err := d.Entscheide(ctx, anna, nr, e, v, "weil"); !errors.Is(err, trip.ErrVerboten) {
			t.Errorf("%s der eigenen Reise: %v", e, err)
		}
	}

	if _, err := d.ZuBearbeiten(ctx, rene); !errors.Is(err, trip.ErrVerboten) {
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
		w := r.Stand == trip.Beantragt || r.Stand == trip.Eingereicht
		if w && !wartet {
			t.Errorf("%s wartet, steht aber nicht vorne", r.Nummer)
		}
		wartet = w
	}
}

func TestBelegGehoertZurReise(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	var nr [2]string
	for i := range nr {
		var err error
		nr[i], err = d.Beantrage(ctx, rene, antrag())
		muss(t, err)
		muss(t, d.Entscheide(ctx, anna, nr[i], trip.Genehmigen, 1, ""))
	}
	id, err := d.BelegHinzufuegen(ctx, rene, nr[0], trip.Beleg{Art: trip.ArtTaxi, Datum: "2027-01-18", Positionen: position(1, 0)}, png)
	muss(t, err)
	if _, _, err := d.BelegDatei(ctx, rene, nr[1], id); !errors.Is(err, trip.ErrNichtGefunden) {
		t.Errorf("lesen über andere Reise: %v", err)
	}
	if err := d.BelegLoeschen(ctx, rene, nr[1], id); !errors.Is(err, trip.ErrNichtGefunden) {
		t.Errorf("löschen über andere Reise: %v", err)
	}
	muss(t, d.BelegLoeschen(ctx, rene, nr[0], id))
}

// Eine Änderung der Sätze darf beantragte Reisen nicht verändern.
func TestBerechnungBleibtFest(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, err := dienst(t, db).Beantrage(ctx, rene, antrag())
	muss(t, err)
	d := trip.NeuerDienst(anderesRegelwerk{}, db)
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
	muss(t, d.ReicheEin(ctx, rene, nr, 2, ""))
	muss(t, d.Entscheide(ctx, anna, nr, trip.Abschliessen, 3, ""))
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	if r.Berechnung.Taggeld != 7500 {
		t.Errorf("Taggeld hat sich geändert: %s", r.Berechnung.Taggeld)
	}
}

type anderesRegelwerk struct{}

func (anderesRegelwerk) Laender() []rules.Land { return nil }

func (anderesRegelwerk) Steuersaetze(string) []int { return nil }

func (anderesRegelwerk) Berechne(rules.Anfrage) (rules.Ergebnis, error) {
	return rules.Ergebnis{Taggeld: 1}, nil
}

func TestNummernGleichzeitig(t *testing.T) {
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d, rene := dienst(t, db), benutzer(t, db, "rene", trip.Reisender)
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
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d, rene := dienst(t, db), benutzer(t, db, "rene", trip.Reisender)
	for name, aendere := range map[string]func(*trip.Antrag){
		"Zweck leer":             func(a *trip.Antrag) { a.Zweck = "  " },
		"Ausland ohne Adresse":   func(a *trip.Antrag) { *a = auslandsantrag(); a.Adresse = "" },
		"ohne Ort":               func(a *trip.Antrag) { a.Ziel = " " },
		"ohne Land":              func(a *trip.Antrag) { a.Land = "" },
		"unbekanntes Land":       func(a *trip.Antrag) { *a = auslandsantrag(); a.Land = "XX" },
		"ohne Ausreise":          func(a *trip.Antrag) { *a = auslandsantrag(); a.Ausreise = time.Time{} },
		"ohne Einreise":          func(a *trip.Antrag) { *a = auslandsantrag(); a.Einreise = time.Time{} },
		"weiterer Ort ohne Name": func(a *trip.Antrag) { *a = auslandsantrag(); a.Weitere[0].Ort = "" },
		"weiterer Ort ohne Land": func(a *trip.Antrag) { *a = auslandsantrag(); a.Weitere[0].Land = "" },
		"zu viele weitere Orte":  func(a *trip.Antrag) { *a = auslandsantrag(); a.Weitere = slices.Repeat(a.Weitere, 11) },
		"Projekt unbekannt":      func(a *trip.Antrag) { a.Projekt = "x" },
		"Fahrt unbekannt":        func(a *trip.Antrag) { a.Fahrt = "ufo" },
		"Nächtigung unbekannt":   func(a *trip.Antrag) { a.Naechtigung = "" },
	} {
		a := antrag()
		aendere(&a)
		var ef rules.Eingabefehler
		if _, err := d.Beantrage(context.Background(), rene, a); !errors.As(err, &ef) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Kein Beleg darf nach dem Einreichen noch dazukommen, auch nicht gleichzeitig.
func TestEinreichenGleichzeitigMitBeleg(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	for range 10 {
		nr, err := d.Beantrage(ctx, rene, antrag())
		muss(t, err)
		muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
		var wg sync.WaitGroup
		var gespeichert atomic.Int32
		for range 6 {
			wg.Go(func() {
				_, err := d.BelegHinzufuegen(ctx, rene, nr, trip.Beleg{Art: trip.ArtTaxi, Datum: "2027-01-18", Positionen: position(100, 0)}, png)
				if err == nil {
					gespeichert.Add(1)
				} else if !errors.Is(err, trip.ErrStand) {
					t.Error(err)
				}
			})
		}
		muss(t, d.ReicheEin(ctx, rene, nr, 2, ""))
		beim, err := d.Reise(ctx, rene, nr)
		muss(t, err)
		wg.Wait()
		danach, err := d.Reise(ctx, rene, nr)
		muss(t, err)
		if len(beim.Belege) != len(danach.Belege) || len(danach.Belege) != int(gespeichert.Load()) {
			t.Errorf("beim Einreichen %d Belege, danach %d, gespeichert %d", len(beim.Belege), len(danach.Belege), gespeichert.Load())
		}
	}
}

// Von zwei gleichzeitigen Entscheidungen gilt nur eine.
func TestEntscheidungGleichzeitig(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	var wg sync.WaitGroup
	var erfolge atomic.Int32
	for _, e := range []trip.Entscheidung{trip.Genehmigen, trip.Ablehnen, trip.Genehmigen, trip.Ablehnen} {
		wg.Go(func() {
			if err := d.Entscheide(ctx, anna, nr, e, 1, "weil"); err == nil {
				erfolge.Add(1)
			} else if !errors.Is(err, trip.ErrStand) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if erfolge.Load() != 1 {
		t.Errorf("%d Entscheidungen angenommen", erfolge.Load())
	}
}

// Mehrere Server dürfen gleichzeitig starten.
func TestMigrationGleichzeitig(t *testing.T) {
	adresse := pgtest.Adresse(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			db, err := postgres.Oeffne(context.Background(), adresse)
			if err != nil {
				t.Error(err)
				return
			}
			db.Close()
		})
	}
	wg.Wait()
}

func TestAuslandsreiseSpeichern(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene := benutzer(t, db, "rene", trip.Reisender)
	soll := auslandsantrag()
	nr, err := d.Beantrage(ctx, rene, soll)
	muss(t, err)
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	if r.Land != "DE" || !r.Ausreise.Equal(soll.Ausreise) || !r.Einreise.Equal(soll.Einreise) || !reflect.DeepEqual(r.Weitere, soll.Weitere) {
		t.Errorf("%+v", r.Antrag)
	}
	neu, err := d.Berechne(soll)
	muss(t, err)
	if !reflect.DeepEqual(r.Berechnung, neu) {
		t.Errorf("gespeichert %+v\nneu %+v", r.Berechnung, neu)
	}
}

// Reisen aus der Version ohne Grenzübertritt behalten ihre Beträge.
func TestMigrationAlterReisen(t *testing.T) {
	ctx := context.Background()
	adresse := pgtest.Adresse(t)
	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(ctx)
	alt, err := os.ReadFile("migrations/001_start.sql")
	muss(t, err)
	_, err = c.Exec(ctx, string(alt)+`;
		CREATE TABLE schritte (nummer integer PRIMARY KEY, zeit timestamptz NOT NULL DEFAULT now());
		INSERT INTO schritte (nummer) VALUES (1);
		INSERT INTO benutzer (anbieter, kennung, name, rolle) VALUES ('test', 'rene', 'rene', 'reisender');
		INSERT INTO reisen (nummer, inhaber, stand, ziel, projekt, zweck, adresse, von, bis, fahrt, kilometer, naechtigung, berechnung)
		SELECT nr, 1, 'genehmigt', ziel, 'p', 'z', '', '2027-01-18 08:00', '2027-01-18 20:00', 'bahn', 0, 'hotel',
			'{"Tage":[{"Datum":"2027-01-18","VonMin":480,"BisMin":1200,"Zwoelftel":12,"Essen":{"Mittag":false,"Abend":false},"Betrag":3530}],"Naechte":0,"TagSatz":3530,"NachtSatz":2790,"KMSatz":0,"Taggeld":3530,"Naechtigung":0,"Fahrt":0}'
		FROM (VALUES ('R-2027-001', 'München'), ('R-2027-002', 'Graz')) v(nr, ziel)`)
	muss(t, err)
	db := pgtest.Oeffne(t, adresse)
	for nr, land := range map[string]string{"R-2027-001": "DE", "R-2027-002": "AT"} {
		r, err := db.Reise(ctx, nr)
		muss(t, err)
		if r.Land != land || r.Berechnung.Taggeld != 3530 || len(r.Berechnung.Tage) != 1 || !r.Ausreise.IsZero() {
			t.Errorf("%s: %+v", nr, r)
		}
	}
}
