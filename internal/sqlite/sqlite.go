// Package sqlite speichert Reisen und Belege in einer einzigen SQLite-Datei.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite" // Treiber ohne CGO

	"github.com/Noschvie/reikos/internal/reise"
)

// schritte sind die Datenbankversionen. Neue Schritte nur hinten anfügen.
var schritte = []string{`
CREATE TABLE reisen (
	id          INTEGER PRIMARY KEY,
	nummer      TEXT NOT NULL UNIQUE,
	stand       TEXT NOT NULL,
	ziel        TEXT NOT NULL,
	projekt     TEXT NOT NULL,
	zweck       TEXT NOT NULL,
	adresse     TEXT NOT NULL,
	von         TEXT NOT NULL,
	bis         TEXT NOT NULL,
	fahrt       TEXT NOT NULL,
	kilometer   INTEGER NOT NULL,
	naechtigung TEXT NOT NULL,
	berechnung  TEXT NOT NULL
) STRICT;
CREATE TABLE belege (
	id     INTEGER PRIMARY KEY AUTOINCREMENT,
	reise  INTEGER NOT NULL REFERENCES reisen(id),
	art    TEXT NOT NULL,
	name   TEXT NOT NULL,
	betrag INTEGER NOT NULL CHECK (betrag > 0),
	steuer INTEGER NOT NULL,
	typ    TEXT NOT NULL,
	datei  BLOB NOT NULL
) STRICT;
CREATE INDEX belege_reise ON belege(reise);
`, `
CREATE TABLE benutzer (
	id       INTEGER PRIMARY KEY,
	anbieter TEXT NOT NULL,
	kennung  TEXT NOT NULL,
	name     TEXT NOT NULL,
	rolle    TEXT NOT NULL,
	UNIQUE (anbieter, kennung)
) STRICT;
CREATE TABLE sitzungen (
	schluessel BLOB PRIMARY KEY, -- SHA-256 des Schlüssels im Cookie
	benutzer   INTEGER NOT NULL REFERENCES benutzer(id),
	ablauf     INTEGER NOT NULL  -- Unix-Sekunden
) STRICT;
CREATE TABLE verlauf (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	reise     INTEGER NOT NULL REFERENCES reisen(id),
	zeit      INTEGER NOT NULL,  -- Unix-Sekunden
	benutzer  INTEGER NOT NULL REFERENCES benutzer(id),
	nach      TEXT NOT NULL,
	bemerkung TEXT NOT NULL
) STRICT;
CREATE INDEX verlauf_reise ON verlauf(reise);
-- Reisen aus der Zeit vor der Anmeldung gehören niemandem. Abrechner sehen sie.
ALTER TABLE reisen ADD COLUMN inhaber INTEGER REFERENCES benutzer(id);
INSERT INTO benutzer (anbieter, kennung, name, rolle) SELECT 'alt', 'alt', 'Ohne Zuordnung', 'reisender' WHERE EXISTS (SELECT 1 FROM reisen);
UPDATE reisen SET inhaber = (SELECT id FROM benutzer WHERE anbieter = 'alt');
CREATE INDEX reisen_inhaber ON reisen(inhaber);
`}

const zeitFormat = "2006-01-02T15:04"

// DB erfüllt reise.Speicher.
type DB struct{ db *sql.DB }

var _ reise.Speicher = (*DB)(nil)

// Oeffne öffnet die Datei, legt sie bei Bedarf an und bringt sie auf den
// aktuellen Stand.
func Oeffne(pfad string) (*DB, error) {
	q := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(1)", "journal_mode(WAL)"}, "_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: url.PathEscape(pfad), RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	s := &DB{db}
	if err := s.aktualisiere(); err != nil {
		db.Close()
		return nil, fmt.Errorf("Datenbank %s: %w", pfad, err)
	}
	return s, nil
}

// Close schließt die Datenbank.
func (s *DB) Close() error { return s.db.Close() }

// Ping prüft, ob die Datenbank antwortet.
func (s *DB) Ping(ctx context.Context) error {
	var n int
	return s.db.QueryRowContext(ctx, "SELECT count(*) FROM reisen WHERE id = 0").Scan(&n)
}

func (s *DB) aktualisiere() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(schritte) {
		return fmt.Errorf("Version %d ist neuer als dieses Programm", v)
	}
	for _, sch := range schritte[v:] {
		if _, err := tx.Exec(sch); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(schritte))); err != nil {
		return err
	}
	return tx.Commit()
}

