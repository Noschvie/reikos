// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Euro ist die Währung, in der abgerechnet wird.
const Euro = "EUR"

// Waehrung ist eine Währung, in der ein Beleg ausgestellt sein kann.
type Waehrung struct {
	Code, Name string
	// Tageskurs sagt, ob die Europäische Zentralbank einen Kurs veröffentlicht.
	// Sonst muss er von Hand eingetragen werden.
	Tageskurs bool
}

// Waehrungen in der Reihenfolge der Auswahl, ohne Euro: zuerst die häufigen,
// dann alphabetisch, zuletzt jene ohne Tageskurs.
var Waehrungen = []Waehrung{
	{"USD", "US-Dollar", true},
	{"CAD", "Kanadischer Dollar", true},
	{"CHF", "Schweizer Franken", true},
	{"GBP", "Britisches Pfund", true},
	{"AUD", "Australischer Dollar", true},
	{"BRL", "Brasilianischer Real", true},
	{"CNY", "Chinesischer Yuan", true},
	{"CZK", "Tschechische Krone", true},
	{"DKK", "Dänische Krone", true},
	{"HKD", "Hongkong-Dollar", true},
	{"HUF", "Ungarischer Forint", true},
	{"IDR", "Indonesische Rupiah", true},
	{"ILS", "Israelischer Schekel", true},
	{"INR", "Indische Rupie", true},
	{"ISK", "Isländische Krone", true},
	{"JPY", "Japanischer Yen", true},
	{"KRW", "Südkoreanischer Won", true},
	{"MXN", "Mexikanischer Peso", true},
	{"MYR", "Malaysischer Ringgit", true},
	{"NOK", "Norwegische Krone", true},
	{"NZD", "Neuseeland-Dollar", true},
	{"PHP", "Philippinischer Peso", true},
	{"PLN", "Polnischer Złoty", true},
	{"RON", "Rumänischer Leu", true},
	{"SEK", "Schwedische Krone", true},
	{"SGD", "Singapur-Dollar", true},
	{"THB", "Thailändischer Baht", true},
	{"TRY", "Türkische Lira", true},
	{"ZAR", "Südafrikanischer Rand", true},
	{"AED", "VAE-Dirham", false},
	{"ALL", "Albanischer Lek", false},
	{"BAM", "Bosnische Mark", false},
	{"EGP", "Ägyptisches Pfund", false},
	{"MAD", "Marokkanischer Dirham", false},
	{"MDL", "Moldauischer Leu", false},
	{"MKD", "Mazedonischer Denar", false},
	{"RSD", "Serbischer Dinar", false},
	{"SAR", "Saudi-Riyal", false},
	{"TWD", "Taiwan-Dollar", false},
	{"UAH", "Ukrainische Hrywnja", false},
	{"VND", "Vietnamesischer Dong", false},
}

// SucheWaehrung findet eine Währung außer dem Euro.
func SucheWaehrung(code string) (Waehrung, bool) {
	i := slices.IndexFunc(Waehrungen, func(w Waehrung) bool { return w.Code == code })
	if i < 0 {
		return Waehrung{}, false
	}
	return Waehrungen[i], true
}

// Kurs sagt, wie viel ein Euro in einer anderen Währung wert ist, in
// Millionsteln: 1,0850 USD je Euro sind 1085000.
type Kurs int64

const kursEinheit = 1_000_000

// String schreibt den Kurs mit vier bis sechs Nachkommastellen.
func (k Kurs) String() string {
	nach := strconv.FormatInt(kursEinheit+int64(k)%kursEinheit, 10)[1:]
	return strconv.FormatInt(int64(k)/kursEinheit, 10) + "," + nach[:4] + strings.TrimRight(nach[4:], "0")
}

var (
	// Erlaubt: 1,085  1.08  160  20.071,37
	kursMitKomma = regexp.MustCompile(`^(\d{1,6}|[1-9]\d{0,2}(?:\.\d{3})+)(?:,(\d{1,6}))?$`)
	kursMitPunkt = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})$`)
	errKurs      = Eingabefehler{Text: "Bitte einen gültigen Kurs angeben, z. B. 1,085 für 1 € = 1,085 USD."}
)

// LiesKurs liest einen Kurs in Einheiten der fremden Währung je Euro. Ein Punkt
// vor genau drei Ziffern ist mehrdeutig und wird abgelehnt: 1.085 kann ein Kurs
// oder ein Tausender sein.
func LiesKurs(s string) (Kurs, error) {
	s = strings.TrimSpace(s)
	t := kursMitPunkt.FindStringSubmatch(s)
	if t != nil && len(t[2]) == 3 {
		return 0, Eingabefehler{Text: "Bitte den Kurs mit Komma schreiben, z. B. 1,085."}
	}
	if t == nil {
		t = kursMitKomma.FindStringSubmatch(s)
	}
	if t == nil {
		return 0, errKurs
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(t[1], ".", "")+(t[2] + "000000")[:6], 10, 64)
	if err != nil || n <= 0 || n >= 1_000_000*kursEinheit {
		return 0, errKurs
	}
	return Kurs(n), nil
}

// InEuro rechnet einen Betrag in fremder Währung um, auf Cent gerundet.
func (k Kurs) InEuro(fremd Cent) (Cent, error) {
	if k <= 0 || fremd <= 0 || fremd > maxFremd {
		return 0, errors.New("Kurs oder Betrag außerhalb des Bereichs")
	}
	c := (Cent(kursEinheit)*fremd + Cent(k)/2) / Cent(k)
	switch {
	case c == 0:
		return 0, Eingabefehler{Text: "Umgerechnet ergibt der Betrag weniger als einen Cent."}
	case c > maxEuro:
		return 0, Eingabefehler{Text: "Umgerechnet ist der Betrag zu hoch. Bitte Betrag, Währung und Kurs prüfen."}
	}
	return c, nil
}
