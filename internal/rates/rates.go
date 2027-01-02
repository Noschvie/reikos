// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package rates holt Wechselkurse der Europäischen Zentralbank über den freien
// Dienst Frankfurter (https://frankfurter.dev).
package rates

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

// Vorgabe ist die Adresse des öffentlichen Dienstes.
const Vorgabe = "https://api.frankfurter.dev"

// Rund um Feiertage wie Ostern gibt es bis zu vier Tage lang keinen Kurs.
const hoechstensAlt = 7

// Frankfurter fragt den Dienst ab. Übertragen werden nur Währung und Datum.
type Frankfurter struct {
	// Adresse ohne Schrägstrich am Ende.
	Adresse string
	// Frist für eine Abfrage, 0 = fünf Sekunden.
	Frist time.Duration
}

var _ trip.Kursquelle = Frankfurter{}

// Kurs liefert den letzten Kurs, der bis zu diesem Tag veröffentlicht war, und
// sein Datum. An Wochenenden und Feiertagen ist das ein früherer Tag.
func (f Frankfurter) Kurs(ctx context.Context, waehrung string, tag time.Time) (rules.Kurs, string, error) {
	k, vom, err := f.hole(ctx, waehrung, tag)
	if err != nil {
		slog.Warn("Wechselkurs nicht abrufbar", "waehrung", waehrung, "fehler", err)
		return 0, "", trip.ErrKeinKurs
	}
	return k, vom, nil
}

func (f Frankfurter) hole(ctx context.Context, waehrung string, tag time.Time) (rules.Kurs, string, error) {
	frist := f.Frist
	if frist == 0 {
		frist = 5 * time.Second
	}
	ctx, ab := context.WithTimeout(ctx, frist)
	defer ab()
	von, bis := tag.AddDate(0, 0, -hoechstensAlt).Format(time.DateOnly), tag.Format(time.DateOnly)
	// Ohne providers mischt der Dienst die Kurse vieler Zentralbanken.
	frage := url.Values{"base": {rules.Euro}, "quotes": {waehrung}, "providers": {"ecb"}, "from": {von}, "to": {bis}}
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(f.Adresse, "/")+"/v2/rates?"+frage.Encode(), nil)
	if err != nil {
		return 0, "", err
	}
	q.Header.Set("User-Agent", "reikos")
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return 0, "", err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("Antwort %s", r.Status)
	}
	var l []struct {
		Date, Base, Quote string
		Rate              float64
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&l); err != nil {
		return 0, "", err
	}
	var kurs rules.Kurs
	vom := ""
	for _, x := range l {
		// Datumsangaben in dieser Form lassen sich als Text vergleichen.
		if x.Base != rules.Euro || x.Quote != waehrung || x.Date < von || x.Date > bis || x.Date <= vom {
			continue
		}
		if x.Rate <= 0 || x.Rate >= 1e6 {
			return 0, "", fmt.Errorf("unglaubwürdiger Kurs %v", x.Rate)
		}
		kurs, vom = rules.Kurs(math.Round(x.Rate*1e6)), x.Date
	}
	if kurs == 0 {
		return 0, "", fmt.Errorf("kein Kurs von %s bis %s", von, bis)
	}
	return kurs, vom, nil
}
