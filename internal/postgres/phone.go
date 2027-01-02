// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Noschvie/reikos/internal/trip"
)

// ZugangAnlegen speichert den Zugang und räumt abgelaufene weg.
func (s *DB) ZugangAnlegen(ctx context.Context, nr string, schluessel [32]byte, ablauf time.Time) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM handyzugaenge WHERE ablauf <= now()"); err != nil {
		return err
	}
	return s.gesperrt(ctx, nr, trip.Genehmigt, func(tx *sql.Tx, id int64) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO handyzugaenge (reise, schluessel, ablauf) VALUES ($1,$2,$3)
			ON CONFLICT (reise) DO UPDATE SET schluessel = excluded.schluessel, ablauf = excluded.ablauf`, id, schluessel[:], ablauf)
		return err
	})
}

// ZugangLoeschen beendet den Zugang der Reise, falls es einen gibt.
func (s *DB) ZugangLoeschen(ctx context.Context, nr string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM handyzugaenge WHERE reise = (SELECT id FROM reisen WHERE nummer = $1)", nr)
	return err
}

// Zugang liefert einen gültigen Zugang zu einer genehmigten Reise.
func (s *DB) Zugang(ctx context.Context, schluessel [32]byte, jetzt time.Time) (trip.Zugang, error) {
	var z trip.Zugang
	err := s.db.QueryRowContext(ctx, `SELECT r.nummer, z.ablauf FROM handyzugaenge z JOIN reisen r ON r.id = z.reise
		WHERE z.schluessel = $1 AND z.ablauf > $2 AND r.stand = $3`, schluessel[:], jetzt, trip.Genehmigt).Scan(&z.Nummer, &z.Ablauf)
	if errors.Is(err, sql.ErrNoRows) {
		err = trip.ErrKeinZugang
	}
	return z, err
}

// FotoAnlegen speichert eine Datei vom Handy. Die Reise bleibt dabei gesperrt,
// damit sie niemand gleichzeitig einreicht.
func (s *DB) FotoAnlegen(ctx context.Context, schluessel [32]byte, jetzt time.Time, typ string, datei []byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT r.id FROM handyzugaenge z JOIN reisen r ON r.id = z.reise
			WHERE z.schluessel = $1 AND z.ablauf > $2 AND r.stand = $3 FOR UPDATE`, schluessel[:], jetzt, trip.Genehmigt).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return trip.ErrKeinZugang
		}
		if err != nil {
			return err
		}
		var wartend int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM fotos WHERE reise = $1", id).Scan(&wartend); err != nil {
			return err
		}
		if wartend >= trip.MaxFotos {
			return trip.ErrZuViele
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO fotos (reise, typ, datei) VALUES ($1,$2,$3)", id, typ, datei)
		return err
	})
}

// fotos liest die Fotos einer Reise ohne Dateiinhalt, das älteste zuerst.
func (s *DB) fotos(ctx context.Context, nr string) ([]trip.Foto, error) {
	zeilen, err := s.db.QueryContext(ctx, "SELECT f.id, f.typ, f.zeit FROM fotos f JOIN reisen r ON r.id = f.reise WHERE r.nummer = $1 ORDER BY f.id", nr)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	var l []trip.Foto
	for zeilen.Next() {
		var f trip.Foto
		if err := zeilen.Scan(&f.ID, &f.Typ, &f.Zeit); err != nil {
			return nil, err
		}
		l = append(l, f)
	}
	return l, zeilen.Err()
}

// FotoLoeschen entfernt ein Foto.
func (s *DB) FotoLoeschen(ctx context.Context, nr string, id int64) error {
	return s.gesperrt(ctx, nr, trip.Genehmigt, func(tx *sql.Tx, reise int64) error {
		return getroffen(tx.ExecContext(ctx, "DELETE FROM fotos WHERE id = $1 AND reise = $2", id, reise))
	})
}

// FotoDatei liefert Typ und Inhalt eines Fotos dieser Reise.
func (s *DB) FotoDatei(ctx context.Context, nr string, id int64) (typ string, datei []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT f.typ, f.datei FROM fotos f JOIN reisen r ON r.id = f.reise
		WHERE r.nummer = $1 AND f.id = $2`, nr, id).Scan(&typ, &datei)
	if errors.Is(err, sql.ErrNoRows) {
		err = trip.ErrNichtGefunden
	}
	return typ, datei, err
}

// BelegAusFoto verschiebt die Datei eines Fotos in einen neuen Beleg.
func (s *DB) BelegAusFoto(ctx context.Context, nr string, v trip.Vermerk, b trip.Beleg, foto int64) (int64, error) {
	return s.belegAnlegen(ctx, nr, v, b, func(tx *sql.Tx, reise int64) (typ string, datei []byte, err error) {
		err = tx.QueryRowContext(ctx, "DELETE FROM fotos WHERE id = $1 AND reise = $2 RETURNING typ, datei", foto, reise).Scan(&typ, &datei)
		if errors.Is(err, sql.ErrNoRows) {
			err = trip.ErrNichtGefunden
		}
		return typ, datei, err
	})
}
