// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package web

import (
	"fmt"
	"html/template"
	"strings"
	"time"
	_ "time/tzdata" // das Docker-Image enthält keine Zeitzonen

	"github.com/Noschvie/reikos/internal/rules"
	"github.com/Noschvie/reikos/internal/trip"
)

var (
	monate  = []string{"Jänner", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
	wochen  = []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
	staende = map[trip.Stand]string{
		trip.Beantragt: "Wartet auf Genehmigung", trip.Genehmigt: "Genehmigt",
		trip.Eingereicht: "In Prüfung", trip.Geprueft: "Geprüft", trip.Abgelehnt: "Abgelehnt", trip.Bezahlt: "Ausbezahlt",
		trip.Zurueckgezogen: "Zurückgezogen", trip.Storniert: "Storniert",
	}
	schritte = map[trip.Stand]string{
		trip.Beantragt: "Beantragt", trip.Genehmigt: "Genehmigt", trip.Eingereicht: "Eingereicht",
		trip.Geprueft: "Prüfung abgeschlossen", trip.Abgelehnt: "Abgelehnt", trip.Bezahlt: "Ausbezahlt",
		trip.Zurueckgezogen: "Zurückgezogen", trip.Storniert: "Storniert",
	}
	wien = func() *time.Location {
		o, err := time.LoadLocation("Europe/Vienna")
		if err != nil {
			panic(err) // die Zeitzonen sind im Programm enthalten
		}
		return o
	}()
	hilfen = template.FuncMap{
		"zeitraum": zeitraum, "wochentag": wochentag, "minuten": minuten,
		"tag": format("2006-01-02"), "uhr": format("15:04"),
		"zeitpunkt": func(t time.Time) string { return t.In(wien).Format("2.1.2006, 15:04") },
		"schritte":  benenne, "kuerzel": kuerzel, "anzahl": anzahl,
		"plan": plan, "kurzzeit": format("2.1., 15:04"),
		"prozent": trip.Prozent, "eigenefrist": eigeneFrist,
		"fotoname": fotoname,
		"stand":    func(s trip.Stand) string { return staende[s] },
	}
)

// fotoname bezeichnet eine Datei vom Handy, z. B. "Foto vom 18.1., 14:05".
func fotoname(f trip.Foto) string {
	name := "Foto"
	if f.Typ == "application/pdf" {
		name = "PDF"
	}
	return name + " vom " + f.Zeit.In(wien).Format("2.1., 15:04")
}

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

type zeile struct {
	trip.Eintrag
	Name string
}

// benenne beschreibt die Schritte im Verlauf. "Genehmigt" nach "Eingereicht"
// heißt, dass die Abrechnung zurückgegeben wurde.
func benenne(verlauf []trip.Eintrag) []zeile {
	var l []zeile
	for i, e := range verlauf {
		z := zeile{e, schritte[e.Nach]}
		if e.Nach == trip.Genehmigt && i > 0 && verlauf[i-1].Nach == trip.Eingereicht {
			z.Name = "Zurückgegeben"
		}
		if e.Nach == trip.Eingereicht && i > 0 && verlauf[i-1].Nach == trip.Geprueft {
			z.Name = "Wieder geöffnet"
		}
		if e.Nach == trip.Beantragt && i > 0 {
			z.Name = "Erneut beantragt"
		}
		if i > 0 && verlauf[i-1].Nach == e.Nach {
			z.Name = "Steuerliche Angaben"
			if len(e.Aenderungen) > 0 {
				z.Name = "Angaben geändert"
			}
		}
		l = append(l, z)
	}
	return l
}

// kuerzel liefert die Anfangsbuchstaben des ersten und letzten Namens.
func kuerzel(name string) string {
	teile := strings.Fields(name)
	if len(teile) == 0 {
		return ""
	}
	k := string([]rune(teile[0])[:1])
	if len(teile) > 1 {
		k += string([]rune(teile[len(teile)-1])[:1])
	}
	return strings.ToUpper(k)
}

// planTeil ist ein Stück im Balken. Farbe ist die Klasse im Stylesheet.
type planTeil struct {
	rules.Teil
	Farbe string
}

type planTag struct {
	rules.Tag
	Stuecke []planTeil
	Ausland bool // an diesem Tag war die Person auch im Ausland
}

// plan bereitet den Tagesplan auf: Inland hat immer dieselbe Farbe, andere
// Länder wechseln in der Reihenfolge ab, in der sie vorkommen.
func plan(e rules.Ergebnis) []planTag {
	farben := map[string]string{rules.Inland: "land0"}
	var l []planTag
	for _, t := range e.Tage {
		p := planTag{Tag: t}
		for _, x := range t.Teile {
			if farben[x.Land] == "" {
				farben[x.Land] = fmt.Sprintf("land%d", (len(farben)-1)%3+1)
			}
			farbe := farben[x.Land]
			if t.Privat {
				farbe = "privat"
			}
			p.Stuecke = append(p.Stuecke, planTeil{x, farbe})
			p.Ausland = p.Ausland || x.Land != rules.Inland
		}
		if len(t.Teile) == 0 { // Reise aus einer älteren Version
			p.Stuecke = []planTeil{{rules.Teil{Name: "Unterwegs", VonMin: t.VonMin, BisMin: t.BisMin}, "land0"}}
		}
		l = append(l, p)
	}
	return l
}
