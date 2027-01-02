// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mail verschickt den Postausgang über einen SMTP-Server.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/trip"
)

// Verschluesselung der Verbindung zum Server.
type Verschluesselung string

const (
	StartTLS Verschluesselung = "starttls" // verlangt, nicht nur versucht
	TLS      Verschluesselung = "tls"      // von Anfang an
	Keine    Verschluesselung = "nein"     // nur im eigenen Netz
)

// Server ist der Zugang zum SMTP-Server.
type Server struct {
	Host               string
	Port               int
	Verschluesselung   Verschluesselung
	Benutzer, Passwort string // leer = ohne Anmeldung
	Absender           mail.Address
}

// Frist für eine E-Mail vom Verbinden bis zur Annahme.
const frist = 30 * time.Second

// Sende übergibt eine E-Mail. endgueltig heißt: Der Server lehnt diese
// Adresse oder diesen Inhalt ab, ein neuer Versuch hilft nicht.
func (s Server) Sende(ctx context.Context, n trip.Nachricht) (endgueltig bool, err error) {
	an, err := mail.ParseAddress(n.An)
	if err != nil {
		return true, fmt.Errorf("Adresse: %w", err)
	}
	ctx, ab := context.WithTimeout(ctx, frist)
	defer ab()
	v, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return false, err
	}
	defer v.Close()
	defer context.AfterFunc(ctx, func() { v.Close() })()
	sicher := &tls.Config{ServerName: s.Host}
	if s.Verschluesselung == TLS {
		v = tls.Client(v, sicher)
	}
	c, err := smtp.NewClient(v, s.Host)
	if err != nil {
		return false, err
	}
	_, domain, _ := strings.Cut(s.Absender.Address, "@")
	if err := c.Hello(domain); err != nil {
		return false, err
	}
	if s.Verschluesselung == StartTLS {
		if err := c.StartTLS(sicher); err != nil {
			return false, fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if s.Benutzer != "" {
		if err := c.Auth(smtp.PlainAuth("", s.Benutzer, s.Passwort, s.Host)); err != nil {
			return false, fmt.Errorf("Anmeldung: %w", err)
		}
	}
	if err := c.Mail(s.Absender.Address); err != nil {
		return false, fmt.Errorf("Absender: %w", err)
	}
	if err := c.Rcpt(an.Address); err != nil {
		return abgelehnt(err), fmt.Errorf("Empfänger: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return false, err
	}
	if _, err := w.Write(s.baue(an.Address, n)); err != nil {
		return false, err
	}
	if err := w.Close(); err != nil {
		return abgelehnt(err), err
	}
	// Ab hier ist die E-Mail angenommen. Ein Fehler beim Abmelden darf keinen
	// zweiten Versand auslösen.
	c.Quit()
	return false, nil
}

func abgelehnt(err error) bool {
	e, ok := errors.AsType[*textproto.Error](err)
	return ok && e.Code >= 500
}

// baue schreibt Kopf und Text. mime kodiert alles außer druckbarem ASCII,
// auch Zeilenumbrüche, die sonst eigene Kopfzeilen ergäben.
func (s Server) baue(an string, n trip.Nachricht) []byte {
	_, domain, _ := strings.Cut(s.Absender.Address, "@")
	var b bytes.Buffer
	for _, k := range [][2]string{
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"From", s.Absender.String()},
		{"To", (&mail.Address{Address: an}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", n.Betreff)},
		{"Auto-Submitted", "auto-generated"}, // keine Abwesenheitsnotizen
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		fmt.Fprintf(&b, "%s: %s\r\n", k[0], k[1])
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	q.Write([]byte(n.Text)) // ein Buffer meldet keine Fehler
	q.Close()
	return b.Bytes()
}

// Postausgang liefert eine fällige E-Mail nach der anderen.
type Postausgang interface {
	VersendeNaechste(ctx context.Context, sende func(trip.Nachricht) (endgueltig bool, err error)) (fertig bool, versand error, err error)
}

// Laufe verschickt fällige E-Mails, bis ctx endet. takt ist die Pause, wenn
// keine mehr ansteht.
func (s Server) Laufe(ctx context.Context, p Postausgang, takt time.Duration) {
	for ctx.Err() == nil {
		fertig, versand, err := p.VersendeNaechste(ctx, func(n trip.Nachricht) (bool, error) { return s.Sende(ctx, n) })
		if ctx.Err() != nil {
			return
		}
		if versand != nil {
			slog.Error("E-Mail nicht verschickt", "fehler", versand)
		}
		if err != nil {
			slog.Error("Postausgang", "fehler", err)
		}
		if !fertig && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(takt):
		}
	}
}
