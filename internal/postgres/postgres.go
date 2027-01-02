// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package postgres speichert Benutzer, Reisen und Belege in PostgreSQL.
package postgres

import (
	"cmp"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // Treiber "pgx"

	"github.com/Noschvie/reikos/internal/trip"
)

// schritte sind die Migrationen in der Reihenfolge ihrer Namen. Neue Dateien
// nur hinten anfügen, ausgelieferte nie ändern.
//
//go:embed migrations/*.sql
var schritte embed.FS

// Schlüssel der Sperren, die nur diese Anwendung verwendet.
const (
	sperreMigration = 0x7265696b01
	sperreNummer    = 0x7265696b02
)

// DB erfüllt trip.Speicher und auth.Speicher.
type DB struct{ db *sql.DB }

var _ trip.Speicher = (*DB)(nil)

// Oeffne verbindet sich und bringt das Schema auf den aktuellen Stand. Was in
// der Adresse fehlt, kommt aus den üblichen Variablen wie PGHOST.
func Oeffne(ctx context.Context, adresse string) (*DB, error) {
	db, err := sql.Open("pgx", adresse)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(time.Hour)
	s := &DB{db}
	if err := s.migriere(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("Datenbank: %w", err)
	}
	return s, nil
}

// Close schließt alle Verbindungen.
func (s *DB) Close() error { return s.db.Close() }

// Ping prüft, ob die Datenbank antwortet.
func (s *DB) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// tx führt f in einer Transaktion aus.
func (s *DB) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// migriere führt fehlende Schritte aus: alle oder keinen. Die Sperre hält
// einen zweiten, gleichzeitig startenden Server so lange auf.
func (s *DB) migriere(ctx context.Context) error {
	dateien, err := fs.Glob(schritte, "migrations/*.sql")
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", sperreMigration); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schritte (nummer integer PRIMARY KEY, zeit timestamptz NOT NULL DEFAULT now())"); err != nil {
			return err
		}
		var fertig int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM schritte").Scan(&fertig); err != nil {
			return err
		}
		if fertig > len(dateien) {
			return fmt.Errorf("Schema %d ist neuer als dieses Programm", fertig)
		}
		for i, name := range dateien[fertig:] {
			b, err := schritte.ReadFile(name)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, string(b)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO schritte (nummer) VALUES ($1)", fertig+i+1); err != nil {
				return err
			}
		}
		return nil
	})
}

const spalten = `SELECT r.nummer, r.stand, r.ziel, r.projekt, r.zweck, r.adresse, r.von, r.bis, r.fahrt, r.kilometer, r.naechtigung, r.berechnung,
	r.land, r.ausreise, r.einreise, r.weitere, coalesce(r.pflichtig_ab::text, ''), r.pflichtig_nacht, b.id, b.name, b.email, b.rolle
	FROM reisen r JOIN benutzer b ON b.id = r.inhaber`

func lies(zeile interface{ Scan(...any) error }) (trip.Reise, error) {
	var r trip.Reise
	var ber, weitere []byte
	var aus, ein sql.NullTime
	err := zeile.Scan(&r.Nummer, &r.Stand, &r.Ziel, &r.Projekt, &r.Zweck, &r.Adresse, &r.Von, &r.Bis, &r.Antrag.Fahrt, &r.Kilometer, &r.Antrag.Naechtigung, &ber,
		&r.Land, &aus, &ein, &weitere, &r.PflichtigAb, &r.PflichtigNacht,
		&r.Inhaber.ID, &r.Inhaber.Name, &r.Inhaber.Email, &r.Inhaber.Rolle)
	if errors.Is(err, sql.ErrNoRows) {
		return r, trip.ErrNichtGefunden
	}
	if err != nil {
		return r, err
	}
	r.Ausreise, r.Einreise = aus.Time, ein.Time
	if err := json.Unmarshal(weitere, &r.Weitere); err != nil {
		return r, err
	}
	return r, json.Unmarshal(ber, &r.Berechnung)
}

