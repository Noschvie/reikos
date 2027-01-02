// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/trip"
)

func TestPostausgang(t *testing.T) {
	ctx := context.Background()
	adresse := pgtest.Adresse(t)
	db := pgtest.Oeffne(t, adresse)
	c, err := pgx.Connect(ctx, adresse)
	muss(t, err)
	defer c.Close(ctx)
	d := dienst(t, db)
	d.Melde(trip.Meldungen{})
	person := func(kennung, email string, rolle trip.Rolle) trip.Benutzer {
		t.Helper()
		b, err := db.BenutzerSpeichern(ctx, auth.Person{Anbieter: "test", Kennung: kennung, Name: kennung, Email: email, Rolle: rolle})
		muss(t, err)
		return b
	}
	rene := person("rene", "rene@example.com", trip.Reisender)
	anna := person("anna", "anna@example.com", trip.Abrechner)
	person("ohne", "", trip.Abrechner)
	person("lange weg", "weg@example.com", trip.Abrechner)
	_, err = c.Exec(ctx, "UPDATE benutzer SET angemeldet = now() - interval '91 days' WHERE name = 'lange weg'")
	muss(t, err)

	var gesendet []string
	leere := func(antwort error, endgueltig bool) {
		t.Helper()
		gesendet = nil
		for {
			fertig, versand, err := db.VersendeNaechste(ctx, func(n trip.Nachricht) (bool, error) {
				gesendet = append(gesendet, n.An)
				return endgueltig, antwort
			})
			muss(t, err)
			if fertig {
				return
			}
			if !errors.Is(versand, antwort) {
				t.Errorf("gemeldet: %v", versand)
			}
		}
	}
	erwarte := func(was string, soll ...string) {
		t.Helper()
		if len(gesendet) != len(soll) || len(soll) > 0 && gesendet[0] != soll[0] {
			t.Errorf("%s: %v, erwartet %v", was, gesendet, soll)
		}
	}
	nr, err := d.Beantrage(ctx, rene, antrag())
	muss(t, err)
	leere(nil, false)
	erwarte("Antrag", "anna@example.com")
	leere(nil, false)
	erwarte("noch einmal")

	// Scheitert der Schritt, entsteht auch keine E-Mail.
	if err := d.Entscheide(ctx, anna, nr, trip.Genehmigen, 9, ""); !errors.Is(err, trip.ErrStand) {
		t.Fatal(err)
	}
	leere(nil, false)
	erwarte("gescheiterter Schritt")

	// Antwortet der Server nicht, folgt später ein weiterer Versuch.
	muss(t, d.Entscheide(ctx, anna, nr, trip.Genehmigen, 1, ""))
	leere(errors.New("nicht erreichbar"), false)
	erwarte("erster Versuch", "rene@example.com")
	leere(nil, false)
	erwarte("sofort danach")
	_, err = c.Exec(ctx, "UPDATE emails SET naechster = now() WHERE versuche = 1 AND fehler = 'nicht erreichbar' AND naechster BETWEEN now() AND now() + interval '61 seconds'")
	muss(t, err)
	leere(errors.New("unbekannte Adresse"), true)
	erwarte("zweiter Versuch", "rene@example.com")
	var liegt int
	muss(t, c.QueryRow(ctx, "SELECT count(*) FROM emails WHERE naechster IS NULL AND versuche = 2 AND fehler = 'unbekannte Adresse'").Scan(&liegt))
	if liegt != 1 {
		t.Error("nicht aufgegeben")
	}
}

// Zwei Server verschicken dieselbe E-Mail nicht doppelt.
func TestPostausgangGleichzeitig(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	_, err := db.BenutzerSpeichern(ctx, auth.Person{Anbieter: "test", Kennung: "anna", Name: "anna", Email: "anna@example.com", Rolle: trip.Abrechner})
	muss(t, err)
	d := dienst(t, db)
	d.Melde(trip.Meldungen{})
	_, err = d.Beantrage(ctx, benutzer(t, db, "rene", trip.Reisender), antrag())
	muss(t, err)
	zweiter := 0
	_, _, err = db.VersendeNaechste(ctx, func(trip.Nachricht) (bool, error) {
		fertig, _, err := db.VersendeNaechste(ctx, func(trip.Nachricht) (bool, error) { zweiter++; return false, nil })
		if err != nil || !fertig {
			t.Errorf("%v %v", fertig, err)
		}
		return false, nil
	})
	muss(t, err)
	if zweiter != 0 {
		t.Error("doppelt verschickt")
	}
}
