// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import "testing"

func TestBetragLesen(t *testing.T) {
	for s, soll := range map[string]Cent{"18,4": 1840, "18.40": 1840, " 1.234,50 € ": 123450, "1.234": 123400, "1234,5": 123450, "0,05": 5} {
		if c, err := LiesBetrag(s); err != nil || c != soll {
			t.Errorf("%q: %d %v", s, int64(c), err)
		}
	}
	for _, s := range []string{"", "-5", "1,234", "1.23.4", "12,345", "1e5", "1000000", "9.999.999", "abc"} {
		if c, err := LiesBetrag(s); err == nil {
			t.Errorf("%q angenommen als %s", s, c)
		}
	}
}
