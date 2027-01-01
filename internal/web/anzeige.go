package web

import (
	"fmt"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/regeln"
	"github.com/Noschvie/reikos/internal/reise"
)

var (
	monate  = []string{"Jänner", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
	wochen  = []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
	staende = map[reise.Stand]string{
		reise.Beantragt: "Wartet auf Genehmigung", reise.Genehmigt: "Genehmigt",
		reise.Eingereicht: "In Prüfung", reise.Bezahlt: "Ausbezahlt",
	}
	hilfen = template.FuncMap{
		"zeitraum": zeitraum, "wochentag": wochentag, "minuten": minuten,
		"tag": format("2006-01-02"), "uhr": format("15:04"),
		"stand": func(s reise.Stand) string { return staende[s] },
	}
)

func format(f string) func(time.Time) string {
	return func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(f)
	}
}

func anzahl(n int, eins, viele string) string {
	if n == 1 {
		return "1 " + eins
	}
	return fmt.Sprintf("%d %s", n, viele)
}

func minuten(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func wochentag(datum string) string {
	t, err := time.Parse("2006-01-02", datum)
	if err != nil {
		return datum
	}
	return fmt.Sprintf("%s, %d.%d.", wochen[t.Weekday()], t.Day(), t.Month())
}

// zeitraum schreibt z. B. "18. bis 20. Jänner 2027".
func zeitraum(von, bis time.Time) string {
	lang := func(t time.Time) string { return fmt.Sprintf("%d. %s", t.Day(), monate[t.Month()-1]) }
	ende := fmt.Sprintf("%s %d", lang(bis), bis.Year())
	switch {
	case von.Format("20060102") == bis.Format("20060102"):
		return ende
	case von.Year() != bis.Year():
		return fmt.Sprintf("%s %d bis %s", lang(von), von.Year(), ende)
	case von.Month() != bis.Month():
		return lang(von) + " bis " + ende
	}
	return fmt.Sprintf("%d. bis %s", von.Day(), ende)
}

// Erlaubt: 18,4  18.40  1234,50  1.234  1.234,50. Ein Punkt vor genau drei
// Ziffern trennt Tausender, sonst Cent.
var (
	mitTausendern       = regexp.MustCompile(`^([1-9]\d{0,2}(?:\.\d{3})+)(?:,(\d{1,2}))?$`)
	ohneTausender       = regexp.MustCompile(`^(\d{1,6})(?:[,.](\d{1,2}))?$`)
	errBetrag     error = regeln.Eingabefehler{Text: "Bitte einen gültigen Betrag angeben, z. B. 18,40."}
)

func liesBetrag(s string) (regeln.Cent, error) {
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
	return regeln.Cent(n), nil
}