// Reisen liefert alle Reisen, die zuletzt angelegte zuerst.
func (s *DB) Reisen(ctx context.Context) ([]trip.Reise, error) {
	zeilen, err := s.db.QueryContext(ctx, spalten+" ORDER BY r.id DESC")
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	var liste []trip.Reise
	for zeilen.Next() {
		r, err := lies(zeilen)
		if err != nil {
			return nil, err
		}
		liste = append(liste, r)
	}
	if err := zeilen.Err(); err != nil {
		return nil, err
	}
	belege, err := s.belege(ctx, "")
	for i := range liste {
		liste[i].Belege = belege[liste[i].Nummer]
	}
	return liste, err
}

// Reise liefert eine Reise samt Belegen und Verlauf.
func (s *DB) Reise(ctx context.Context, nr string) (trip.Reise, error) {
	// Den Verlauf zuerst: Ändert sich danach etwas, ist die Version veraltet
	// und eine Entscheidung auf dieser Grundlage wird abgelehnt.
	v, err := s.verlauf(ctx, nr)
	if err != nil {
		return trip.Reise{}, err
	}
	r, err := lies(s.db.QueryRowContext(ctx, spalten+" WHERE r.nummer = $1", nr))
	if err != nil {
		return r, err
	}
	r.Verlauf = v
	b, err := s.belege(ctx, nr)
	if err != nil {
		return r, err
	}
	r.Belege = b[nr]
	r.Fotos, err = s.fotos(ctx, nr)
	return r, err
}

func (s *DB) verlauf(ctx context.Context, nr string) ([]trip.Eintrag, error) {
	zeilen, err := s.db.QueryContext(ctx, `SELECT v.zeit, b.name, v.nach, v.bemerkung, v.aenderungen FROM verlauf v
		JOIN reisen r ON r.id = v.reise JOIN benutzer b ON b.id = v.benutzer WHERE r.nummer = $1 ORDER BY v.id`, nr)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	var l []trip.Eintrag
	for zeilen.Next() {
		var e trip.Eintrag
		var aenderungen []byte
		if err := zeilen.Scan(&e.Zeit, &e.Person, &e.Nach, &e.Bemerkung, &aenderungen); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(aenderungen, &e.Aenderungen); err != nil {
			return nil, err
		}
		l = append(l, e)
	}
	return l, zeilen.Err()
}

// belege liest die Belege einer Reise oder, bei leerer Nummer, aller Reisen.
func (s *DB) belege(ctx context.Context, nr string) (map[string][]trip.Beleg, error) {
	zeilen, err := s.db.QueryContext(ctx, `SELECT r.nummer, b.id, b.art, b.name, b.betrag, coalesce(b.datum::text, ''), b.ausland, b.positionen, b.fremd, b.abzug, b.typ
		FROM belege b JOIN reisen r ON r.id = b.reise WHERE $1 = '' OR r.nummer = $1 ORDER BY b.id`, nr)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	m := map[string][]trip.Beleg{}
	for zeilen.Next() {
		var n string
		var b trip.Beleg
		var positionen, fremd []byte
		if err := zeilen.Scan(&n, &b.ID, &b.Art, &b.Name, &b.Betrag, &b.Datum, &b.Ausland, &positionen, &fremd, &b.Abzug, &b.Typ); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(positionen, &b.Positionen); err != nil {
			return nil, err
		}
		if fremd != nil {
			if err := json.Unmarshal(fremd, &b.Fremd); err != nil {
				return nil, err
			}
		}
		m[n] = append(m[n], b)
	}
	return m, zeilen.Err()
}

