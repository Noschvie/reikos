package anmeldung_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Noschvie/reikos/internal/anmeldung"
	"github.com/Noschvie/reikos/internal/reise"
	"github.com/Noschvie/reikos/internal/sqlite"
)

type pruefer map[string]anmeldung.Person

func (p pruefer) Pruefe(_ context.Context, name, passwort string) (anmeldung.Person, error) {
	if person, ok := p[name]; ok && passwort == "richtig" {
		return person, nil
	}
	return anmeldung.Person{}, anmeldung.ErrFalsch
}

func rene() anmeldung.Person {
	return anmeldung.Person{Anbieter: "ldap", Kennung: "uuid-1", Name: "Rene Reisender", Rolle: reise.Reisender}
}

func dienst(t *testing.T, p anmeldung.Pruefer) *anmeldung.Dienst {
	t.Helper()
	db, err := sqlite.Oeffne(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return anmeldung.NeuerDienst(p, db)
}

func TestKennungEntscheidetNichtDerName(t *testing.T) {
	ctx := context.Background()
	p := pruefer{"rene": rene()}
	d := dienst(t, p)
	s1, b1, err := d.Anmelden(ctx, "rene", "richtig")
	if err != nil {
		t.Fatal(err)
	}
	// Dieselbe Kennung mit neuem Namen und neuer Rolle bleibt dasselbe Konto.
	p["rene"] = anmeldung.Person{Anbieter: "ldap", Kennung: "uuid-1", Name: "Rene Neuer", Rolle: reise.Abrechner}
	s2, b2, err := d.Anmelden(ctx, "rene", "richtig")
	if err != nil || b2.ID != b1.ID || s1 == s2 {
		t.Errorf("umbenannt: %+v %+v %v", b1, b2, err)
	}
	if b, err := d.Benutzer(ctx, s1); err != nil || b.Rolle != reise.Abrechner || b.Name != "Rene Neuer" {
		t.Errorf("ältere Sitzung: %+v %v", b, err)
	}
	// Derselbe Benutzername mit anderer Kennung ist jemand anderer.
	for _, neu := range []anmeldung.Person{
		{Anbieter: "ldap", Kennung: "uuid-2", Name: "Rene Reisender", Rolle: reise.Reisender},
		{Anbieter: "oidc", Kennung: "uuid-1", Name: "Rene Reisender", Rolle: reise.Reisender},
	} {
		p["rene"] = neu
		if _, b, err := d.Anmelden(ctx, "rene", "richtig"); err != nil || b.ID == b1.ID {
			t.Errorf("%+v bekam das Konto %d: %v", neu, b.ID, err)
		}
	}
}

func TestAbgelehnt(t *testing.T) {
	ctx := context.Background()
	d := dienst(t, pruefer{"rene": rene(), "ohne": {Anbieter: "ldap", Name: "Ohne Kennung", Rolle: reise.Reisender}, "rolle": {Anbieter: "ldap", Kennung: "x", Rolle: "chef"}})
	for _, f := range [][2]string{{"rene", "falsch"}, {"rene", ""}, {"", "richtig"}, {"unbekannt", "richtig"}} {
		if _, _, err := d.Anmelden(ctx, f[0], f[1]); !errors.Is(err, anmeldung.ErrFalsch) {
			t.Errorf("%q: %v", f, err)
		}
	}
	for _, n := range []string{"ohne", "rolle"} {
		if _, _, err := d.Anmelden(ctx, n, "richtig"); err == nil {
			t.Errorf("%s angenommen", n)
		}
	}
}

func TestSitzungLaeuftAb(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Oeffne(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	b, err := db.BenutzerSpeichern(ctx, rene())
	if err != nil {
		t.Fatal(err)
	}
	jetzt := time.Now()
	if err := db.SitzungAnlegen(ctx, [32]byte{1}, b.ID, jetzt, jetzt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Sitzung(ctx, [32]byte{1}, jetzt.Add(59*time.Minute)); err != nil || got.ID != b.ID {
		t.Errorf("vor Ablauf: %+v %v", got, err)
	}
	if _, err := db.Sitzung(ctx, [32]byte{1}, jetzt.Add(time.Hour)); !errors.Is(err, anmeldung.ErrKeineSitzung) {
		t.Errorf("nach Ablauf: %v", err)
	}
}

// nichts ist ein Speicher, der nichts behält.
type nichts struct{ anmeldung.Speicher }

func (nichts) BenutzerSpeichern(context.Context, anmeldung.Person) (reise.Benutzer, error) {
	return reise.Benutzer{ID: 1}, nil
}
func (nichts) SitzungAnlegen(context.Context, [32]byte, int64, time.Time, time.Time) error {
	return nil
}

func TestZuVieleVersuche(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		d := anmeldung.NeuerDienst(pruefer{"rene": rene(), "anna": rene()}, nichts{})
		for range 10 {
			if _, _, err := d.Anmelden(ctx, "rene", "falsch"); !errors.Is(err, anmeldung.ErrFalsch) {
				t.Fatal(err)
			}
		}
		if _, _, err := d.Anmelden(ctx, " RENE ", "richtig"); !errors.Is(err, anmeldung.ErrGesperrt) {
			t.Errorf("nach zehn Fehlversuchen: %v", err)
		}
		if _, _, err := d.Anmelden(ctx, "anna", "richtig"); err != nil {
			t.Errorf("andere Person: %v", err)
		}
		time.Sleep(5 * time.Minute)
		if _, _, err := d.Anmelden(ctx, "rene", "richtig"); err != nil {
			t.Errorf("nach der Sperre: %v", err)
		}
	})
}

// TestLDAP läuft gegen das Verzeichnis aus compose.yml, siehe
// .github/workflows/tests.yml.
func TestLDAP(t *testing.T) {
	adresse, passwort := os.Getenv("TEST_LDAP_URL"), os.Getenv("TEST_PASSWORD")
	if adresse == "" {
		t.Skip("TEST_LDAP_URL ist nicht gesetzt")
	}
	const basis = "dc=example,dc=com"
	l := anmeldung.LDAP{URL: adresse, DN: "uid=admin,ou=people," + basis, Passwort: passwort, Basis: "ou=people," + basis, Filter: "(uid=%s)", Kennung: "entryUUID",
		GruppeReisende: "cn=reikos-reisende,ou=groups," + basis, GruppeAbrechner: "CN=reikos-abrechner,OU=groups," + basis}
	ctx := context.Background()
	kennungen := map[string]bool{}
	for name, soll := range map[string]anmeldung.Person{"reisender": {Name: "Rene Reisender", Rolle: reise.Reisender}, "abrechner": {Name: "Anna Abrechner", Rolle: reise.Abrechner}} {
		p, err := l.Pruefe(ctx, name, passwort)
		if err != nil || p.Name != soll.Name || p.Rolle != soll.Rolle || p.Kennung == "" || p.Kennung == name {
			t.Errorf("%s: %+v %v", name, p, err)
		}
		kennungen[p.Kennung] = true
	}
	if len(kennungen) != 2 {
		t.Errorf("Kennungen %v", kennungen)
	}
	for _, f := range []struct {
		name, passwort string
		soll           error
	}{
		{"reisender", "falsch", anmeldung.ErrFalsch}, {"reisender", "", anmeldung.ErrFalsch}, {"niemand", passwort, anmeldung.ErrFalsch},
		{"*", passwort, anmeldung.ErrFalsch}, {"reisender)(uid=*", passwort, anmeldung.ErrFalsch}, {"admin", passwort, anmeldung.ErrKeinZugang},
	} {
		if _, err := l.Pruefe(ctx, f.name, f.passwort); !errors.Is(err, f.soll) {
			t.Errorf("%q: %v, erwartet %v", f.name, err, f.soll)
		}
	}
	l.Passwort = "falsch"
	if _, err := l.Pruefe(ctx, "reisender", passwort); err == nil || errors.Is(err, anmeldung.ErrFalsch) {
		t.Errorf("falsches Dienstkonto: %v", err)
	}
}
