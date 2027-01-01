// Das Programm reikos startet den Webserver.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Noschvie/reikos/internal/anmeldung"
	"github.com/Noschvie/reikos/internal/beispiel"
	"github.com/Noschvie/reikos/internal/postgres"
	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
	"github.com/Noschvie/reikos/internal/web"
)

func main() {
	adresse := flag.String("adresse", cmp.Or(os.Getenv("ADRESSE"), "127.0.0.1:8080"), "Adresse des Webservers (ADRESSE)")
	datenbank := flag.String("datenbank", "", "Adresse der Datenbank, sonst gelten PGHOST, PGUSER, PGPASSWORD und PGDATABASE")
	beispiele := flag.Bool("beispiele", os.Getenv("BEISPIELE") == "ja", "erfundene Reisen bei der ersten Anmeldung anlegen (BEISPIELE=ja)")
	gesund := flag.String("gesund", "", "nur prüfen, ob unter dieser URL ein Server antwortet")
	flag.Parse()

	var err error
	if *gesund != "" {
		err = pruefe(*gesund)
	} else {
		err = starte(*adresse, *datenbank, *beispiele)
	}
	if err != nil {
		slog.Error("Abbruch", "fehler", err)
		os.Exit(1)
	}
}

func pruefe(url string) error {
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get(url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("Antwort %s", r.Status)
	}
	return nil
}

// ldapAusUmgebung liest die Zugangsdaten nur aus der Umgebung, weil
// Parameter in der Prozessliste sichtbar wären.
func ldapAusUmgebung() (anmeldung.LDAP, error) {
	var fehlt []string
	lies := func(name string) string {
		w := os.Getenv(name)
		if w == "" {
			fehlt = append(fehlt, name)
		}
		return w
	}
	l := anmeldung.LDAP{
		URL: lies("LDAP_URL"), DN: lies("LDAP_DN"), Passwort: lies("LDAP_PASSWORT"), Basis: lies("LDAP_BASIS"),
		GruppeReisende: lies("LDAP_GRUPPE_REISENDE"), GruppeAbrechner: lies("LDAP_GRUPPE_ABRECHNER"),
		Filter:  cmp.Or(os.Getenv("LDAP_FILTER"), "(uid=%s)"),
		Kennung: cmp.Or(os.Getenv("LDAP_KENNUNG"), "entryUUID"),
	}
	if len(fehlt) > 0 {
		return l, fmt.Errorf("für die Anmeldung fehlt: %s", strings.Join(fehlt, ", "))
	}
	if !strings.Contains(l.Filter, "%s") {
		return l, errors.New("LDAP_FILTER braucht %s für den Benutzernamen")
	}
	return l, nil
}

func starte(adresse, datenbank string, beispiele bool) error {
	ctx, stopp := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopp()

	verzeichnis, err := ldapAusUmgebung()
	if err != nil {
		return err
	}
	werk, err := regeln.NeuOesterreich(regeln.Methode(cmp.Or(os.Getenv("TAGGELD_METHODE"), string(regeln.Kalendertag))))
	if err != nil {
		return err
	}
	db, err := postgres.Oeffne(ctx, datenbank)
	if err != nil {
		return err
	}
	defer db.Close()

	dienst := reise.NeuerDienst(werk, db)
	s := &web.Server{
		Dienst: dienst, Anmeldung: anmeldung.NeuerDienst(verzeichnis, db), Gesund: db.Ping,
		SichereCookies: os.Getenv("HTTPS") == "ja",
	}
	if beispiele {
		s.NachAnmeldung = func(ctx context.Context, b reise.Benutzer) error {
			if b.Rolle != reise.Reisender {
				return nil
			}
			return beispiel.Fuelle(ctx, dienst, db, b)
		}
		s.Beispielbeleg = func(ctx context.Context, b reise.Benutzer, nr string) (int64, error) {
			return beispiel.Taxi(ctx, dienst, b, nr)
		}
	}

	h := &http.Server{Addr: adresse, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	ende := make(chan error, 1)
	go func() {
		<-ctx.Done()
		frist, ab := context.WithTimeout(context.Background(), 8*time.Second)
		defer ab()
		ende <- h.Shutdown(frist)
	}()
	slog.Info("Reisekosten läuft", "adresse", adresse)
	if err := h.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-ende
}