// Anlegen speichert eine neue Reise.
func (s *DB) Anlegen(ctx context.Context, r trip.Reise, melde func(string) []trip.Nachricht) (string, error) {
	ber, err := json.Marshal(r.Berechnung)
	if err != nil {
		return "", err
	}
	weitere, err := json.Marshal(append([]trip.Etappe{}, r.Weitere...)) // nie null
	if err != nil {
		return "", err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		projekt, err := projektZu(ctx, tx, r.Projekt)
		if err != nil {
			return err
		}
		if r.Nummer == "" {
			// Ohne Sperre bekämen gleichzeitige Anträge dieselbe Nummer.
			if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", sperreNummer); err != nil {
				return err
			}
			vorsatz := fmt.Sprintf("R-%d-", r.Von.Year())
			var letzte int
			if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(substr(nummer, 8)::integer), 0) FROM reisen WHERE starts_with(nummer, $1)", vorsatz).Scan(&letzte); err != nil {
				return err
			}
			r.Nummer = fmt.Sprintf("%s%03d", vorsatz, letzte+1)
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO reisen (nummer, inhaber, stand, ziel, projekt, zweck, adresse, von, bis, fahrt, kilometer, naechtigung, berechnung, land, ausreise, einreise, weitere, projekt_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18) RETURNING id`, r.Nummer, r.Inhaber.ID, r.Stand, r.Ziel, r.Projekt, r.Zweck, r.Adresse,
			r.Von, r.Bis, r.Antrag.Fahrt, r.Kilometer, r.Antrag.Naechtigung, string(ber),
			r.Land, zeitOderNull(r.Ausreise), zeitOderNull(r.Einreise), string(weitere), projekt).Scan(&id); err != nil {
			return err
		}
		if melde != nil {
			if err := inDenPostausgang(ctx, tx, melde(r.Nummer)); err != nil {
				return err
			}
		}
		return vermerke(ctx, tx, id, r.Inhaber.ID, r.Stand, "", nil)
	})
	return r.Nummer, err
}

func zeitOderNull(t time.Time) sql.NullTime { return sql.NullTime{Time: t, Valid: !t.IsZero()} }

func vermerke(ctx context.Context, tx *sql.Tx, reiseID, benutzer int64, nach trip.Stand, bemerkung string, aenderungen []trip.Aenderung) error {
	l, err := json.Marshal(append([]trip.Aenderung{}, aenderungen...)) // nie null
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO verlauf (reise, benutzer, nach, bemerkung, aenderungen) VALUES ($1,$2,$3,$4,$5)", reiseID, benutzer, nach, bemerkung, string(l))
	return err
}

// gesperrt führt f aus, wenn die Reise im erwarteten Stand ist. Die Zeile
// bleibt bis zum Ende gesperrt, damit niemand dazwischen den Stand wechselt.
func (s *DB) gesperrt(ctx context.Context, nr string, erwartet trip.Stand, f func(tx *sql.Tx, id int64) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var id int64
		var stand trip.Stand
		err := tx.QueryRowContext(ctx, "SELECT id, stand FROM reisen WHERE nummer = $1 FOR UPDATE", nr).Scan(&id, &stand)
		if errors.Is(err, sql.ErrNoRows) {
			return trip.ErrNichtGefunden
		}
		if err != nil {
			return err
		}
		if stand != erwartet {
			return trip.ErrStand
		}
		return f(tx, id)
	})
}

// unveraendert führt f aus, wenn auch der Verlauf noch so lang ist wie erwartet.
func (s *DB) unveraendert(ctx context.Context, nr string, erwartet trip.Stand, version int, f func(tx *sql.Tx, id int64) error) error {
	return s.gesperrt(ctx, nr, erwartet, func(tx *sql.Tx, id int64) error {
		var ist int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM verlauf WHERE reise = $1", id).Scan(&ist); err != nil {
			return err
		}
		if ist != version {
			return trip.ErrStand
		}
		return f(tx, id)
	})
}

// Wechsle ändert den Stand nur, wenn Stand und Verlauf noch so sind wie
// erwartet, und vermerkt den Schritt.
func (s *DB) Wechsle(ctx context.Context, nr string, w trip.Wechsel) error {
	return s.unveraendert(ctx, nr, w.Von, w.Version, func(tx *sql.Tx, id int64) error {
		var belege, fotos bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT FROM belege WHERE reise = $1), EXISTS (SELECT FROM fotos WHERE reise = $1)", id).Scan(&belege, &fotos); err != nil {
			return err
		}
		if w.OhneBelege && belege || w.OhneFotos && fotos {
			return trip.ErrStand
		}
		if _, err := tx.ExecContext(ctx, "UPDATE reisen SET stand = $1 WHERE id = $2", w.Nach, id); err != nil {
			return err
		}
		if err := inDenPostausgang(ctx, tx, w.Nachrichten); err != nil {
			return err
		}
		return vermerke(ctx, tx, id, w.Person, w.Nach, w.Bemerkung, w.Aenderungen)
	})
}

// SteuerSpeichern hält steuerliche Angaben des Abrechners fest.
func (s *DB) SteuerSpeichern(ctx context.Context, nr string, erlaubt trip.Stand, a trip.Steuerangaben) error {
	return s.unveraendert(ctx, nr, erlaubt, a.Version, func(tx *sql.Tx, id int64) error {
		if _, err := tx.ExecContext(ctx, "UPDATE reisen SET pflichtig_ab = nullif($1, '')::date, pflichtig_nacht = $2 WHERE id = $3", a.PflichtigAb, a.PflichtigNacht, id); err != nil {
			return err
		}
		for beleg, abzug := range a.Abzug {
			if err := getroffen(tx.ExecContext(ctx, "UPDATE belege SET abzug = $1 WHERE id = $2 AND reise = $3", abzug, beleg, id)); err != nil {
				return err
			}
		}
		return vermerke(ctx, tx, id, a.Person, erlaubt, a.Vermerk, nil)
	})
}

// geaendert führt f aus, wenn Stand und Verlauf noch so sind wie erwartet, und
// hält danach die Änderungen im Verlauf fest.
func (s *DB) geaendert(ctx context.Context, nr string, v *trip.Vermerk, f func(tx *sql.Tx, id int64) error) error {
	return s.unveraendert(ctx, nr, v.Stand, v.Version, func(tx *sql.Tx, id int64) error {
		if err := f(tx, id); err != nil || len(v.Aenderungen) == 0 && v.Nach == "" {
			return err
		}
		if err := vermerke(ctx, tx, id, v.Person, cmp.Or(v.Nach, v.Stand), "", v.Aenderungen); err != nil {
			return err
		}
		return inDenPostausgang(ctx, tx, v.Nachrichten)
	})
}

// ReiseAendern speichert geänderte Angaben samt neuer Berechnung.
func (s *DB) ReiseAendern(ctx context.Context, r trip.Reise, v trip.Vermerk) error {
	ber, err := json.Marshal(r.Berechnung)
	if err != nil {
		return err
	}
	weitere, err := json.Marshal(append([]trip.Etappe{}, r.Weitere...)) // nie null
	if err != nil {
		return err
	}
	return s.geaendert(ctx, r.Nummer, &v, func(tx *sql.Tx, id int64) error {
		projekt, err := projektZu(ctx, tx, r.Projekt)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE reisen SET von = $1, bis = $2, ausreise = $3, einreise = $4, weitere = $5, fahrt = $6, kilometer = $7,
			naechtigung = $8, berechnung = $9, pflichtig_ab = nullif($10, '')::date, pflichtig_nacht = $11,
			ziel = $12, land = $13, projekt = $14, zweck = $15, adresse = $16, stand = $17, projekt_id = $18 WHERE id = $19`,
			r.Von, r.Bis, zeitOderNull(r.Ausreise), zeitOderNull(r.Einreise), string(weitere), r.Antrag.Fahrt, r.Kilometer,
			r.Antrag.Naechtigung, string(ber), r.PflichtigAb, r.PflichtigNacht,
			r.Ziel, r.Land, r.Projekt, r.Zweck, r.Adresse, cmp.Or(v.Nach, v.Stand), projekt, id)
		return err
	})
}

