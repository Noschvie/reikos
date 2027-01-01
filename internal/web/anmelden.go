// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Noschvie/reikos/internal/anmeldung"
	"github.com/Noschvie/reikos/internal/reise"
)

const sitzungscookie = "reikos_sitzung"

type benutzerSchluessel struct{}

// werFragt liefert die angemeldete Person. Ohne nurAngemeldet wäre das ein
// Programmierfehler, dann bricht die Anfrage ab.
func werFragt(r *http.Request) reise.Benutzer {
	return r.Context().Value(benutzerSchluessel{}).(reise.Benutzer)
}

func (s *Server) nurAngemeldet(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := anmeldung.ErrKeineSitzung
		var b reise.Benutzer
		if c, e := r.Cookie(sitzungscookie); e == nil {
			b, err = s.Anmeldung.Benutzer(r.Context(), c.Value)
		}
		switch {
		case err == nil:
			h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), benutzerSchluessel{}, b)))
		case !errors.Is(err, anmeldung.ErrKeineSitzung):
			fehlerseite(w, r, err)
		case r.URL.Path == "/reisen/vorschau":
			// Wird nur vom Skript geladen, eine Umleitung hülfe dort nicht.
			http.Error(w, "Nicht angemeldet", http.StatusUnauthorized)
		default:
			http.Redirect(w, r, "/anmelden", http.StatusSeeOther)
		}
	})
}

type anmeldeFormular struct{ Name, Fehler string }

func (s *Server) anmeldeseite(w http.ResponseWriter, r *http.Request) {
	zeige(w, r, http.StatusOK, "anmelden", "Anmelden", anmeldeFormular{})
}

func (s *Server) anmelden(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	name := r.PostFormValue("benutzername")
	schluessel, b, err := s.Anmeldung.Anmelden(r.Context(), name, r.PostFormValue("passwort"))
	if err != nil {
		status, text := http.StatusServiceUnavailable, "Die Anmeldung ist gerade nicht möglich. Bitte später noch einmal versuchen."
		switch {
		case errors.Is(err, anmeldung.ErrFalsch):
			status, text = http.StatusUnauthorized, "Benutzername oder Passwort ist falsch."
		case errors.Is(err, anmeldung.ErrKeinZugang):
			status, text = http.StatusForbidden, "Dein Konto ist für reikos nicht freigeschaltet."
		case errors.Is(err, anmeldung.ErrGesperrt):
			status, text = http.StatusTooManyRequests, "Zu viele Versuche. Bitte in fünf Minuten noch einmal versuchen."
		default:
			slog.Error("Anmeldung", "fehler", err)
		}
		zeige(w, r, status, "anmelden", "Anmelden", anmeldeFormular{name, text})
		return
	}
	if s.NachAnmeldung != nil {
		if err := s.NachAnmeldung(r.Context(), b); err != nil {
			slog.Error("Nach der Anmeldung", "fehler", err)
		}
	}
	http.SetCookie(w, s.cookie(schluessel, int(anmeldung.Dauer.Seconds())))
	ziel := "/reisen"
	if b.Rolle == reise.Abrechner {
		ziel = "/pruefung"
	}
	http.Redirect(w, r, ziel, http.StatusSeeOther)
}

func (s *Server) abmelden(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sitzungscookie); err == nil {
		if err := s.Anmeldung.Abmelden(r.Context(), c.Value); err != nil {
			fehlerseite(w, r, err)
			return
		}
	}
	http.SetCookie(w, s.cookie("", -1))
	http.Redirect(w, r, "/anmelden", http.StatusSeeOther)
}

func (s *Server) cookie(wert string, sekunden int) *http.Cookie {
	return &http.Cookie{Name: sitzungscookie, Value: wert, Path: "/", MaxAge: sekunden,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.SichereCookies}
}
