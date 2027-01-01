// Package beispiel füllt eine leere Datenbank mit erfundenen Reisen.
package beispiel

import (
	"context"
	"embed"
	"time"

	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
)

//go:embed *.png
var bilder embed.FS

// Fuelle legt drei Beispielreisen an, sofern noch keine Reise vorhanden ist.
func Fuelle(ctx context.Context, d *reise.Dienst, s reise.Speicher) error {
	vorhanden, err := d.Reisen(ctx)
	if err != nil || len(vorhanden) > 0 {
		return err
	}
	zeit := func(monat time.Month, tag, std, min int, jahr int) time.Time {
		return time.Date(jahr, monat, tag, std, min, 0, 0, time.UTC)
	}
	for _, r := range []reise.Reise{
		{Nummer: "R-2026-146", Stand: reise.Bezahlt, Antrag: reise.Antrag{Ziel: "Linz", Projekt: "2041 Kundenportal", Zweck: "Abnahme vor Ort",
			Von: zeit(12, 9, 8, 0, 2026), Bis: zeit(12, 9, 17, 30, 2026), Fahrt: regeln.Privatauto, Kilometer: 370, Naechtigung: regeln.Hotel}},
		{Nummer: "R-2026-148", Stand: reise.Genehmigt, Antrag: reise.Antrag{Ziel: "Salzburg", Projekt: "1003 Weiterbildung", Zweck: "Schulung",
			Von: zeit(12, 14, 6, 50, 2026), Bis: zeit(12, 15, 18, 20, 2026), Fahrt: regeln.Bahn, Naechtigung: regeln.Hotel}},
		{Nummer: "R-2027-002", Stand: reise.Beantragt, Antrag: reise.Antrag{Ziel: "München", Projekt: "1007 Vertrieb", Zweck: "Partnertreffen",
			Adresse: "Muster GmbH, Beispielstraße 1, München",
			Von:     zeit(1, 25, 7, 30, 2027), Bis: zeit(1, 27, 15, 10, 2027), Fahrt: regeln.Bahn, Naechtigung: regeln.Hotel}},
	} {
		if r.Berechnung, err = d.Berechne(r.Antrag); err != nil {
			return err
		}
		if _, err = s.Anlegen(ctx, r); err != nil {
			return err
		}
	}
	const salzburg = "R-2026-148"
	if _, err = beleg(ctx, d, salzburg, "bahn.png", reise.Beleg{Art: reise.ArtBahn, Name: "Bahnticket", Betrag: 8420, Steuer: 10}); err != nil {
		return err
	}
	_, err = beleg(ctx, d, salzburg, "hotel.png", reise.Beleg{Art: reise.ArtHotel, Name: "Hotel, 1 Nacht", Betrag: 11900, Steuer: 10})
	return err
}

// Taxi fügt einer genehmigten Reise einen erfundenen Taxibeleg hinzu.
func Taxi(ctx context.Context, d *reise.Dienst, nummer string) (int64, error) {
	r, err := d.Reise(ctx, nummer)
	if err != nil {
		return 0, err
	}
	b := reise.Beleg{Art: reise.ArtTaxi, Name: "Taxi zum Kunden", Betrag: 1840, Steuer: 10}
	if z, _ := reise.FindeZiel(r.Ziel); z.Ausland() {
		b.Steuer = 0
	}
	return beleg(ctx, d, nummer, "taxi.png", b)
}

func beleg(ctx context.Context, d *reise.Dienst, nummer, bild string, b reise.Beleg) (int64, error) {
	datei, err := bilder.ReadFile(bild)
	if err != nil {
		return 0, err
	}
	return d.BelegHinzufuegen(ctx, nummer, b, datei)
}
