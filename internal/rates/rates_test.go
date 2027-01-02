// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rates

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Noschvie/reikos/internal/trip"
)

func TestFrankfurter(t *testing.T) {
	sonntag := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	const gut = `[{"date":"2026-11-12","base":"EUR","quote":"USD","rate":1.1081},{"date":"2026-11-13","base":"EUR","quote":"USD","rate":1.1052}]`
	for name, f := range map[string]struct {
		status  int
		antwort string
		vom     string // leer = kein Kurs
	}{
		"Wochenende":        {200, gut, "2026-11-13"},
		"leer":              {200, `[]`, ""},
		"andere Währung":    {200, `[{"date":"2026-11-13","base":"EUR","quote":"CAD","rate":1.5758}]`, ""},
		"andere Basis":      {200, `[{"date":"2026-11-13","base":"USD","quote":"USD","rate":1}]`, ""},
		"nach dem Beleg":    {200, `[{"date":"2026-11-16","base":"EUR","quote":"USD","rate":1.1}]`, ""},
		"zu alt":            {200, `[{"date":"2026-11-01","base":"EUR","quote":"USD","rate":1.1}]`, ""},
		"null":              {200, `[{"date":"2026-11-13","base":"EUR","quote":"USD","rate":0}]`, ""},
		"kein JSON":         {200, `<html>`, ""},
		"nicht gefunden":    {404, `{"status":404,"message":"not found"}`, ""},
		"Dienst überlastet": {503, gut, ""},
	} {
		var frage *http.Request
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			frage = r
			w.WriteHeader(f.status)
			w.Write([]byte(f.antwort))
		}))
		k, vom, err := Frankfurter{Adresse: h.URL + "/"}.Kurs(t.Context(), "USD", sonntag)
		h.Close()
		if vom != f.vom || (err == nil) != (f.vom != "") || err != nil && !errors.Is(err, trip.ErrKeinKurs) {
			t.Errorf("%s: %s vom %q, %v", name, k, vom, err)
		}
		if f.vom != "" && k != 1105200 {
			t.Errorf("%s: Kurs %s", name, k)
		}
		// Mehr als Währung und Datum erfährt der Dienst nicht.
		if s := frage.URL.String(); s != "/v2/rates?base=EUR&from=2026-11-08&providers=ecb&quotes=USD&to=2026-11-15" || frage.UserAgent() != "reikos" {
			t.Errorf("%s: gefragt wurde %s als %s", name, s, frage.UserAgent())
		}
	}
}

func TestFrankfurterAntwortetNicht(t *testing.T) {
	ende := make(chan struct{})
	h := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-ende }))
	defer h.Close()
	defer close(ende)
	if _, _, err := (Frankfurter{Adresse: h.URL, Frist: 50 * time.Millisecond}).Kurs(t.Context(), "USD", time.Now()); !errors.Is(err, trip.ErrKeinKurs) {
		t.Error(err)
	}
}
