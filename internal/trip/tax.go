// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
)

// Steuerangaben sind die steuerlichen Entscheidungen beim Prüfen.
type Steuerangaben struct {
	PflichtigAb    string // "2027-01-18", leer = Taggeld bleibt steuerfrei
	PflichtigNacht bool
	Abzug          map[int64]*bool // je Beleg, nil = Vorgabe der Kategorie

	Version int // Länge des Verlaufs, wie in Wechsel
	Person  int64
	Vermerk string // für den Verlauf
}

// Steuerzeile teilt einen Ersatz auf.
type Steuerzeile struct {
	Name                               string
	Betrag, Frei, Pflichtig, Vorsteuer rules.Cent
}

// Satzsumme fasst alle Beträge mit demselben Umsatzsteuersatz zusammen.
type Satzsumme struct {
	Satz                         int // Promille
	Brutto, Enthalten, Abziehbar rules.Cent
}

// Steuer ist die steuerliche Sicht auf eine oder mehrere Reisen.
type Steuer struct {
	Zeilen []Steuerzeile
	Summe  Steuerzeile
	Saetze []Satzsumme // nur Belege, höchster Satz zuerst
}

// Steuer teilt die Erstattung in steuerfrei und steuerpflichtig und nennt die
// Vorsteuer. Belege gelten als Ersatz tatsächlicher Kosten und damit als
// steuerfrei.
func (r Reise) Steuer() Steuer {
	e := r.Berechnung
	tagPflichtig, nachtPflichtig := e.Pflichtig(r.PflichtigAb, r.PflichtigNacht)
	tag := Steuerzeile{Name: "Taggeld", Betrag: e.Taggeld, Pflichtig: tagPflichtig}
	nacht := Steuerzeile{Name: "Nächtigungsgeld", Betrag: e.Naechtigung, Pflichtig: nachtPflichtig}
	km := Steuerzeile{Name: "Kilometergeld", Betrag: e.Fahrt}
	belege := Steuerzeile{Name: "Belege", Betrag: r.Belegsumme()}
	for _, z := range []*Steuerzeile{&tag, &nacht, &km, &belege} {
		z.Frei = z.Betrag - z.Pflichtig
	}
	if !r.Ausland() {
		// § 13 UStG: nur bei Reisen im Inland und nur aus den steuerfreien
		// Sätzen. Dass auch nach Ablauf einer Frist nichts abgezogen wird, ist
		// eine Annahme.
		tag.Vorsteuer = rules.Enthalten(tag.Frei, e.VorsteuerSatz)
		nacht.Vorsteuer = rules.Enthalten(nacht.Frei, e.VorsteuerSatz)
	}
	s := Steuer{}
	for _, b := range r.Belege {
		for _, p := range b.Positionen {
			x := Satzsumme{Satz: p.Satz, Brutto: p.Brutto, Enthalten: p.Steuer}
			if b.Abziehbar() {
				x.Abziehbar = p.Steuer
			}
			belege.Vorsteuer += x.Abziehbar
			s.Saetze = append(s.Saetze, x)
		}
	}
	s.Zeilen = []Steuerzeile{tag, nacht, km, belege}
	return Summiere([]Steuer{s})
}

// Summiere zählt mehrere Übersichten zusammen, Zeilen mit gleichem Namen und
// Belege mit gleichem Satz.
func Summiere(l []Steuer) Steuer {
	g := Steuer{Summe: Steuerzeile{Name: "Summe"}}
	for _, s := range l {
		for _, z := range s.Zeilen {
			i := slices.IndexFunc(g.Zeilen, func(x Steuerzeile) bool { return x.Name == z.Name })
			if i < 0 {
				i = len(g.Zeilen)
				g.Zeilen = append(g.Zeilen, Steuerzeile{Name: z.Name})
			}
			for _, x := range []*Steuerzeile{&g.Zeilen[i], &g.Summe} {
				x.Betrag += z.Betrag
				x.Frei += z.Frei
				x.Pflichtig += z.Pflichtig
				x.Vorsteuer += z.Vorsteuer
			}
		}
		for _, z := range s.Saetze {
			i := slices.IndexFunc(g.Saetze, func(x Satzsumme) bool { return x.Satz == z.Satz })
			if i < 0 {
				i = len(g.Saetze)
				g.Saetze = append(g.Saetze, Satzsumme{Satz: z.Satz})
			}
			x := &g.Saetze[i]
			x.Brutto += z.Brutto
			x.Enthalten += z.Enthalten
			x.Abziehbar += z.Abziehbar
		}
	}
	slices.SortFunc(g.Saetze, func(a, b Satzsumme) int { return cmp.Compare(b.Satz, a.Satz) })
	return g
}

