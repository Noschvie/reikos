// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package sample füllt eine leere Datenbank mit erfundenen Reisen.
package sample

import (
	"context"
	"embed"
	"errors"
	"time"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

//go:embed *.png
var bilder embed.FS

// Projekte sind erfunden.
var Projekte = []trip.Projekt{{Nummer: "1003", Name: "Weiterbildung"}, {Nummer: "1007", Name: "Vertrieb"}, {Nummer: "2041", Name: "Kundenportal"}}

// Speicher ist, was zum Anlegen der Beispiele nötig ist.
type Speicher interface {
	trip.Speicher
	auth.Speicher
}

// Fuelle legt Projekte und für die Person drei Beispielreisen an, sofern es noch gar keine
// Reise gibt. Genehmigt hat sie eine erfundene Person ohne Zugang.
func Fuelle(ctx context.Context, d *trip.Dienst, s Speicher, wer trip.Benutzer) error {
	vorhanden, err := s.Reisen(ctx)
	if err != nil || len(vorhanden) > 0 {
		return err
	}
	petra, err := s.BenutzerSpeichern(ctx, auth.Person{Anbieter: "beispiel", Kennung: "genehmigung", Name: "Petra Moser", Rolle: trip.Abrechner})
	if err != nil {
		return err
	}
	for _, p := range Projekte {
		if err := s.ProjektAnlegen(ctx, p); err != nil && !errors.Is(err, trip.ErrVorhanden) {
			return err
		}
	}
	zeit := func(monat time.Month, tag, std, min int, jahr int) time.Time {
		return time.Date(jahr, monat, tag, std, min, 0, 0, time.UTC)
	}
	for _, r := range []trip.Reise{
		{Nummer: "R-2026-146", Stand: trip.Bezahlt, Antrag: trip.Antrag{Ziel: "Linz", Land: rules.Inland, Projekt: "2041 Kundenportal", Zweck: "Abnahme vor Ort",
			Von: zeit(12, 9, 8, 0, 2026), Bis: zeit(12, 9, 17, 30, 2026), Fahrt: rules.Privatauto, Kilometer: 370, Naechtigung: rules.Hotel}},
		{Nummer: "R-2026-148", Stand: trip.Genehmigt, Antrag: trip.Antrag{Ziel: "Salzburg", Land: rules.Inland, Projekt: "1003 Weiterbildung", Zweck: "Schulung",
			Von: zeit(12, 14, 6, 50, 2026), Bis: zeit(12, 15, 18, 20, 2026), Fahrt: rules.Bahn, Naechtigung: rules.Hotel}},
		{Nummer: "R-2027-002", Stand: trip.Beantragt, Antrag: trip.Antrag{Ziel: "München", Land: "DE", Projekt: "1007 Vertrieb", Zweck: "Partnertreffen",
			Adresse: "Muster GmbH, Beispielstraße 1, München",
			Von:     zeit(1, 25, 7, 30, 2027), Bis: zeit(1, 27, 15, 10, 2027),
			Ausreise: zeit(1, 25, 10, 20, 2027), Einreise: zeit(1, 27, 12, 15, 2027), Fahrt: rules.Bahn, Naechtigung: rules.Hotel}},
	} {
		if r.Berechnung, err = d.Berechne(r.Antrag); err != nil {
			return err
		}
		ziel := r.Stand
		r.Stand, r.Inhaber = trip.Beantragt, wer
		if _, err = s.Anlegen(ctx, r, nil); err != nil {
			return err
		}
		if ziel != trip.Beantragt {
			if err = s.Wechsle(ctx, r.Nummer, trip.Wechsel{Von: trip.Beantragt, Nach: ziel, Version: 1, Person: petra.ID}); err != nil {
				return err
			}
		}
	}
	const salzburg = "R-2026-148"
	if _, err = beleg(ctx, d, wer, salzburg, "train.png", trip.Beleg{Art: trip.ArtBahn, Name: "Bahnticket", Datum: "2026-12-14", Positionen: position(8420, 100)}); err != nil {
		return err
	}
	_, err = beleg(ctx, d, wer, salzburg, "hotel.png", trip.Beleg{Art: trip.ArtHotel, Name: "Hotel, 1 Nacht", Datum: "2026-12-15", Positionen: position(11900, 100)})
	return err
}

// Taxi fügt einer genehmigten Reise einen erfundenen Taxibeleg hinzu.
func Taxi(ctx context.Context, d *trip.Dienst, wer trip.Benutzer, nummer string) (int64, error) {
	r, err := d.Reise(ctx, wer, nummer)
	if err != nil {
		return 0, err
	}
	b := trip.Beleg{Art: trip.ArtTaxi, Name: "Taxi zum Kunden", Datum: r.Von.Format(time.DateOnly), Ausland: r.Ausland(), Positionen: position(1840, 100)}
	return beleg(ctx, d, wer, nummer, "taxi.png", b)
}

func position(brutto rules.Cent, satz int) []trip.Position {
	return []trip.Position{{Satz: satz, Brutto: brutto, Steuer: rules.Enthalten(brutto, satz)}}
}

func beleg(ctx context.Context, d *trip.Dienst, wer trip.Benutzer, nummer, bild string, b trip.Beleg) (int64, error) {
	datei, err := bilder.ReadFile(bild)
	if err != nil {
		return 0, err
	}
	return d.BelegHinzufuegen(ctx, wer, nummer, b, datei)
}
