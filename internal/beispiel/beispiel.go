// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package beispiel füllt eine leere Datenbank mit erfundenen Reisen.
package beispiel

import (
	"context"
	"embed"
	"time"

	"github.com/Noschvie/reikos/internal/anmeldung"
	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
)

//go:embed *.png
var bilder embed.FS

// Speicher ist, was zum Anlegen der Beispiele nötig ist.
type Speicher interface {
	reise.Speicher
	anmeldung.Speicher
}

// Fuelle legt für die Person drei Beispielreisen an, sofern es noch gar keine
// Reise gibt. Genehmigt hat sie eine erfundene Person ohne Zugang.
func Fuelle(ctx context.Context, d *reise.Dienst, s Speicher, wer reise.Benutzer) error {
	vorhanden, err := s.Reisen(ctx)
	if err != nil || len(vorhanden) > 0 {
		return err
	}
	petra, err := s.BenutzerSpeichern(ctx, anmeldung.Person{Anbieter: "beispiel", Kennung: "genehmigung", Name: "Petra Moser", Rolle: reise.Abrechner})
	if err != nil {
		return err
	}
	zeit := func(monat time.Month, tag, std, min int, jahr int) time.Time {
		return time.Date(jahr, monat, tag, std, min, 0, 0, time.UTC)
	}
	for _, r := range []reise.Reise{
		{Nummer: "R-2026-146", Stand: reise.Bezahlt, Antrag: reise.Antrag{Ziel: "Linz", Land: regeln.Inland, Projekt: "2041 Kundenportal", Zweck: "Abnahme vor Ort",
			Von: zeit(12, 9, 8, 0, 2026), Bis: zeit(12, 9, 17, 30, 2026), Fahrt: regeln.Privatauto, Kilometer: 370, Naechtigung: regeln.Hotel}},
		{Nummer: "R-2026-148", Stand: reise.Genehmigt, Antrag: reise.Antrag{Ziel: "Salzburg", Land: regeln.Inland, Projekt: "1003 Weiterbildung", Zweck: "Schulung",
			Von: zeit(12, 14, 6, 50, 2026), Bis: zeit(12, 15, 18, 20, 2026), Fahrt: regeln.Bahn, Naechtigung: regeln.Hotel}},
		{Nummer: "R-2027-002", Stand: reise.Beantragt, Antrag: reise.Antrag{Ziel: "München", Land: "DE", Projekt: "1007 Vertrieb", Zweck: "Partnertreffen",
			Adresse: "Muster GmbH, Beispielstraße 1, München",
			Von:     zeit(1, 25, 7, 30, 2027), Bis: zeit(1, 27, 15, 10, 2027),
			Ausreise: zeit(1, 25, 10, 20, 2027), Einreise: zeit(1, 27, 12, 15, 2027), Fahrt: regeln.Bahn, Naechtigung: regeln.Hotel}},
	} {
		if r.Berechnung, err = d.Berechne(r.Antrag); err != nil {
			return err
		}
		ziel := r.Stand
		r.Stand, r.Inhaber = reise.Beantragt, wer
		if _, err = s.Anlegen(ctx, r); err != nil {
			return err
		}
		if ziel != reise.Beantragt {
			if err = s.Wechsle(ctx, r.Nummer, reise.Wechsel{Von: reise.Beantragt, Nach: ziel, Version: 1, Person: petra.ID}); err != nil {
				return err
			}
		}
	}
	const salzburg = "R-2026-148"
	if _, err = beleg(ctx, d, wer, salzburg, "bahn.png", reise.Beleg{Art: reise.ArtBahn, Name: "Bahnticket", Datum: "2026-12-14", Positionen: position(8420, 100)}); err != nil {
		return err
	}
	_, err = beleg(ctx, d, wer, salzburg, "hotel.png", reise.Beleg{Art: reise.ArtHotel, Name: "Hotel, 1 Nacht", Datum: "2026-12-15", Positionen: position(11900, 100)})
	return err
}

// Taxi fügt einer genehmigten Reise einen erfundenen Taxibeleg hinzu.
func Taxi(ctx context.Context, d *reise.Dienst, wer reise.Benutzer, nummer string) (int64, error) {
	r, err := d.Reise(ctx, wer, nummer)
	if err != nil {
		return 0, err
	}
	b := reise.Beleg{Art: reise.ArtTaxi, Name: "Taxi zum Kunden", Datum: r.Von.Format(time.DateOnly), Ausland: r.Ausland(), Positionen: position(1840, 100)}
	return beleg(ctx, d, wer, nummer, "taxi.png", b)
}

func position(brutto regeln.Cent, satz int) []reise.Position {
	return []reise.Position{{Satz: satz, Brutto: brutto, Steuer: regeln.Enthalten(brutto, satz)}}
}

func beleg(ctx context.Context, d *reise.Dienst, wer reise.Benutzer, nummer, bild string, b reise.Beleg) (int64, error) {
	datei, err := bilder.ReadFile(bild)
	if err != nil {
		return 0, err
	}
	return d.BelegHinzufuegen(ctx, wer, nummer, b, datei)
}
