// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mail

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"

	"github.com/Noschvie/reikos/internal/trip"
)

// smtpServer nimmt eine E-Mail an. antworten ersetzt die Antwort auf einen Befehl.
func smtpServer(t *testing.T, antworten map[string]string) (Server, <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	inhalt := make(chan string, 1)
	go func() {
		v, err := l.Accept()
		if err != nil {
			return
		}
		defer v.Close()
		r := bufio.NewReader(v)
		fmt.Fprint(v, "220 test\r\n")
		for {
			z, err := r.ReadString('\n')
			if err != nil {
				return
			}
			befehl := strings.ToUpper(strings.Fields(z + " x")[0])
			antwort := "250 ok"
			if befehl == "DATA" {
				antwort = "354 los"
			}
			if a, ok := antworten[befehl]; ok {
				antwort = a
			}
			fmt.Fprintf(v, "%s\r\n", antwort)
			if befehl != "DATA" || antwort != "354 los" {
				continue
			}
			var b strings.Builder
			for z != ".\r\n" {
				if z, err = r.ReadString('\n'); err != nil {
					return
				}
				b.WriteString(z)
			}
			inhalt <- strings.TrimSuffix(b.String(), ".\r\n")
			fmt.Fprint(v, "250 angenommen\r\n")
		}
	}()
	return Server{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Verschluesselung: Keine, Absender: mail.Address{Name: "reikos", Address: "reikos@example.com"}}, inhalt
}

func TestSende(t *testing.T) {
	// Ein Abbruch nach der Annahme darf nicht als Fehler gelten.
	s, inhalt := smtpServer(t, map[string]string{"QUIT": "500 kaputt"})
	const betreff, text = "Prüfung: München\r\nBcc: fremd@example.com", "Grüße aus Zürich\n.\nBetrag 12,00 €\n"
	if endgueltig, err := s.Sende(context.Background(), trip.Nachricht{An: "rene@example.com", Betreff: betreff, Text: text}); err != nil || endgueltig {
		t.Fatal(endgueltig, err)
	}
	m, err := mail.ReadMessage(strings.NewReader(<-inhalt))
	if err != nil {
		t.Fatal(err)
	}
	if b, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); err != nil || b != betreff || m.Header.Get("Bcc") != "" {
		t.Errorf("Kopf: %v %v", m.Header, err)
	}
	if m.Header.Get("To") != "<rene@example.com>" || m.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Errorf("Kopf: %v", m.Header)
	}
	got, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	if err != nil || strings.TrimSuffix(strings.ReplaceAll(string(got), "\r\n", "\n"), "\n")+"\n" != strings.Replace(text, "\n.\n", "\n..\n", 1) {
		t.Errorf("Text: %q %v", got, err)
	}
}

func TestSendeScheitert(t *testing.T) {
	n := trip.Nachricht{An: "rene@example.com", Betreff: "b", Text: "t"}
	for name, f := range map[string]struct {
		antworten  map[string]string
		aendre     func(*Server)
		an         string
		endgueltig bool
	}{
		"Adresse unbekannt":    {map[string]string{"RCPT": "550 unbekannt"}, nil, "", true},
		"später noch einmal":   {map[string]string{"RCPT": "451 später"}, nil, "", false},
		"Absender abgelehnt":   {map[string]string{"MAIL": "550 nein"}, nil, "", false}, // Einstellung, nicht Empfänger
		"keine Adresse":        {nil, nil, "rene", true},
		"STARTTLS fehlt":       {nil, func(s *Server) { s.Verschluesselung = StartTLS }, "", false},
		"Server nicht da":      {nil, func(s *Server) { s.Port = 1 }, "", false},
		"zweiter Kopf im Feld": {nil, nil, "a@example.com\r\nBcc: b@example.com", true},
	} {
		s, inhalt := smtpServer(t, f.antworten)
		if f.aendre != nil {
			f.aendre(&s)
		}
		n := n
		if f.an != "" {
			n.An = f.an
		}
		endgueltig, err := s.Sende(context.Background(), n)
		if err == nil || endgueltig != f.endgueltig {
			t.Errorf("%s: %v %v", name, endgueltig, err)
		}
		if len(inhalt) > 0 {
			t.Errorf("%s: trotzdem gesendet", name)
		}
	}
}