// fremdOderNull liefert die Angaben zur fremden Währung als JSON.
func fremdOderNull(f *trip.Fremdbetrag) (sql.NullString, error) {
	if f == nil {
		return sql.NullString{}, nil
	}
	b, err := json.Marshal(f)
	return sql.NullString{String: string(b), Valid: true}, err
}

// BelegAnlegen speichert einen Beleg samt Datei.
func (s *DB) BelegAnlegen(ctx context.Context, nr string, v trip.Vermerk, b trip.Beleg, datei []byte) (int64, error) {
	return s.belegAnlegen(ctx, nr, v, b, func(*sql.Tx, int64) (string, []byte, error) { return b.Typ, datei, nil })
}

// belegAnlegen holt Typ und Datei in derselben Transaktion, in der es den
// Beleg speichert.
func (s *DB) belegAnlegen(ctx context.Context, nr string, v trip.Vermerk, b trip.Beleg, hole func(tx *sql.Tx, reise int64) (string, []byte, error)) (int64, error) {
	positionen, err := json.Marshal(b.Positionen)
	if err != nil {
		return 0, err
	}
	fremd, err := fremdOderNull(b.Fremd)
	if err != nil {
		return 0, err
	}
	var neu int64
	err = s.geaendert(ctx, nr, &v, func(tx *sql.Tx, id int64) error {
		typ, datei, err := hole(tx, id)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "INSERT INTO belege (reise, art, name, betrag, datum, ausland, positionen, fremd, typ, datei) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id",
			id, b.Art, b.Name, b.Betrag, b.Datum, b.Ausland, string(positionen), fremd, typ, datei).Scan(&neu)
		for i := range v.Aenderungen {
			v.Aenderungen[i].Beleg = neu
		}
		return err
	})
	return neu, err
}

