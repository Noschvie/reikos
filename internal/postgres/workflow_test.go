// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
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

func taxi(betrag rules.Cent) trip.Beleg {
	return trip.Beleg{Art: trip.ArtTaxi, Name: "Taxi", Datum: "2027-01-18", Positionen: position(betrag, 100)}
}

// bis bringt eine neue Reise von rene in den gewünschten Stand, ab Genehmigt
// mit einem Beleg.
func bis(t *testing.T, db *postgres.DB, d *trip.Dienst, rene, anna trip.Benutzer, stand trip.Stand) (nr string, beleg int64) {
	t.Helper()
	ctx := t.Context()
	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	switch stand {
	case trip.Beantragt:
		return nr, 0
	case trip.Abgelehnt:
		muss(t, d.Entscheide(ctx, anna, nr, trip.Ablehnen, 1, "weil"))
		return nr, 0
	case trip.Zurueckgezogen:
		muss(t, d.ZieheZurueck(ctx, rene, nr, 1, ""))
		return nr, 0
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
	if stand == trip.Storniert {
		muss(t, d.Storniere(ctx, rene, nr, 2, "abgesagt"))
		return nr, 0
	}
	beleg, err = d.BelegHinzufuegen(ctx, rene, nr, taxi(1840), png)
	muss(t, err)
	if stand == trip.Genehmigt {
		return nr, beleg
	}
	muss(t, d.ReicheEin(ctx, rene, nr, 2, ""))
	if stand == trip.Eingereicht {
		return nr, beleg
	}
	muss(t, d.Entscheide(ctx, anna, nr, trip.Abschliessen, 3, ""))
	if stand == trip.Bezahlt {
		// Dafür gibt es noch keinen Schritt im Dienst.
		muss(t, db.Wechsle(ctx, nr, trip.Wechsel{Von: trip.Geprueft, Nach: trip.Bezahlt, Version: 4, Person: anna.ID}))
	}
	return nr, beleg
}

// TestJederSchrittInJedemStand prüft alle Schritte gegen alle Stände. Was dort
// nicht vorgesehen ist, scheitert und lässt die Reise samt Belegen, Beträgen
// und Verlauf unverändert. Das gilt vor allem für geprüfte und ausbezahlte.
func TestJederSchrittInJedemStand(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)

	entscheide := func(e trip.Entscheidung) func(string, int64, int) error {
		return func(nr string, _ int64, v int) error { return d.Entscheide(ctx, anna, nr, e, v, "weil") }
	}
	for _, f := range []struct {
		name string
		in   trip.Stand // nur hier erlaubt
		nach trip.Stand
		tu   func(nr string, beleg int64, version int) error
	}{
		{"genehmigen", trip.Beantragt, trip.Genehmigt, entscheide(trip.Genehmigen)},
		{"ablehnen", trip.Beantragt, trip.Abgelehnt, entscheide(trip.Ablehnen)},
		{"zurückgeben", trip.Eingereicht, trip.Genehmigt, entscheide(trip.Zurueckgeben)},
		{"abschließen", trip.Eingereicht, trip.Geprueft, entscheide(trip.Abschliessen)},
		{"wieder öffnen", trip.Geprueft, trip.Eingereicht, entscheide(trip.Wiederoeffnen)},
		{"einreichen", trip.Genehmigt, trip.Eingereicht, func(nr string, _ int64, v int) error { return d.ReicheEin(ctx, rene, nr, v, "") }},
		{"zurückziehen", trip.Beantragt, trip.Zurueckgezogen, func(nr string, _ int64, v int) error { return d.ZieheZurueck(ctx, rene, nr, v, "") }},
		{"stornieren", trip.Genehmigt, trip.Storniert, func(nr string, id int64, v int) error {
			d.BelegLoeschen(ctx, rene, nr, id) // scheitert, wo auch das Stornieren scheitern muss
			return d.Storniere(ctx, rene, nr, v, "abgesagt")
		}},
		{"Beleg hinzufügen", trip.Genehmigt, trip.Genehmigt, func(nr string, _ int64, _ int) error {
			_, err := d.BelegHinzufuegen(ctx, rene, nr, taxi(100), png)
			return err
		}},
		{"Beleg ändern", trip.Genehmigt, trip.Genehmigt, func(nr string, id int64, _ int) error {
			b := taxi(100)
			b.ID = id
			return d.BelegAendern(ctx, rene, nr, b)
		}},
		{"Beleg löschen", trip.Genehmigt, trip.Genehmigt, func(nr string, id int64, _ int) error { return d.BelegLoeschen(ctx, rene, nr, id) }},
	} {
		for _, stand := range []trip.Stand{trip.Beantragt, trip.Genehmigt, trip.Abgelehnt, trip.Zurueckgezogen, trip.Storniert, trip.Eingereicht, trip.Geprueft, trip.Bezahlt} {
			t.Run(f.name+" in "+string(stand), func(t *testing.T) {
				nr, id := bis(t, db, d, rene, anna, stand)
				vorher, err := d.Reise(ctx, rene, nr)
				muss(t, err)
				if vorher.Stand != stand {
					t.Fatalf("vorbereitet in %s", vorher.Stand)
				}
				err = f.tu(nr, id, len(vorher.Verlauf))
				nachher, lesefehler := d.Reise(ctx, rene, nr)
				muss(t, lesefehler)
				if stand != f.in {
					if !errors.Is(err, trip.ErrStand) {
						t.Errorf("%v, erwartet ErrStand", err)
					}
					if !reflect.DeepEqual(vorher, nachher) {
						t.Errorf("trotzdem geändert:\n%+v\n%+v", vorher, nachher)
					}
					return
				}
				if err != nil || nachher.Stand != f.nach {
					t.Errorf("%v, Stand %s", err, nachher.Stand)
				}
				if reflect.DeepEqual(vorher, nachher) {
					t.Error("hat nichts bewirkt")
				}
			})
		}
	}
}

