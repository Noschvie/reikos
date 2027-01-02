// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"regexp"
	"strconv"
	"strings"
)

// Erlaubt: 18,4  18.40  1234,50  1.234  1.234,50. Ein Punkt vor genau drei
// Ziffern trennt Tausender, sonst Cent.
var (
	mitTausendern       = regexp.MustCompile(`^([1-9]\d{0,2}(?:\.\d{3})+)(?:,(\d{1,2}))?$`)
	ohneTausender       = regexp.MustCompile(`^(\d{1,9})(?:[,.](\d{1,2}))?$`)
	errBetrag     error = Eingabefehler{Text: "Bitte einen gültigen Betrag angeben, z. B. 18,40."}
)

// Höchstbeträge. In manchen Währungen kostet eine Nacht mehrere Millionen.
const (
	maxEuro  Cent = 99_999_999
	maxFremd Cent = 99_999_999_999
)

// LiesBetrag liest einen Betrag in Euro.
func LiesBetrag(s string) (Cent, error) {
	return liesBetrag(strings.TrimSuffix(strings.TrimSpace(s), "€"), maxEuro)
}

// LiesFremdbetrag liest einen Betrag in einer anderen Währung.
func LiesFremdbetrag(s string) (Cent, error) { return liesBetrag(s, maxFremd) }

func liesBetrag(s string, hoechstens Cent) (Cent, error) {
	s = strings.TrimSpace(s)
	t := mitTausendern.FindStringSubmatch(s)
	if t == nil {
		t = ohneTausender.FindStringSubmatch(s)
	}
	if t == nil {
		return 0, errBetrag
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(t[1], ".", "")+(t[2] + "00")[:2], 10, 64)
	if err != nil || Cent(n) > hoechstens {
		return 0, errBetrag
	}
	return Cent(n), nil
}
