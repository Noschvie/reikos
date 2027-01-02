// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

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
	netmail "net/mail"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Noschvie/reikos/internal/auth"
	"github.com/Noschvie/reikos/internal/mail"
	"github.com/Noschvie/reikos/internal/pdf"
	"github.com/Noschvie/reikos/internal/postgres"
	"github.com/Noschvie/reikos/internal/rates"
	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/sample"
	"github.com/Noschvie/reikos/internal/trip"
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
func ldapAusUmgebung() (auth.LDAP, error) {
	var fehlt []string
	lies := func(name string) string {
		w := os.Getenv(name)
		if w == "" {
			fehlt = append(fehlt, name)
		}
		return w
	}
	l := auth.LDAP{
		URL: lies("LDAP_URL"), DN: lies("LDAP_DN"), Passwort: lies("LDAP_PASSWORT"), Basis: lies("LDAP_BASIS"),
		GruppeReisende: lies("LDAP_GRUPPE_REISENDE"), GruppeAbrechner: lies("LDAP_GRUPPE_ABRECHNER"),
		Filter:  cmp.Or(os.Getenv("LDAP_FILTER"), "(uid=%s)"),
		Email:   cmp.Or(os.Getenv("LDAP_EMAIL"), "mail"),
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

// zahlungAusUmgebung liest, was der Dienstgeber abweichend von den
// steuerfreien Sätzen zahlt. Unlesbare Werte verhindern den Start, damit
// niemand unbemerkt mit falschen Beträgen rechnet.
func zahlungAusUmgebung() (z rules.Zahlung, err error) {
	betrag := func(name string) (c rules.Cent) {
		if w := os.Getenv(name); w != "" && err == nil {
			if c, err = rules.LiesBetrag(w); err != nil {
				err = fmt.Errorf("%s: %q ist kein Betrag wie 35,00", name, w)
			}
		}
		return c
	}
	schalter := func(name string, vorgabe bool) bool {
		switch w := os.Getenv(name); w {
		case "":
			return vorgabe
		case "ja", "nein":
			return w == "ja"
		default:
			err = cmp.Or(err, fmt.Errorf("%s: möglich sind ja und nein, nicht %q", name, w))
			return vorgabe
		}
	}
	z = rules.Zahlung{
		TagInland: betrag("ZAHLUNG_TAGGELD"), NachtInland: betrag("ZAHLUNG_NAECHTIGUNG"),
		EssenUngekuerzt: !schalter("ZAHLUNG_ESSEN_KUERZEN", true), Vorsteuer: schalter("VORSTEUER_TAGGELD", false),
	}
	if w := os.Getenv("ZAHLUNG_AUSLAND_PROZENT"); w != "" && err == nil {
		if z.AuslandProzent, err = strconv.Atoi(w); err != nil {
			err = fmt.Errorf("ZAHLUNG_AUSLAND_PROZENT: %q ist keine ganze Zahl", w)
		}
	}
	return z, err
}

// mailAusUmgebung liest den Zugang zum SMTP-Server und die Empfänger. Ohne
// SMTP_HOST verschickt reikos nichts, dann ist an falsch.
func mailAusUmgebung() (s mail.Server, m trip.Meldungen, an bool, err error) {
	if s.Host = os.Getenv("SMTP_HOST"); s.Host == "" {
		return s, m, false, nil
	}
	adresse := func(name string, pflicht bool) (a netmail.Address) {
		w := os.Getenv(name)
		if w == "" && !pflicht || err != nil {
			return a
		}
		p, e := netmail.ParseAddress(w)
		if e != nil {
			err = fmt.Errorf("%s: %q ist keine E-Mail-Adresse", name, w)
			return a
		}
		return *p
	}
	s.Absender = adresse("SMTP_ABSENDER", true)
	m.Abrechnung, m.A1 = adresse("EMAIL_ABRECHNUNG", false).Address, adresse("EMAIL_A1", false).Address
	if err != nil {
		return s, m, false, err
	}
	s.Verschluesselung = mail.Verschluesselung(cmp.Or(os.Getenv("SMTP_TLS"), string(mail.StartTLS)))
	port, ok := map[mail.Verschluesselung]int{mail.StartTLS: 587, mail.TLS: 465, mail.Keine: 25}[s.Verschluesselung]
	if !ok {
		return s, m, false, fmt.Errorf("SMTP_TLS: möglich sind starttls, tls und nein, nicht %q", s.Verschluesselung)
	}
	s.Port = port
	if w := os.Getenv("SMTP_PORT"); w != "" {
		if s.Port, err = strconv.Atoi(w); err != nil || s.Port < 1 || s.Port > 65535 {
			return s, m, false, fmt.Errorf("SMTP_PORT: %q ist kein Port", w)
		}
	}
	s.Benutzer, s.Passwort = os.Getenv("SMTP_BENUTZER"), os.Getenv("SMTP_PASSWORT")
	if s.Benutzer != "" && s.Verschluesselung == mail.Keine {
		return s, m, false, errors.New("SMTP_BENUTZER braucht SMTP_TLS, sonst ginge das Passwort unverschlüsselt übers Netz")
	}
	if m.Adresse, err = basisAusUmgebung(); err != nil {
		return s, m, false, err
	}
	return s, m, true, nil
}

// basisAusUmgebung liest, unter welcher Adresse Browser reikos erreichen, für
// Links in E-Mails und im QR-Code. Leer heißt: nicht bekannt.
func basisAusUmgebung() (string, error) {
	w := strings.TrimSuffix(os.Getenv("BASIS_URL"), "/")
	if w == "" {
		return "", nil
	}
	if u, err := url.Parse(w); err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("BASIS_URL: %q ist keine Adresse wie https://reisen.example.com", w)
	}
	return w, nil
}

// kurseAusUmgebung liest die Adresse für Wechselkurse. Ist KURSE_URL leer
// gesetzt, fragt reikos nichts ab und die Kurse werden von Hand eingetragen.
func kurseAusUmgebung() (string, error) {
	w, gesetzt := os.LookupEnv("KURSE_URL")
	if !gesetzt {
		return rates.Vorgabe, nil
	}
	if w == "" {
		return "", nil
	}
	if u, err := url.Parse(w); err != nil || u.Host == "" || u.RawQuery != "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("KURSE_URL: %q ist keine Adresse wie %s", w, rates.Vorgabe)
	}
	return w, nil
}

