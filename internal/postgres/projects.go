// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Noschvie/reikos/internal/trip"
)

// Projekte liefert alle Projekte nach Nummer.
func (s *DB) Projekte(ctx context.Context) ([]trip.Projekt, error) {
	zeilen, err := s.db.QueryContext(ctx, `SELECT p.id, p.nummer, p.name, p.gesperrt, (SELECT count(*) FROM reisen WHERE projekt_id = p.id)
		FROM projekte p ORDER BY lower(p.nummer)`)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	var l []trip.Projekt
	for zeilen.Next() {
		var p trip.Projekt
		if err := zeilen.Scan(&p.ID, &p.Nummer, &p.Name, &p.Gesperrt, &p.Reisen); err != nil {
			return nil, err
		}
		l = append(l, p)
	}
	return l, zeilen.Err()
}

// ProjektAnlegen speichert ein neues Projekt.
func (s *DB) ProjektAnlegen(ctx context.Context, p trip.Projekt) error {
	err := getroffen(s.db.ExecContext(ctx, "INSERT INTO projekte (nummer, name, gesperrt) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", p.Nummer, p.Name, p.Gesperrt))
	if errors.Is(err, trip.ErrNichtGefunden) {
		return trip.ErrVorhanden
	}
	return err
}

// ProjektUmbenennen ändert den Namen.
func (s *DB) ProjektUmbenennen(ctx context.Context, id int64, name string) error {
	return getroffen(s.db.ExecContext(ctx, "UPDATE projekte SET name = $1 WHERE id = $2", name, id))
}

// ProjektSperren sperrt ein Projekt oder gibt es frei.
func (s *DB) ProjektSperren(ctx context.Context, id int64, gesperrt bool) error {
	return getroffen(s.db.ExecContext(ctx, "UPDATE projekte SET gesperrt = $1 WHERE id = $2", gesperrt, id))
}

// ProjektLoeschen entfernt ein Projekt. Dass keine Reise darauf verweist,
// stellt die Datenbank sicher, auch bei gleichzeitigen Anträgen.
func (s *DB) ProjektLoeschen(ctx context.Context, id int64) error {
	err := getroffen(s.db.ExecContext(ctx, "DELETE FROM projekte WHERE id = $1", id))
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok && pe.Code == "23503" { // foreign_key_violation
		return trip.ErrVerwendet
	}
	return err
}

// projektZu sucht das Projekt zur Bezeichnung auf einer Reise. Die Nummer davor
// ist fest, auch wenn sich der Name geändert hat. Bis zum Ende der Transaktion
// lässt sich das Projekt nicht löschen.
func projektZu(ctx context.Context, tx *sql.Tx, bezeichnung string) (id int64, err error) {
	err = tx.QueryRowContext(ctx, "SELECT id FROM projekte WHERE lower(nummer) = lower(split_part($1, ' ', 1)) FOR KEY SHARE", bezeichnung).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = trip.ErrKeinProjekt
	}
	return id, err
}
