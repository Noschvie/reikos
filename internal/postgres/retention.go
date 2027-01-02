// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/Noschvie/reikos/internal/trip"
)

var _ trip.Archiv = (*DB)(nil)

// LoescheAbgelaufene erfüllt trip.Archiv. Ein zweiter Server wartet an den
// gesperrten Zeilen und findet danach nichts mehr.
func (s *DB) LoescheAbgelaufene(ctx context.Context, jahre int, jetzt time.Time) (g trip.Geloescht, err error) {
	if jahre < trip.MinAufbewahrung {
		return g, fmt.Errorf("Aufbewahrung von %d Jahren ist zu kurz", jahre)
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "SELECT extract(year FROM $1::timestamptz AT TIME ZONE 'Europe/Vienna')::integer - 1 - $2::integer", jetzt, jahre).Scan(&g.BisJahr); err != nil {
			return err
		}
		ids, err := abgelaufen(ctx, tx, &g)
		if err != nil {
			return err
		}
		// E-Mails nennen keine Reise, entstehen aber immer zusammen mit einem
		// Eintrag im Verlauf. Das Jahr genügt daher.
		for _, l := range []struct {
			anweisung string
			wert      any
		}{
			{"DELETE FROM handyzugaenge WHERE reise = ANY($1)", ids},
			{"DELETE FROM fotos WHERE reise = ANY($1)", ids},
			{"DELETE FROM belege WHERE reise = ANY($1)", ids},
			{"DELETE FROM verlauf WHERE reise = ANY($1)", ids},
			{"DELETE FROM reisen WHERE id = ANY($1)", ids},
			{"DELETE FROM emails WHERE extract(year FROM angelegt AT TIME ZONE 'Europe/Vienna') <= $1", g.BisJahr},
			// Konten, die ebenso lange ruhen und zu nichts mehr gehören. Eine neue
			// Anmeldung legt sie wieder an.
			{`DELETE FROM benutzer b WHERE extract(year FROM angemeldet AT TIME ZONE 'Europe/Vienna') <= $1
				AND NOT EXISTS (SELECT FROM reisen WHERE inhaber = b.id)
				AND NOT EXISTS (SELECT FROM verlauf WHERE benutzer = b.id)
				AND NOT EXISTS (SELECT FROM sitzungen WHERE benutzer = b.id)`, g.BisJahr},
		} {
			if _, err := tx.ExecContext(ctx, l.anweisung, l.wert); err != nil {
				return err
			}
		}
		g.Reisen = len(ids)
		return nil
	})
	return g, err
}

// abgelaufen sperrt alle Reisen, deren Frist vorbei ist, und liefert die
// beendeten. Die übrigen nennt es in g.
func abgelaufen(ctx context.Context, tx *sql.Tx, g *trip.Geloescht) ([]int64, error) {
	zeilen, err := tx.QueryContext(ctx, `SELECT r.id, r.nummer, r.stand FROM reisen r
		WHERE extract(year FROM r.bis) <= $1
		AND NOT EXISTS (SELECT FROM verlauf v WHERE v.reise = r.id AND extract(year FROM v.zeit AT TIME ZONE 'Europe/Vienna') > $1)
		ORDER BY r.id FOR UPDATE`, g.BisJahr)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	ids := []int64{} // nie null
	for zeilen.Next() {
		var id int64
		var nummer string
		var stand trip.Stand
		if err := zeilen.Scan(&id, &nummer, &stand); err != nil {
			return nil, err
		}
		if slices.Contains(trip.Beendet, stand) {
			ids = append(ids, id)
		} else {
			g.Offen = append(g.Offen, nummer)
		}
	}
	return ids, zeilen.Err()
}
