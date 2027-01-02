// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import "testing"

func TestKursLesen(t *testing.T) {
	for s, soll := range map[string]Kurs{"1,085": 1085000, "1.0990": 1099000, " 1.08 ": 1080000, "160": 160000000, "20.071,37": 20071370000, "0,83735": 837350, "0,000001": 1} {
		if k, err := LiesKurs(s); err != nil || k != soll {
			t.Errorf("%q: %d %v", s, int64(k), err)
		}
	}
	// 1.085 und 18.000 wären mehrdeutig.
	for _, s := range []string{"", "0", "0,0", "-1", "1.085", "18.000", "1,", "1.", "1,0000001", "1.234.567", "1e5", "abc", "1,085 USD"} {
		if k, err := LiesKurs(s); err == nil {
			t.Errorf("%q angenommen als %s", s, k)
		}
	}
	for k, soll := range map[Kurs]string{1099000: "1,0990", 837350: "0,83735", 20071370000: "20071,3700", 1: "0,000001", 160000000: "160,0000"} {
		if k.String() != soll {
			t.Errorf("%d: %s statt %s", int64(k), k, soll)
		}
	}
}

func TestInEuro(t *testing.T) {
	for _, f := range []struct {
		betrag string
		kurs   Kurs
		soll   Cent
	}{
		{"120", 1099000, 10919},                    // 109,1901…
		{"1.234,50", 1572300, 78516},               // 785,155…
		{"1,01", 2000000, 51},                      // genau ein halber Cent, aufgerundet
		{"3.500.000", 20071370000, 17438},          // 174,378… bei Rupiah
		{"999999999,99", 1000000000, 99999999 + 1}, // zu hoch
		{"0,01", 3000000, 0},                       // unter einem Cent
	} {
		b, err := LiesFremdbetrag(f.betrag)
		if err != nil {
			t.Fatalf("%q: %v", f.betrag, err)
		}
		c, err := f.kurs.InEuro(b)
		if f.soll == 0 || f.soll > maxEuro {
			if err == nil {
				t.Errorf("%q zu %s angenommen als %s", f.betrag, f.kurs, c)
			}
			continue
		}
		if err != nil || c != f.soll {
			t.Errorf("%q zu %s: %s %v, soll %s", f.betrag, f.kurs, c, err, f.soll)
		}
	}
	if _, err := LiesBetrag("3.500.000"); err == nil {
		t.Error("Millionenbetrag in Euro angenommen")
	}
}
