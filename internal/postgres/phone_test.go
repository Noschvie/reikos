// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/pgtest"
	"github.com/Noschvie/reikos/internal/postgres"
	"github.com/Noschvie/reikos/internal/trip"
)

// genehmigt legt eine genehmigte Reise an. Ihr Verlauf hat zwei Einträge.
func genehmigt(t *testing.T, db *postgres.DB, d *trip.Dienst, rene, anna trip.Benutzer) string {
	t.Helper()
	nr, err := d.Beantrage(context.Background(), rene, antrag())
	muss(t, err)
	muss(t, d.Entscheide(context.Background(), anna, nr, trip.Genehmigen, 1, ""))
	return nr
}

func erwarte(t *testing.T, was string, err, soll error) {
	t.Helper()
	if !errors.Is(err, soll) {
		t.Errorf("%s: %v statt %v", was, err, soll)
	}
}

func TestFotoWirdBeleg(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr, andere := genehmigt(t, db, d, rene, anna), genehmigt(t, db, d, rene, anna)

	schluessel, _, err := d.OeffneZugang(ctx, rene, nr)
	muss(t, err)
	muss(t, d.FotoHinzufuegen(ctx, schluessel, png))
	if err := d.FotoHinzufuegen(ctx, schluessel, []byte("<html>")); err == nil {
		t.Error("HTML angenommen")
	}
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	if len(r.Fotos) != 1 || r.Fotos[0].Typ != "image/png" || len(r.Belege) != 0 || r.Belegsumme() != 0 {
		t.Fatalf("%+v", r.Fotos)
	}
	foto := r.Fotos[0].ID

	// Ein Foto ohne Angaben hält Einreichen und Stornieren auf, auch wenn es
	// erst nach der Prüfung im Dienst dazukommt.
	if err := d.ReicheEin(ctx, rene, nr, 2, ""); err == nil {
		t.Error("mit Foto ohne Angaben eingereicht")
	}
	if err := d.Storniere(ctx, rene, nr, 2, "entfällt"); err == nil {
		t.Error("mit Foto storniert")
	}
	erwarte(t, "Wechsel im Speicher", db.Wechsle(ctx, nr, trip.Wechsel{Von: trip.Genehmigt, Nach: trip.Eingereicht, Version: 2, Person: rene.ID, OhneFotos: true}), trip.ErrStand)

	_, _, err = d.FotoDatei(ctx, anna, nr, foto)
	erwarte(t, "Foto für Abrechner", err, trip.ErrVerboten)
	_, _, err = d.FotoDatei(ctx, rene, andere, foto)
	erwarte(t, "Foto über eine andere Reise", err, trip.ErrNichtGefunden)
	b := trip.Beleg{Art: trip.ArtTaxi, Datum: "2027-01-18", Positionen: position(1840, 100)}
	_, err = d.BelegAusFoto(ctx, rene, andere, foto, b)
	erwarte(t, "Beleg über eine andere Reise", err, trip.ErrNichtGefunden)
	_, err = d.BelegAusFoto(ctx, anna, nr, foto, b)
	erwarte(t, "Beleg durch Abrechner", err, trip.ErrVerboten)

	id, err := d.BelegAusFoto(ctx, rene, nr, foto, b)
	muss(t, err)
	typ, datei, err := d.BelegDatei(ctx, rene, nr, id)
	muss(t, err)
	if typ != "image/png" || string(datei) != string(png) {
		t.Errorf("%s %q", typ, datei)
	}
	_, err = d.BelegAusFoto(ctx, rene, nr, foto, b)
	erwarte(t, "zweimal erfasst", err, trip.ErrNichtGefunden)
	muss(t, d.ReicheEin(ctx, rene, nr, 2, ""))

	// Eingereicht gilt auch ein noch nicht abgelaufener Code nicht mehr.
	erwarte(t, "nach dem Einreichen", d.FotoHinzufuegen(ctx, schluessel, png), trip.ErrKeinZugang)
	_, _, err = d.OeffneZugang(ctx, rene, nr)
	erwarte(t, "neuer Code nach dem Einreichen", err, trip.ErrStand)
}

func TestZugangGilt(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Oeffne(t, pgtest.Adresse(t))
	d := dienst(t, db)
	rene, anna := benutzer(t, db, "rene", trip.Reisender), benutzer(t, db, "anna", trip.Abrechner)
	nr := genehmigt(t, db, d, rene, anna)
	_, _, err := d.OeffneZugang(ctx, anna, nr)
	erwarte(t, "fremde Reise, Abrechner", err, trip.ErrVerboten)
	_, _, err = d.OeffneZugang(ctx, benutzer(t, db, "eva", trip.Reisender), nr)
	erwarte(t, "fremde Reise", err, trip.ErrNichtGefunden)

	alt, _, err := d.OeffneZugang(ctx, rene, nr)
	muss(t, err)
	neu, z, err := d.OeffneZugang(ctx, rene, nr)
	muss(t, err)
	erwarte(t, "ersetzter Code", d.FotoHinzufuegen(ctx, alt, png), trip.ErrKeinZugang)
	erwarte(t, "erfundener Code", d.FotoHinzufuegen(ctx, "erfunden", png), trip.ErrKeinZugang)
	if g, err := d.Zugang(ctx, neu); err != nil || g.Nummer != nr {
		t.Errorf("%+v %v", g, err)
	}
	// Genau bis zum Ablauf, auch beim Speichern.
	h := sha256.Sum256([]byte(neu))
	muss(t, db.FotoAnlegen(ctx, h, z.Ablauf.Add(-time.Second), "image/png", png))
	erwarte(t, "abgelaufen", db.FotoAnlegen(ctx, h, z.Ablauf.Add(time.Second), "image/png", png), trip.ErrKeinZugang)
	_, err = db.Zugang(ctx, h, z.Ablauf.Add(time.Second))
	erwarte(t, "Seite nach Ablauf", err, trip.ErrKeinZugang)

	for range trip.MaxFotos - 1 {
		muss(t, d.FotoHinzufuegen(ctx, neu, png))
	}
	erwarte(t, "zu viele", db.FotoAnlegen(ctx, h, time.Now(), "image/png", png), trip.ErrZuViele)
	r, err := d.Reise(ctx, rene, nr)
	muss(t, err)
	muss(t, d.FotoLoeschen(ctx, rene, nr, r.Fotos[0].ID))
	muss(t, d.FotoHinzufuegen(ctx, neu, png))

	muss(t, d.BeendeZugang(ctx, rene, nr))
	erwarte(t, "beendet", d.FotoHinzufuegen(ctx, neu, png), trip.ErrKeinZugang)
}
