package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Noschvie/reikos/internal/anmeldung"
	"github.com/Noschvie/reikos/internal/reise"
)

var _ anmeldung.Speicher = (*DB)(nil)

// BenutzerSpeichern findet die Person allein über Anbieter und Kennung.
func (s *DB) BenutzerSpeichern(ctx context.Context, p anmeldung.Person) (reise.Benutzer, error) {
	b := reise.Benutzer{Name: p.Name, Rolle: p.Rolle}
	err := s.db.QueryRowContext(ctx, `INSERT INTO benutzer (anbieter, kennung, name, rolle) VALUES (?,?,?,?)
		ON CONFLICT (anbieter, kennung) DO UPDATE SET name = excluded.name, rolle = excluded.rolle RETURNING id`,
		p.Anbieter, p.Kennung, p.Name, p.Rolle).Scan(&b.ID)
	return b, err
}

// SitzungAnlegen speichert eine Sitzung und räumt abgelaufene weg.
func (s *DB) SitzungAnlegen(ctx context.Context, schluessel [32]byte, benutzer int64, jetzt, ablauf time.Time) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sitzungen WHERE ablauf <= ?", jetzt.Unix()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO sitzungen (schluessel, benutzer, ablauf) VALUES (?,?,?)", schluessel[:], benutzer, ablauf.Unix())
	return err
}

// Sitzung liefert die Person zu einer gültigen Sitzung.
func (s *DB) Sitzung(ctx context.Context, schluessel [32]byte, jetzt time.Time) (reise.Benutzer, error) {
	var b reise.Benutzer
	err := s.db.QueryRowContext(ctx, `SELECT b.id, b.name, b.rolle FROM sitzungen s JOIN benutzer b ON b.id = s.benutzer
		WHERE s.schluessel = ? AND s.ablauf > ?`, schluessel[:], jetzt.Unix()).Scan(&b.ID, &b.Name, &b.Rolle)
	if errors.Is(err, sql.ErrNoRows) {
		err = anmeldung.ErrKeineSitzung
	}
	return b, err
}

// SitzungLoeschen beendet eine Sitzung.
func (s *DB) SitzungLoeschen(ctx context.Context, schluessel [32]byte) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sitzungen WHERE schluessel = ?", schluessel[:])
	return err
}