// Eine veraltete oder erfundene Version gilt für keinen Schritt.
func TestVersionMussStimmen(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	offen, _ := bis(t, db, d, rene, anna, trip.Beantragt)
	genehmigt, _ := bis(t, db, d, rene, anna, trip.Genehmigt)
	eingereicht, _ := bis(t, db, d, rene, anna, trip.Eingereicht)
	for _, v := range []int{-1, 0, 4} {
		for name, err := range map[string]error{
			"genehmigen":  d.Entscheide(ctx, anna, offen, trip.Genehmigen, v, ""),
			"ablehnen":    d.Entscheide(ctx, anna, offen, trip.Ablehnen, v, "weil"),
			"einreichen":  d.ReicheEin(ctx, rene, genehmigt, v, ""),
			"zurückgeben": d.Entscheide(ctx, anna, eingereicht, trip.Zurueckgeben, v, "weil"),
			"abschließen": d.Entscheide(ctx, anna, eingereicht, trip.Abschliessen, v, ""),
		} {
			if !errors.Is(err, trip.ErrStand) {
				t.Errorf("%s mit Version %d: %v", name, v, err)
			}
		}
	}
}

// gleichzeitig führt f n-mal parallel aus und zählt die Erfolge. Andere
// Fehler als ErrStand und ErrNichtGefunden sind nicht vorgesehen.
func gleichzeitig(t *testing.T, n int, f func(int) error) int {
	t.Helper()
	var erfolge atomic.Int32
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if err := f(i); err == nil {
				erfolge.Add(1)
			} else if !errors.Is(err, trip.ErrStand) && !errors.Is(err, trip.ErrNichtGefunden) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	return int(erfolge.Load())
}

// Ein Doppelklick darf keinen Schritt doppelt ausführen.
func TestDoppelklick(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, id := bis(t, db, d, rene, anna, trip.Genehmigt)
	if n := gleichzeitig(t, 5, func(int) error { return d.BelegLoeschen(ctx, rene, nr, id) }); n != 1 {
		t.Errorf("Beleg %d-mal gelöscht", n)
	}
	if n := gleichzeitig(t, 5, func(int) error { return d.ReicheEin(ctx, rene, nr, 2, "") }); n != 1 {
		t.Errorf("%d-mal eingereicht", n)
	}
	if n := gleichzeitig(t, 5, func(int) error { return d.Entscheide(ctx, anna, nr, trip.Abschliessen, 3, "") }); n != 1 {
		t.Errorf("%d-mal abgeschlossen", n)
	}
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	if len(r.Verlauf) != 4 || len(r.Belege) != 0 || r.Stand != trip.Geprueft {
		t.Errorf("%s, %d Belege, Verlauf %+v", r.Stand, len(r.Belege), r.Verlauf)
	}
}