// Steuerhinweise nennt einem Abrechner, was das Programm nicht selbst
// entscheiden kann.
func (d *Dienst) Steuerhinweise(ctx context.Context, b Benutzer, r Reise) ([]string, error) {
	if !DarfEntscheiden(b, r) {
		return nil, ErrVerboten
	}
	alle, err := d.speicher.Reisen(ctx)
	if err != nil {
		return nil, err
	}
	h := append(fristhinweise(r, alle), privathinweise(r)...)
	e := r.Berechnung
	if r.Ausland() && e.VorsteuerSatz > 0 {
		h = append(h, "Auslandsreise: Aus Taggeld und Nächtigungsgeld wird keine Vorsteuer abgezogen, auch nicht aus dem Inlandsanteil.")
	}
	for _, x := range r.Belege {
		if x.Art == ArtVerpflegung && e.Taggeld > 0 {
			h = append(h, fmt.Sprintf("Beleg „%s“: Ein ersetztes Essen kürzt das steuerfreie Taggeld. Bitte prüfen, ob es im Tagesplan angehakt ist. Der Beleg zählt hier als steuerfrei.", x.Name))
		}
		if x.Fremd != nil && x.Fremd.VonHand() {
			h = append(h, fmt.Sprintf("Beleg „%s“: Der Kurs 1 € = %s %s ist von Hand eingetragen. Bitte mit dem Nachweis vergleichen, etwa der Kreditkartenabrechnung.", x.Name, x.Fremd.Kurs, x.Fremd.Waehrung))
		}
		for _, p := range x.Positionen {
			if w := p.Abweichung(); w < -2 || w > 2 {
				h = append(h, fmt.Sprintf("Beleg „%s“: Die eingetragene Umsatzsteuer %s passt nicht zu %s aus %s.", x.Name, p.Steuer, Prozent(p.Satz), p.Brutto))
			}
		}
	}
	return h, nil
}

// privathinweise nennt, was bei privaten Tagen von Hand zu prüfen ist.
func privathinweise(r Reise) []string {
	privat := r.Berechnung.PrivateTage()
	if len(privat) == 0 {
		return nil
	}
	h := []string{"Private Tage: " + r.privateTage() + ". Die Belege dürfen keine Kosten dieser Tage enthalten, etwa Hotelnächte. Auch private Umwege zählen nicht zu den Kilometern."}
	for _, b := range r.Belege {
		if slices.ContainsFunc(privat, func(t rules.Tag) bool { return t.Datum == b.Datum }) {
			h = append(h, fmt.Sprintf("Beleg „%s“ ist vom %s, einem privaten Tag.", b.Name, tagesdatum(b.Datum)))
		}
	}
	// Aufenthaltstage sind die Tage zwischen An- und Abreise, Wochenenden
	// zählen als neutral (LStR Rz 295). Feiertage kennt das Programm nicht.
	werktage, davon := 0, 0
	for i, t := range r.Berechnung.Tage {
		d, err := time.Parse(time.DateOnly, t.Datum)
		if i == 0 || i == len(r.Berechnung.Tage)-1 || err != nil || d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		werktage++
		if t.Privat {
			davon++
		}
	}
	if 2*davon > werktage {
		h = append(h, fmt.Sprintf("%d von %d Werktagen zwischen An- und Abreise sind privat, also mehr als die Hälfte. Die Fahrtkosten und das Taggeld für An- und Abreisetag sind dann möglicherweise nicht mehr voll dienstlich (LStR Rz 295c und 314a). Feiertage sind hier als Werktage gezählt.", davon, werktage))
	}
	return h
}

