// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package regeln

import (
	"regexp"
	"strconv"
	"strings"
)

// Erlaubt: 18,4  18.40  1234,50  1.234  1.234,50. Ein Punkt vor genau drei
// Ziffern trennt Tausender, sonst Cent.
var (
	mitTausendern       = regexp.MustCompile(`^([1-9]\d{0,2}(?:\.\d{3})+)(?:,(\d{1,2}))?$`)
	ohneTausender       = regexp.MustCompile(`^(\d{1,6})(?:[,.](\d{1,2}))?$`)
	errBetrag     error = Eingabefehler{Text: "Bitte einen gültigen Betrag angeben, z. B. 18,40."}
)

// LiesBetrag liest einen Betrag in Euro.
func LiesBetrag(s string) (Cent, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "€"))
	t := mitTausendern.FindStringSubmatch(s)
	if t == nil {
		t = ohneTausender.FindStringSubmatch(s)
	}
	if t == nil {
		return 0, errBetrag
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(t[1], ".", "")+(t[2] + "00")[:2], 10, 64)
	if err != nil || n > 99_999_999 {
		return 0, errBetrag
	}
	return Cent(n), nil
}