// Was beim Einreichen gleichzeitig geändert oder gelöscht wird, ist entweder
// vorher fertig oder wird abgelehnt.
func TestEinreichenGleichzeitigMitAenderung(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	for range 10 {
		nr, erster := bis(t, db, d, rene, anna, trip.Genehmigt)
		zweiter, err := d.BelegHinzufuegen(ctx, rene, nr, taxi(500), png)
		muss(t, err)
		var beim trip.Reise
		gleichzeitig(t, 3, func(i int) error {
			switch i {
			case 0:
				return d.BelegLoeschen(ctx, rene, nr, erster)
			case 1:
				b := taxi(700)
				b.ID = zweiter
				return d.BelegAendern(ctx, rene, nr, b)
			}
			err := d.ReicheEin(ctx, rene, nr, 2, "")
			if err == nil {
				beim, err = d.Reise(ctx, rene, nr)
			}
			return err
		})
		danach, err := d.Reise(ctx, rene, nr)
		muss(t, err)
		if beim.Stand != trip.Eingereicht || !reflect.DeepEqual(beim, danach) {
			t.Fatalf("nach dem Einreichen geändert:\n%+v\n%+v", beim, danach)
		}
	}
}

// Nummern zählen je Jahr des Reisebeginns, nicht je Jahr des Antrags.
func TestNummernkreise(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene := benutzer(t, db, "rene", trip.Reisender)
	neu := func(von time.Time, soll string) {
		t.Helper()
		a := antrag()
		a.Essen, a.Von, a.Bis = nil, von, von.Add(48*time.Hour)
		if nr, err := d.Beantrage(ctx, rene, a); err != nil || nr != soll {
			t.Errorf("%s %v, erwartet %s", nr, err, soll)
		}
	}
	silvester := time.Date(2027, 12, 31, 8, 0, 0, 0, time.UTC)
	neu(silvester, "R-2027-001") // endet erst 2028
	neu(silvester.AddDate(0, 0, 1), "R-2028-001")
	neu(silvester, "R-2027-002")
	// Nach 999 geht es vierstellig weiter, auch in der Reihenfolge.
	r, err := d.Reise(ctx, rene, "R-2027-002")
	muss(t, err)
	r.Nummer = "R-2027-999"
	_, err = db.Anlegen(ctx, r, nil)
	muss(t, err)
	neu(silvester, "R-2027-1000")
	neu(silvester, "R-2027-1001")
	if _, err = db.Anlegen(ctx, r, nil); err == nil {
		t.Error("dieselbe Nummer zweimal vergeben")
	}
}

// Liste und Einzelansicht müssen dieselben Beträge zeigen.
func TestListeStimmtMitReiseUeberein(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	for i := range 3 {
		nr, _ := bis(t, db, d, rene, anna, trip.Genehmigt)
		for range i {
			_, err := d.BelegHinzufuegen(ctx, rene, nr, taxi(999), png)
			muss(t, err)
		}
	}
	eigene, err := d.Eigene(ctx, rene)
	muss(t, err)
	fremde, err := d.ZuBearbeiten(ctx, anna)
	muss(t, err)
	if len(eigene) != 3 || !reflect.DeepEqual(eigene, fremde) {
		t.Errorf("%d eigene, %d zu bearbeiten", len(eigene), len(fremde))
	}
	// 75,00 € Taggeld, ein Taxi um 18,40 € und die zusätzlichen Belege. Die neueste zuerst.
	for i, soll := range []rules.Cent{9340 + 2*999, 9340 + 999, 9340} {
		r, err := d.Reise(ctx, rene, eigene[i].Nummer)
		muss(t, err)
		if eigene[i].Erstattung() != soll || r.Erstattung() != soll {
			t.Errorf("%s: Liste %s, Reise %s, erwartet %s", r.Nummer, eigene[i].Erstattung(), r.Erstattung(), soll)
		}
	}
}

func TestTexteBleibenGleich(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	const text = `Größe "ÄÖÜß" €, O'Hara'); DROP TABLE reisen;-- % _ \ <b> 🚆`
	a := auslandsantrag()
	a.Ziel, a.Zweck, a.Adresse, a.Weitere[0].Ort = text, text, text, text
	nr, err := d.Beantrage(ctx, rene, a)
	muss(t, err)
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, text))
	b := taxi(100)
	b.Name = text
	_, err = d.BelegHinzufuegen(ctx, rene, nr, b, png)
	muss(t, err)
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	for i, s := range []string{r.Ziel, r.Zweck, r.Adresse, r.Weitere[0].Ort, r.Verlauf[1].Bemerkung, r.Belege[0].Name} {
		if s != text {
			t.Errorf("Feld %d: %q", i, s)
		}
	}
	for _, nr := range []string{"", "%", "r-2027-001", "R-2027-001 ", "' OR '1'='1", "R-2027-001\x00"} {
		if _, err := d.Reise(ctx, rene, nr); !errors.Is(err, trip.ErrNichtGefunden) {
			t.Errorf("Reise %q: %v", nr, err)
		}
	}
}