const spalten = `SELECT r.nummer, r.stand, r.ziel, r.projekt, r.zweck, r.adresse, r.von, r.bis, r.fahrt, r.kilometer, r.naechtigung, r.berechnung, b.id, b.name, b.rolle
	FROM reisen r JOIN benutzer b ON b.id = r.inhaber`

func lies(zeile interface{ Scan(...any) error }) (reise.Reise, error) {
	var r reise.Reise
	var von, bis string
	var ber []byte
	err := zeile.Scan(&r.Nummer, &r.Stand, &r.Ziel, &r.Projekt, &r.Zweck, &r.Adresse, &von, &bis, &r.Antrag.Fahrt, &r.Kilometer, &r.Antrag.Naechtigung, &ber, &r.Inhaber.ID, &r.Inhaber.Name, &r.Inhaber.Rolle)
	if errors.Is(err, sql.ErrNoRows) {
		return r, reise.ErrNichtGefunden
	}
	if err != nil {
		return r, err
	}
	var e1, e2 error
	r.Von, e1 = time.Parse(zeitFormat, von)
	r.Bis, e2 = time.Parse(zeitFormat, bis)
	return r, errors.Join(e1, e2, json.Unmarshal(ber, &r.Berechnung))
}

// Reisen liefert alle Reisen, die zuletzt angelegte zuerst.
func (s *DB) Reisen(ctx context.Context) ([]reise.Reise, error) {
	zeilen, err := s.db.QueryContext(ctx, spalten+" ORDER BY r.id DESC")
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	var liste []reise.Reise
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
func (s *DB) Reise(ctx context.Context, nr string) (reise.Reise, error) {
	r, err := lies(s.db.QueryRowContext(ctx, spalten+" WHERE r.nummer = ?", nr))
	if err != nil {
		return r, err
	}
	b, err := s.belege(ctx, nr)
	if err != nil {
		return r, err
	}
	r.Belege = b[nr]
	r.Verlauf, err = s.verlauf(ctx, nr)
	return r, err
}

func (s *DB) verlauf(ctx context.Context, nr string) ([]reise.Eintrag, error) {
	zeilen, err := s.db.QueryContext(ctx, `SELECT v.zeit, b.name, v.nach, v.bemerkung FROM verlauf v
		JOIN reisen r ON r.id = v.reise JOIN benutzer b ON b.id = v.benutzer WHERE r.nummer = ? ORDER BY v.id`, nr)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	var l []reise.Eintrag
	for zeilen.Next() {
		var e reise.Eintrag
		var zeit int64
		if err := zeilen.Scan(&zeit, &e.Person, &e.Nach, &e.Bemerkung); err != nil {
			return nil, err
		}
		e.Zeit = time.Unix(zeit, 0)
		l = append(l, e)
	}
	return l, zeilen.Err()
}

// belege liest die Belege einer Reise oder, bei leerer Nummer, aller Reisen.
func (s *DB) belege(ctx context.Context, nr string) (map[string][]reise.Beleg, error) {
	zeilen, err := s.db.QueryContext(ctx, `SELECT r.nummer, b.id, b.art, b.name, b.betrag, b.steuer, b.typ
		FROM belege b JOIN reisen r ON r.id = b.reise WHERE ?1 = '' OR r.nummer = ?1 ORDER BY b.id`, nr)
	if err != nil {
		return nil, err
	}
	defer zeilen.Close()
	m := map[string][]reise.Beleg{}
	for zeilen.Next() {
		var n string
		var b reise.Beleg
		if err := zeilen.Scan(&n, &b.ID, &b.Art, &b.Name, &b.Betrag, &b.Steuer, &b.Typ); err != nil {
			return nil, err
		}
		m[n] = append(m[n], b)
	}
	return m, zeilen.Err()
}

// Anlegen speichert eine neue Reise.
func (s *DB) Anlegen(ctx context.Context, r reise.Reise) (string, error) {
	ber, err := json.Marshal(r.Berechnung)
	if err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if r.Nummer == "" {
		vorsatz := fmt.Sprintf("R-%d-", r.Von.Year())
		var letzte int
		err := tx.QueryRowContext(ctx, `SELECT coalesce(max(CAST(substr(nummer, 8) AS INTEGER)), 0) FROM reisen WHERE substr(nummer, 1, 7) = ?`, vorsatz).Scan(&letzte)
		if err != nil {
			return "", err
		}
		r.Nummer = fmt.Sprintf("%s%03d", vorsatz, letzte+1)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO reisen (nummer, stand, ziel, projekt, zweck, adresse, von, bis, fahrt, kilometer, naechtigung, berechnung, inhaber)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, r.Nummer, r.Stand, r.Ziel, r.Projekt, r.Zweck, r.Adresse,
		r.Von.Format(zeitFormat), r.Bis.Format(zeitFormat), r.Antrag.Fahrt, r.Kilometer, r.Antrag.Naechtigung, string(ber), r.Inhaber.ID)
	if err != nil {
		return "", err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return "", err
	}
	if err := vermerke(ctx, tx, id, r.Inhaber.ID, r.Stand, ""); err != nil {
		return "", err
	}
	return r.Nummer, tx.Commit()
}

func vermerke(ctx context.Context, tx *sql.Tx, reiseID, benutzer int64, nach reise.Stand, bemerkung string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO verlauf (reise, zeit, benutzer, nach, bemerkung) VALUES (?,?,?,?,?)",
		reiseID, time.Now().Unix(), benutzer, nach, bemerkung)
	return err
}