// Prozent schreibt einen Satz in Promille als "4,9 %".
func Prozent(promille int) string {
	if promille%10 == 0 {
		return fmt.Sprintf("%d %%", promille/10)
	}
	return fmt.Sprintf("%d,%d %%", promille/10, promille%10)
}

// einsatz sind die Tage an einem Ort.
type einsatz struct {
	ort, schluessel string
	tage            []time.Time
}

// einsaetze teilt die dienstlichen Reisetage auf die Orte auf. Orte werden nach Land und
// Schreibweise unterschieden.
func (r Reise) einsaetze() []einsatz {
	var l []einsatz
	privat := map[string]bool{}
	for _, t := range r.Berechnung.PrivateTage() {
		privat[t.Datum] = true
	}
	dazu := func(ort, land string, von, bis time.Time) {
		land, _, _ = strings.Cut(land, "-") // "DE-GRENZORT" liegt in DE
		s := land + "|" + strings.ToLower(strings.Join(strings.Fields(ort), " "))
		i := slices.IndexFunc(l, func(x einsatz) bool { return x.schluessel == s })
		if i < 0 {
			i = len(l)
			l = append(l, einsatz{ort: ort, schluessel: s})
		}
		for t := von.Truncate(24 * time.Hour); t.Before(bis); t = t.AddDate(0, 0, 1) {
			if !privat[t.Format(time.DateOnly)] {
				l[i].tage = append(l[i].tage, t)
			}
		}
	}
	von, ort, land := r.Von, r.Ziel, r.Land
	for _, w := range r.Weitere {
		dazu(ort, land, von, w.Ab)
		von, ort, land = w.Ab, w.Ort, w.Land
	}
	dazu(ort, land, von, r.Bis)
	return l
}

// fristhinweise vergleicht mit früheren Reisen derselben Person.
func fristhinweise(r Reise, alle []Reise) []string {
	frueher := map[string][]time.Time{}
	for _, x := range alle {
		if x.Inhaber.ID != r.Inhaber.ID || x.Nummer == r.Nummer || x.Stand.Entfallen() || !x.Von.Before(r.Von) {
			continue
		}
		for _, e := range x.einsaetze() {
			frueher[e.schluessel] = append(frueher[e.schluessel], e.tage...)
		}
	}
	var h []string
	for _, e := range r.einsaetze() {
		for _, f := range rules.Fristen(frueher[e.schluessel], e.tage) {
			ab, _ := time.Parse(time.DateOnly, f.Ab)
			tag := ab.Format("2.1.2006")
			davon := ""
			if f.Davor > 0 {
				davon = fmt.Sprintf(", davon %d auf früheren Reisen", f.Davor)
			}
			switch f.Art {
			case rules.Durchgehend:
				h = append(h, fmt.Sprintf("%s: %d Tage durchgehend oder wöchentlich%s. Die Grenze von 5 Tagen ist ab %s überschritten. Steuerfrei bleibt das Taggeld nur, wenn die tägliche Rückkehr nicht zumutbar ist (ab etwa 120 km) oder § 3 Abs. 1 Z 16b EStG gilt, etwa bei Kundenbesuchen.", e.ort, f.Tage, davon, tag))
			case rules.Unregelmaes:
				h = append(h, fmt.Sprintf("%s: %d Tage im Kalenderjahr%s. Die Grenze von 15 Tagen ist ab %s überschritten. Steuerfrei bleibt das Taggeld nur, wenn die tägliche Rückkehr nicht zumutbar ist (ab etwa 120 km) oder § 3 Abs. 1 Z 16b EStG gilt, etwa bei Kundenbesuchen.", e.ort, f.Tage, davon, tag))
			case rules.SechsMonate:
				h = append(h, fmt.Sprintf("%s: %d Tage in den letzten 24 Monaten%s. Die Grenze von 183 Tagen ist ab %s überschritten. Taggeld und pauschales Nächtigungsgeld sind dann steuerpflichtig, außer § 3 Abs. 1 Z 16b EStG gilt ohne Frist, etwa bei Außendienst.", e.ort, f.Tage, davon, tag))
			}
		}
	}
	return h
}

