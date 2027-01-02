// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

type projekteSeite struct {
	Projekte     []trip.Projekt
	Fehler       string
	Nummer, Name string // Eingaben im Formular für ein neues Projekt
}

func (s *Server) projekte(w http.ResponseWriter, r *http.Request) {
	s.zeigeProjekte(w, r, http.StatusOK, projekteSeite{})
}

func (s *Server) zeigeProjekte(w http.ResponseWriter, r *http.Request, status int, n projekteSeite) {
	var err error
	if n.Projekte, err = s.Dienst.Projekte(r.Context(), werFragt(r)); err != nil {
		fehlerseite(w, r, err)
		return
	}
	zeige(w, r, status, "projects", "Projekte", n)
}

// nachProjekt leitet nach Erfolg zur Liste oder zeigt sie mit dem Fehler.
func (s *Server) nachProjekt(w http.ResponseWriter, r *http.Request, err error, n projekteSeite) {
	if ef, ok := errors.AsType[rules.Eingabefehler](err); ok {
		n.Fehler = ef.Text
		s.zeigeProjekte(w, r, http.StatusUnprocessableEntity, n)
		return
	}
	if err != nil {
		fehlerseite(w, r, err)
		return
	}
	http.Redirect(w, r, "/projekte", http.StatusSeeOther)
}

func (s *Server) projektNeu(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	n := projekteSeite{Nummer: r.PostFormValue("nummer"), Name: r.PostFormValue("name")}
	s.nachProjekt(w, r, s.Dienst.ProjektAnlegen(r.Context(), werFragt(r), n.Nummer, n.Name), n)
}

func projektID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64) // 0 gibt es nie
	return id
}

func (s *Server) projektUmbenennen(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	s.nachProjekt(w, r, s.Dienst.ProjektUmbenennen(r.Context(), werFragt(r), projektID(r), r.PostFormValue("name")), projekteSeite{})
}

func (s *Server) projektSperren(gesperrt bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.nachProjekt(w, r, s.Dienst.ProjektSperren(r.Context(), werFragt(r), projektID(r), gesperrt), projekteSeite{})
	}
}

func (s *Server) projektLoeschen(w http.ResponseWriter, r *http.Request) {
	s.nachProjekt(w, r, s.Dienst.ProjektLoeschen(r.Context(), werFragt(r), projektID(r)), projekteSeite{})
}