// aufbewahrungAusUmgebung liest, nach wie vielen Jahren Reisen gelöscht
// werden. Leer heißt nie, dann ist das Ergebnis 0.
func aufbewahrungAusUmgebung() (int, error) {
	w := os.Getenv("AUFBEWAHRUNG_JAHRE")
	if w == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(w)
	if err != nil || n < trip.MinAufbewahrung || n > 100 {
		return 0, fmt.Errorf("AUFBEWAHRUNG_JAHRE: möglich sind %d bis 100 oder leer, nicht %q", trip.MinAufbewahrung, w)
	}
	return n, nil
}

func starte(adresse, datenbank string, beispiele bool) error {
	ctx, stopp := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopp()

	verzeichnis, err := ldapAusUmgebung()
	if err != nil {
		return err
	}
	werk, err := rules.NeuOesterreich(rules.Methode(cmp.Or(os.Getenv("TAGGELD_METHODE"), string(rules.Kalendertag))))
	if err != nil {
		return err
	}
	zahlung, err := zahlungAusUmgebung()
	if err != nil {
		return err
	}
	if werk, err = werk.Mit(zahlung); err != nil {
		return err
	}
	post, meldungen, mitPost, err := mailAusUmgebung()
	if err != nil {
		return err
	}
	basis, err := basisAusUmgebung()
	if err != nil {
		return err
	}
	kurse, err := kurseAusUmgebung()
	if err != nil {
		return err
	}
	jahre, err := aufbewahrungAusUmgebung()
	if err != nil {
		return err
	}
	auftritt, err := pdf.LiesAuftritt(cmp.Or(os.Getenv("BRANDING"), "branding"))
	if err != nil {
		return fmt.Errorf("Firmenauftritt: %w", err)
	}
	slog.Info("Layout der PDF", "firma", cmp.Or(auftritt.Firma, "neutral"))
	db, err := postgres.Oeffne(ctx, datenbank)
	if err != nil {
		return err
	}
	defer db.Close()

	dienst := trip.NeuerDienst(werk, db)
	if kurse != "" {
		dienst.HoleKurse(rates.Frankfurter{Adresse: kurse})
	}
	if mitPost {
		dienst.Melde(meldungen)
		fertig := make(chan struct{})
		go func() {
			defer close(fertig)
			post.Laufe(ctx, db, 5*time.Second)
		}()
		defer func() { stopp(); <-fertig }() // vor db.Close
		slog.Info("E-Mails eingeschaltet", "server", post.Host, "port", post.Port)
	}
	if jahre > 0 {
		fertig := make(chan struct{})
		go func() {
			defer close(fertig)
			trip.Raeume(ctx, db, jahre, 24*time.Hour)
		}()
		defer func() { stopp(); <-fertig }() // vor db.Close
		slog.Info("Löschen nach der Aufbewahrungsfrist eingeschaltet", "jahre", jahre)
	}
	s := &web.Server{
		Dienst: dienst, Anmeldung: auth.NeuerDienst(verzeichnis, db), Gesund: db.Ping, Auftritt: auftritt,
		SichereCookies: os.Getenv("HTTPS") == "ja", Basis: basis,
	}
	if beispiele {
		s.NachAnmeldung = func(ctx context.Context, b trip.Benutzer) error {
			if b.Rolle != trip.Reisender {
				return nil
			}
			return sample.Fuelle(ctx, dienst, db, b)
		}
		s.Beispielbeleg = func(ctx context.Context, b trip.Benutzer, nr string) (int64, error) {
			return sample.Taxi(ctx, dienst, b, nr)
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
