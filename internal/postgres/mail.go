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

// maxVersuche: Nach rund drei Tagen ohne Erfolg bleibt eine E-Mail liegen.
const maxVersuche = 20

// Abrechner liefert alle mit dieser Rolle und E-Mail-Adresse, die sich in den
// letzten 90 Tagen angemeldet haben. Wer die Gruppe im Verzeichnis verliert und
// nicht mehr hineinkommt, bekommt so auch keine E-Mails mehr.
func (s *DB) Abrechner(ctx context.Context) ([]trip.Benutzer, error) {
	zeilen, err := s.db.QueryContext(ctx, `SELECT id, name, email, rolle FROM benutzer
		WHERE rolle = $1 AND email <> '' AND angemeldet > now() - interval '90 days' ORDER BY id`, trip.Abrechner)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	var l []trip.Benutzer
	for zeilen.Next() {
		var b trip.Benutzer
		if err := zeilen.Scan(&b.ID, &b.Name, &b.Email, &b.Rolle); err != nil {
			return nil, err
		}
		l = append(l, b)
	}
	return l, zeilen.Err()
}

// inDenPostausgang gehört in die Transaktion des Schritts, den die E-Mails
// melden: Scheitert er, geht auch nichts hinaus.
func inDenPostausgang(ctx context.Context, tx *sql.Tx, l []trip.Nachricht) error {
	for _, n := range l {
		if _, err := tx.ExecContext(ctx, "INSERT INTO emails (an, betreff, inhalt) VALUES ($1,$2,$3)", n.An, n.Betreff, n.Text); err != nil {
			return err
		}
	}
	return nil
}

// VersendeNaechste gibt die nächste fällige E-Mail an sende weiter und löscht
// sie nach Erfolg. Sonst folgt ein weiterer Versuch mit wachsendem Abstand,
// außer der Fehler ist endgültig. fertig heißt: Es ist keine mehr fällig.
// Mehrere Server stören einander nicht.
func (s *DB) VersendeNaechste(ctx context.Context, sende func(trip.Nachricht) (endgueltig bool, err error)) (fertig bool, versand error, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var id int64
		var versuche int
		var n trip.Nachricht
		err := tx.QueryRowContext(ctx, `SELECT id, an, betreff, inhalt, versuche FROM emails
			WHERE naechster <= now() ORDER BY naechster, id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &n.An, &n.Betreff, &n.Text, &versuche)
		if errors.Is(err, sql.ErrNoRows) {
			fertig = true
			return nil
		}
		if err != nil {
			return err
		}
		var endgueltig bool
		if endgueltig, versand = sende(n); versand == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM emails WHERE id = $1", id)
			return err
		}
		versuche++
		naechster := sql.NullTime{Valid: !endgueltig && versuche < maxVersuche,
			Time: time.Now().Add(min(time.Minute<<(versuche-1), 6*time.Hour))}
		_, err = tx.ExecContext(ctx, "UPDATE emails SET versuche = $1, naechster = $2, fehler = $3 WHERE id = $4", versuche, naechster, versand.Error(), id)
		return err
	})
	return fertig, versand, err
}