// BelegAendern ändert die Angaben zu einem Beleg.
func (s *DB) BelegAendern(ctx context.Context, nr string, v trip.Vermerk, b trip.Beleg) error {
	positionen, err := json.Marshal(b.Positionen)
	if err != nil {
		return err
	}
	fremd, err := fremdOderNull(b.Fremd)
	if err != nil {
		return err
	}
	return s.geaendert(ctx, nr, &v, func(tx *sql.Tx, id int64) error {
		return getroffen(tx.ExecContext(ctx, `UPDATE belege SET art = $1, name = $2, betrag = $3, datum = $4, ausland = $5, positionen = $6, fremd = $9,
			abzug = CASE WHEN art = $1 AND ausland = $5 THEN abzug END WHERE id = $7 AND reise = $8`,
			b.Art, b.Name, b.Betrag, b.Datum, b.Ausland, string(positionen), b.ID, id, fremd))
	})
}

// BelegLoeschen entfernt einen Beleg.
func (s *DB) BelegLoeschen(ctx context.Context, nr string, v trip.Vermerk, beleg int64) error {
	return s.geaendert(ctx, nr, &v, func(tx *sql.Tx, id int64) error {
		return getroffen(tx.ExecContext(ctx, "DELETE FROM belege WHERE id = $1 AND reise = $2", beleg, id))
	})
}

func getroffen(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return trip.ErrNichtGefunden
}

// BelegDatei liefert Typ und Inhalt eines Belegs dieser Reise.
func (s *DB) BelegDatei(ctx context.Context, nr string, id int64) (typ string, datei []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT b.typ, b.datei FROM belege b JOIN reisen r ON r.id = b.reise
		WHERE r.nummer = $1 AND b.id = $2`, nr, id).Scan(&typ, &datei)
	if errors.Is(err, sql.ErrNoRows) {
		err = trip.ErrNichtGefunden
	}
	return typ, datei, err
}
