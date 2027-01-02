// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// reihe liefert n Tage ab einem Datum im Abstand von schritt Tagen.
func reihe(t *testing.T, ab string, n, schritt int) []time.Time {
	t.Helper()
	d := zeit(t, ab+" 00:00")
	var l []time.Time
	for i := range n {
		l = append(l, d.AddDate(0, 0, i*schritt))
	}
	return l
}

func TestFristen(t *testing.T) {
	verbinde := func(l ...[]time.Time) (r []time.Time) {
		for _, x := range l {
			r = append(r, x...)
		}
		return r
	}
	for _, f := range []struct {
		name           string
		frueher, jetzt []time.Time
		soll           string // Art, Tage, erster Tag darüber, davor
	}{
		{"5 Tage durchgehend", nil, reihe(t, "2027-01-18", 5, 1), ""},
		{"6 Tage durchgehend", nil, reihe(t, "2027-01-18", 6, 1), "durchgehend 6 2027-01-23 0"},
		{"zwei Wochen zu 3 Tagen", reihe(t, "2027-01-18", 3, 1), reihe(t, "2027-01-25", 3, 1), "durchgehend 6 2027-01-27 3"},
		{"5 Montage", reihe(t, "2027-01-04", 4, 7), reihe(t, "2027-02-01", 1, 1), ""},
		{"6. Montag", reihe(t, "2027-01-04", 5, 7), reihe(t, "2027-02-08", 1, 1), "durchgehend 6 2027-02-08 5"},
		{"alle zwei Wochen ist unregelmäßig", reihe(t, "2027-01-04", 10, 14), reihe(t, "2027-05-24", 1, 1), ""},
		{"16. Tag im Kalenderjahr", reihe(t, "2027-01-04", 15, 14), reihe(t, "2027-08-02", 1, 1), "unregelmaessig 16 2027-08-02 15"},
		{"Tage im Vorjahr zählen dafür nicht", reihe(t, "2026-06-01", 15, 14), reihe(t, "2027-01-04", 1, 1), ""},
		{"verbrauchte Anfangsphase, weniger als 6 Monate Pause", reihe(t, "2027-01-04", 8, 1), reihe(t, "2027-04-05", 2, 1), "durchgehend 10 2027-04-05 8"},
		{"Neubeginn nach mehr als 6 Monaten", reihe(t, "2027-01-04", 8, 1), reihe(t, "2027-07-12", 2, 1), ""},
		// Wie im zweiten Beispiel zu Rz 721: 180 Tage davor, drei bleiben frei.
		{"183 Tage", reihe(t, "2026-01-01", 180, 1), reihe(t, "2026-07-10", 5, 1), "durchgehend 185 2026-07-10 180, sechsmonate 185 2026-07-13 180"},
		{"genau 183 Tage", reihe(t, "2026-01-01", 180, 1), reihe(t, "2026-07-10", 3, 1), "durchgehend 183 2026-07-10 180"},
		{"spätere und doppelte Tage zählen nicht", verbinde(reihe(t, "2027-01-18", 3, 1), reihe(t, "2027-01-18", 3, 1), reihe(t, "2027-02-10", 9, 1)), reihe(t, "2027-01-21", 2, 1), ""},
		{"ohne Tage", reihe(t, "2027-01-18", 9, 1), nil, ""},
	} {
		var ist []string
		for _, x := range Fristen(f.frueher, f.jetzt) {
			ist = append(ist, fmt.Sprintf("%s %d %s %d", x.Art, x.Tage, x.Ab, x.Davor))
		}
		if s := strings.Join(ist, ", "); s != f.soll {
			t.Errorf("%s:\n ist  %s\n soll %s", f.name, s, f.soll)
		}
	}
}
