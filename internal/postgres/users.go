// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/trip"
)

var _ auth.Speicher = (*DB)(nil)

// BenutzerSpeichern findet die Person allein über Anbieter und Kennung.
func (s *DB) BenutzerSpeichern(ctx context.Context, p auth.Person) (trip.Benutzer, error) {
	b := trip.Benutzer{Name: p.Name, Email: p.Email, Rolle: p.Rolle}
	err := s.db.QueryRowContext(ctx, `INSERT INTO benutzer (anbieter, kennung, name, rolle, email) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (anbieter, kennung) DO UPDATE SET name = excluded.name, rolle = excluded.rolle,
			email = excluded.email, angemeldet = now() RETURNING id`,
		p.Anbieter, p.Kennung, p.Name, p.Rolle, p.Email).Scan(&b.ID)
	return b, err
}

// SitzungAnlegen speichert eine Sitzung und räumt abgelaufene weg.
func (s *DB) SitzungAnlegen(ctx context.Context, schluessel [32]byte, benutzer int64, jetzt, ablauf time.Time) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sitzungen WHERE ablauf <= $1", jetzt); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO sitzungen (schluessel, benutzer, ablauf) VALUES ($1,$2,$3)", schluessel[:], benutzer, ablauf)
	return err
}

// Sitzung liefert die Person zu einer gültigen Sitzung.
func (s *DB) Sitzung(ctx context.Context, schluessel [32]byte, jetzt time.Time) (trip.Benutzer, error) {
	var b trip.Benutzer
	err := s.db.QueryRowContext(ctx, `SELECT b.id, b.name, b.email, b.rolle FROM sitzungen s JOIN benutzer b ON b.id = s.benutzer
		WHERE s.schluessel = $1 AND s.ablauf > $2`, schluessel[:], jetzt).Scan(&b.ID, &b.Name, &b.Email, &b.Rolle)
	if errors.Is(err, sql.ErrNoRows) {
		err = auth.ErrKeineSitzung
	}
	return b, err
}

// SitzungLoeschen beendet eine Sitzung.
func (s *DB) SitzungLoeschen(ctx context.Context, schluessel [32]byte) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sitzungen WHERE schluessel = $1", schluessel[:])
	return err
}
