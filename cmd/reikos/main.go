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
	"syscall"
	"time"

	"github.com/Noschvie/reikos/internal/beispiel"
	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
	"github.com/Noschvie/reikos/internal/sqlite"
	"github.com/Noschvie/reikos/internal/web"
)

func main() {
	adresse := flag.String("adresse", cmp.Or(os.Getenv("ADRESSE"), "127.0.0.1:8080"), "Adresse des Webservers (ADRESSE)")
	datenbank := flag.String("datenbank", cmp.Or(os.Getenv("DATENBANK"), "reikos.db"), "Datenbankdatei (DATENBANK)")
	beispiele := flag.Bool("beispiele", os.Getenv("BEISPIELE") == "ja", "erfundene Beispielreisen anlegen (BEISPIELE=ja)")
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

func starte(adresse, datenbank string, beispiele bool) error {
	ctx, stopp := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopp()

	werk, err := regeln.NeuOesterreich()
	if err != nil {
		return err
	}
	db, err := sqlite.Oeffne(datenbank)
	if err != nil {
		return err
	}
	defer db.Close()

	dienst := reise.NeuerDienst(werk, db)
	s := &web.Server{Dienst: dienst, Gesund: db.Ping}
	if beispiele {
		if err := beispiel.Fuelle(ctx, dienst, db); err != nil {
			return fmt.Errorf("Beispieldaten: %w", err)
		}
		s.Beispielbeleg = func(ctx context.Context, nr string) (int64, error) { return beispiel.Taxi(ctx, dienst, nr) }
	}

	h := &http.Server{Addr: adresse, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	ende := make(chan error, 1)
	go func() {
		<-ctx.Done()
		frist, ab := context.WithTimeout(context.Background(), 8*time.Second)
		defer ab()
		ende <- h.Shutdown(frist)
	}()
	slog.Info("Reisekosten läuft", "adresse", adresse, "datenbank", datenbank)
	if err := h.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-ende
}