// Wechsle ändert den Stand nur, wenn Stand und Verlauf noch so sind wie
// erwartet, und vermerkt den Schritt in derselben Transaktion.
func (s *DB) Wechsle(ctx context.Context, nr string, w reise.Wechsel) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	var stand reise.Stand
	var version int
	err = tx.QueryRowContext(ctx, "SELECT id, stand, (SELECT count(*) FROM verlauf WHERE reise = reisen.id) FROM reisen WHERE nummer = ?", nr).Scan(&id, &stand, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return reise.ErrNichtGefunden
	}
	if err != nil {
		return err
	}
	if stand != w.Von || version != w.Version {
		return reise.ErrStand
	}
	if _, err := tx.ExecContext(ctx, "UPDATE reisen SET stand = ? WHERE id = ?", w.Nach, id); err != nil {
		return err
	}
	if err := vermerke(ctx, tx, id, w.Person, w.Nach, w.Bemerkung); err != nil {
		return err
	}
	return tx.Commit()
}

// geaendert erklärt, warum eine Anweisung keine Zeile getroffen hat.
func (s *DB) geaendert(ctx context.Context, res sql.Result, err error, nr string, erwartet reise.Stand) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	var stand reise.Stand
	err = s.db.QueryRowContext(ctx, "SELECT stand FROM reisen WHERE nummer = ?", nr).Scan(&stand)
	if err == nil && stand != erwartet {
		return reise.ErrStand
	}
	if err == nil || errors.Is(err, sql.ErrNoRows) {
		return reise.ErrNichtGefunden
	}
	return err
}

// BelegAnlegen speichert einen Beleg samt Datei.
func (s *DB) BelegAnlegen(ctx context.Context, nr string, erlaubt reise.Stand, b reise.Beleg, datei []byte) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO belege (reise, art, name, betrag, steuer, typ, datei)
		SELECT id, ?, ?, ?, ?, ?, ? FROM reisen WHERE nummer = ? AND stand = ?`, b.Art, b.Name, b.Betrag, b.Steuer, b.Typ, datei, nr, erlaubt)
	if err := s.geaendert(ctx, res, err, nr, erlaubt); err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// BelegAendern ändert die Angaben zu einem Beleg.
func (s *DB) BelegAendern(ctx context.Context, nr string, erlaubt reise.Stand, b reise.Beleg) error {
	res, err := s.db.ExecContext(ctx, `UPDATE belege SET art = ?, name = ?, betrag = ?, steuer = ?
		WHERE id = ? AND reise = (SELECT id FROM reisen WHERE nummer = ? AND stand = ?)`, b.Art, b.Name, b.Betrag, b.Steuer, b.ID, nr, erlaubt)
	return s.geaendert(ctx, res, err, nr, erlaubt)
}

// BelegLoeschen entfernt einen Beleg.
func (s *DB) BelegLoeschen(ctx context.Context, nr string, erlaubt reise.Stand, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM belege
		WHERE id = ? AND reise = (SELECT id FROM reisen WHERE nummer = ? AND stand = ?)`, id, nr, erlaubt)
	return s.geaendert(ctx, res, err, nr, erlaubt)
}

// BelegDatei liefert Typ und Inhalt eines Belegs dieser Reise.
func (s *DB) BelegDatei(ctx context.Context, nr string, id int64) (typ string, datei []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT b.typ, b.datei FROM belege b JOIN reisen r ON r.id = b.reise
		WHERE r.nummer = ? AND b.id = ?`, nr, id).Scan(&typ, &datei)
	if errors.Is(err, sql.ErrNoRows) {
		err = reise.ErrNichtGefunden
	}
	return typ, datei, err
}