// Abmelden beendet genau eine Sitzung, und in der Datenbank steht nie der
// Schlüssel aus dem Cookie.
func TestSitzungen(t *testing.T) {
	ctx := t.Context()
	adresse := pgtest.Adresse(t)
	db := pgtest.Oeffne(t, adresse)
	a := auth.NeuerDienst(nil, db)
	person := func(k string) auth.Person {
		return auth.Person{Anbieter: "test", Kennung: k, Name: k, Rolle: trip.Reisender}
	}
	handy, rene, err := a.Starte(ctx, person("rene"))
	muss(t, err)
	tisch, _, err := a.Starte(ctx, person("rene"))
	muss(t, err)
	otto, _, err := a.Starte(ctx, person("otto"))
	muss(t, err)

	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(context.Background())
	anzahl := func(wo string, x ...any) (n int) {
		t.Helper()
		muss(t, c.QueryRow(ctx, "SELECT count(*) FROM sitzungen WHERE "+wo, x...).Scan(&n))
		return n
	}
	if n := anzahl("schluessel = $1 OR encode(schluessel, 'escape') LIKE '%' || $2 || '%'", []byte(handy), handy); n != 0 {
		t.Error("der Schlüssel steht im Klartext in der Datenbank")
	}

	muss(t, a.Abmelden(ctx, handy))
	muss(t, a.Abmelden(ctx, handy)) // ein zweites Mal schadet nicht
	if _, err := a.Benutzer(ctx, handy); !errors.Is(err, auth.ErrKeineSitzung) {
		t.Errorf("abgemeldet: %v", err)
	}
	if b, err := a.Benutzer(ctx, tisch); err != nil || b.ID != rene.ID {
		t.Errorf("zweites Gerät: %+v %v", b, err)
	}
	if b, err := a.Benutzer(ctx, otto); err != nil || b.ID == rene.ID {
		t.Errorf("andere Person: %+v %v", b, err)
	}
	for _, s := range []string{"", "x", strings.ToLower(tisch), tisch + " "} {
		if _, err := a.Benutzer(ctx, s); !errors.Is(err, auth.ErrKeineSitzung) {
			t.Errorf("Schlüssel %q: %v", s, err)
		}
	}

	// Abgelaufene Sitzungen verschwinden bei der nächsten Anmeldung.
	_, err = c.Exec(ctx, "UPDATE sitzungen SET ablauf = now() - interval '1 second'")
	muss(t, err)
	if _, err := a.Benutzer(ctx, tisch); !errors.Is(err, auth.ErrKeineSitzung) {
		t.Errorf("abgelaufen: %v", err)
	}
	_, _, err = a.Starte(ctx, person("rene"))
	muss(t, err)
	if n := anzahl("true"); n != 1 {
		t.Errorf("%d Sitzungen übrig", n)
	}
}

// Zwei gleichzeitige erste Anmeldungen ergeben ein Konto.
func TestErsteAnmeldungGleichzeitig(t *testing.T) {
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	var ids [8]int64
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			b, err := db.BenutzerSpeichern(context.Background(), auth.Person{Anbieter: "ldap", Kennung: "uuid", Name: fmt.Sprint(i), Rolle: trip.Reisender})
			if err != nil {
				t.Error(err)
			}
			ids[i] = b.ID
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] || id == 0 {
			t.Fatalf("mehrere Konten: %v", ids)
		}
	}
}

// Ein älteres Programm darf eine neuere Datenbank nicht öffnen.
func TestNeueresSchema(t *testing.T) {
	ctx := t.Context()
	adresse := pgtest.Adresse(t)
	pgtest.Oeffne(t, adresse).Close()
	pgtest.Oeffne(t, adresse).Close() // ein zweiter Start ändert nichts
	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(context.Background())
	_, err = c.Exec(ctx, "INSERT INTO schritte (nummer) SELECT max(nummer) + 1 FROM schritte")
	muss(t, err)
	if db, err := postgres.Oeffne(ctx, adresse); err == nil {
		db.Close()
		t.Error("neueres Schema geöffnet")
	} else if !strings.Contains(err.Error(), "neuer als dieses Programm") {
		t.Error(err)
	}
}