// SteuerSpeichern hält die Entscheidungen fest, solange die Abrechnung
// geprüft wird.
func (d *Dienst) SteuerSpeichern(ctx context.Context, b Benutzer, nr string, a Steuerangaben) error {
	r, err := d.erlaubt(ctx, b, nr, DarfEntscheiden)
	if err != nil {
		return err
	}
	a.Person = b.ID
	var teile []string
	if a.PflichtigAb == "" {
		if a.PflichtigNacht {
			return fehler("Bitte angeben, ab welchem Tag das Nächtigungsgeld steuerpflichtig ist.")
		}
	} else {
		if !slices.ContainsFunc(r.Berechnung.Tage, func(t rules.Tag) bool { return t.Datum == a.PflichtigAb }) {
			return fehler("Der Tag für die Steuerpflicht muss in der Reise liegen.")
		}
		tag, _ := time.Parse(time.DateOnly, a.PflichtigAb)
		t := "Taggeld"
		if a.PflichtigNacht {
			t += " und Nächtigungsgeld"
		}
		teile = append(teile, t+" ab "+tag.Format("2.1.2006")+" steuerpflichtig")
	}
	if a.PflichtigAb == "" && r.PflichtigAb != "" {
		teile = append(teile, "keine Frist überschritten")
	}
	geaendert := map[int64]*bool{}
	for _, x := range r.Belege {
		neu, da := a.Abzug[x.ID]
		if !da {
			continue
		}
		vorher := x.Abziehbar()
		// Was der Vorgabe entspricht, folgt ihr weiterhin.
		if neu != nil && *neu == (x.OhneAbzug() == "") {
			neu = nil
		}
		x.Abzug = neu
		geaendert[x.ID] = neu
		if x.Abziehbar() != vorher {
			wie := "ohne Vorsteuer"
			if x.Abziehbar() {
				wie = "mit Vorsteuer"
			}
			teile = append(teile, fmt.Sprintf("Beleg „%s“ %s", x.Name, wie))
		}
	}
	if len(geaendert) != len(a.Abzug) {
		return ErrNichtGefunden
	}
	a.Abzug = geaendert
	if len(teile) == 0 || (len(teile) == 1 && a.PflichtigAb != "" && a.PflichtigAb == r.PflichtigAb && a.PflichtigNacht == r.PflichtigNacht) {
		return nil // nichts geändert
	}
	a.Vermerk = strings.Join(teile, ", ")
	return d.speicher.SteuerSpeichern(ctx, nr, Eingereicht, a)
}

// Auswertung fasst die geprüften Reisen eines Monats zusammen.
type Auswertung struct {
	Reisen []Reise
	Steuer Steuer
}

// Auswertung liefert alle geprüften Reisen, die im Monat ("2027-01") enden,
// auch die eigenen: Ohne sie wären die Summen falsch.
func (d *Dienst) Auswertung(ctx context.Context, b Benutzer, monat string) (Auswertung, error) {
	if b.Rolle != Abrechner {
		return Auswertung{}, ErrVerboten
	}
	l, err := d.speicher.Reisen(ctx)
	if err != nil {
		return Auswertung{}, err
	}
	l = slices.DeleteFunc(l, func(r Reise) bool {
		return r.Stand != Geprueft && r.Stand != Bezahlt || r.Bis.Format("2006-01") != monat
	})
	var s []Steuer
	for _, r := range l {
		s = append(s, r.Steuer())
	}
	return Auswertung{l, Summiere(s)}, nil
}
