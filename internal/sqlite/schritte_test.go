package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Noschvie/reikos/internal/reise"
)

// Eine Datenbank der ersten Version (ohne Benutzer) muss sich öffnen lassen.
func TestVonVersion1(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), "alt.db")
	alt, err := sql.Open("sqlite", pfad)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{schritte[0], `INSERT INTO reisen VALUES (1, 'R-2026-001', 'beantragt', 'Graz', 'p', 'z', '', '2026-12-01T08:00', '2026-12-01T18:00', 'bahn', 0, 'hotel', '{"Taggeld": 2500}')`, "PRAGMA user_version = 1"} {
		if _, err := alt.Exec(a); err != nil {
			t.Fatal(err)
		}
	}
	alt.Close()
	for range 2 { // das zweite Öffnen darf nichts mehr ändern
		db, err := Oeffne(pfad)
		if err != nil {
			t.Fatal(err)
		}
		r, err := db.Reise(context.Background(), "R-2026-001")
		if err != nil || r.Inhaber.Name != "Ohne Zuordnung" || r.Inhaber.Rolle != reise.Reisender || r.Berechnung.Taggeld != 2500 {
			t.Errorf("%+v %v", r, err)
		}
		db.Close()
	}
}
