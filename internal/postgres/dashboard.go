// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package postgres

import (
	"context"

	"github.com/Noschvie/reikos/internal/trip"
)

// Beginne sucht je Reise den letzten Wechsel des Stands. Einträge ohne
// Wechsel, etwa steuerliche Angaben, zählen nicht.
func (s *DB) Beginne(ctx context.Context) (map[string]trip.Beginn, error) {
	zeilen, err := s.db.QueryContext(ctx, `SELECT DISTINCT ON (r.id) r.nummer, v.zeit, v.nach = $1 AND v.vorher IS NOT DISTINCT FROM $2
		FROM (SELECT id, reise, zeit, nach, lag(nach) OVER (PARTITION BY reise ORDER BY id) AS vorher FROM verlauf) v
		JOIN reisen r ON r.id = v.reise
		WHERE v.nach IS DISTINCT FROM v.vorher
		ORDER BY r.id, v.id DESC`, trip.Genehmigt, trip.Eingereicht)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	m := map[string]trip.Beginn{}
	for zeilen.Next() {
		var nr string
		var b trip.Beginn
		if err := zeilen.Scan(&nr, &b.Seit, &b.Zurueckgegeben); err != nil {
			return nil, err
		}
		m[nr] = b
	}
	return m, zeilen.Err()
}
