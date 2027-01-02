// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package rules

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

const (
	tagFormat    = "2006-01-02"
	maxReisetage = 30   // ab dem 31. Tag gelten Regeln, die hier fehlen
	maxKilometer = 5000 // fängt Tippfehler ab

	stunde = 60
	tagMin = 24 * stunde

	// Angenommene Essenszeiten. Sie entscheiden nur, ob ein gestelltes Essen
	// zum Inland oder zum Ausland und in welche 24 Stunden es gehört.
	mittagMin = 12 * stunde
	abendMin  = 19 * stunde
)

//go:embed rates.json
var saetzeDatei []byte

type satz struct {
	Ab     string `json:"ab"`
	Tag    Cent   `json:"tag"`
	Nacht  Cent   `json:"nacht"`
	Cent   Cent   `json:"cent"`
	Quelle string `json:"quelle"`
}

type ustSatz struct {
	Ab       string `json:"ab"`
	Bis      string `json:"bis"` // letzter Tag, leer = gilt weiter
	Promille int    `json:"promille"`
	Quelle   string `json:"quelle"`
}

type quelle struct {
	Titel     string `json:"titel"`
	URL       string `json:"url"`
	Abgerufen string `json:"abgerufen"`
}

type landsaetze struct {
	Land
	Saetze []satz `json:"saetze"`
}

// Oesterreich rechnet nach den Lohnsteuerrichtlinien 2002, Rz 722 bis 729,
// und § 25d der Reisegebührenvorschrift. Was dort offen bleibt, ist an der
// jeweiligen Stelle als Annahme gekennzeichnet.
type Oesterreich struct {
	methode Methode
	zahlung Zahlung
	daten   struct {
		Quellen map[string]quelle `json:"quellen"`
		Laender []landsaetze      `json:"laender"`
		KMPkw   []satz            `json:"km_pkw"`
		USt     []ustSatz         `json:"umsatzsteuer"`
	}
	index map[string]landsaetze
}

// NeuOesterreich lädt die mitgelieferten Sätze.
func NeuOesterreich(m Methode) (*Oesterreich, error) { return ausJSON(saetzeDatei, m) }

func ausJSON(b []byte, m Methode) (*Oesterreich, error) {
	if m != Kalendertag && m != Stunden24 {
		return nil, fmt.Errorf("unbekannte Taggeldmethode %q, möglich sind %q und %q", m, Kalendertag, Stunden24)
	}
	o := &Oesterreich{methode: m, index: map[string]landsaetze{}}
	if err := json.Unmarshal(b, &o.daten); err != nil {
		return nil, fmt.Errorf("rates.json: %w", err)
	}
	for _, l := range o.daten.Laender {
		if _, doppelt := o.index[l.Schluessel]; doppelt {
			return nil, fmt.Errorf("rates.json: %s steht doppelt", l.Schluessel)
		}
		o.index[l.Schluessel] = l
	}
	return o, nil
}

// Laender erfüllt Regelwerk.
func (o *Oesterreich) Laender() []Land {
	l := make([]Land, len(o.daten.Laender))
	for i, x := range o.daten.Laender {
		l[i] = x.Land
	}
	return l
}

// gueltig sucht den Satz mit dem spätesten Beginn, der am Tag schon gilt.
func gueltig(liste []satz, tag string) (satz, bool) {
	var treffer satz
	ok := false
	for _, s := range liste {
		if s.Ab <= tag && (!ok || s.Ab > treffer.Ab) {
			treffer, ok = s, true
		}
	}
	return treffer, ok
}

// runde teilt kaufmännisch gerundet.
func runde(zaehler, nenner int64) Cent { return Cent((2*zaehler + nenner) / (2 * nenner)) }

// stueck ist ein Aufenthalt in einem Land, in Minuten ab Mitternacht des
// ersten Reisetags.
type stueck struct {
	land     string
	von, bis int
}

func (s stueck) dauer() int { return s.bis - s.von }

func summe(l []stueck) (n int) {
	for _, s := range l {
		n += s.dauer()
	}
	return n
}

// schneide liefert, was von der Reise zwischen von und bis liegt.
func schneide(l []stueck, von, bis int) []stueck {
	var r []stueck
	for _, s := range l {
		s.von, s.bis = max(s.von, von), min(s.bis, bis)
		if s.von < s.bis {
			r = append(r, s)
		}
	}
	return r
}

// landUm liefert das Land zu einer Minute, die in der Reise liegt.
func landUm(l []stueck, m int) string {
	for _, s := range l {
		if m < s.bis {
			return s.land
		}
	}
	return l[len(l)-1].land
}

// essen ist ein gestelltes Essen mit seinem angenommenen Zeitpunkt.
type essen struct {
	um   int
	land string
}

// zwoelftel zählt je vollen 24 Stunden zwölf und je angefangener Stunde des
// Rests eines, dort höchstens zwölf.
func zwoelftel(minuten int) int {
	return minuten/tagMin*12 + min(12, (minuten%tagMin+stunde-1)/stunde)
}

// Berechne erfüllt Regelwerk.
func (o *Oesterreich) Berechne(a Anfrage) (Ergebnis, error) {
	e := Ergebnis{Methode: o.methode}
	if o.zahlung.Vorsteuer {
		e.VorsteuerSatz = vorsteuerPauschal
	}
	if a.Von.IsZero() || a.Bis.IsZero() {
		return e, Eingabefehler{"Bitte Datum und Uhrzeit für Abfahrt und Rückkehr angeben."}
	}
	if !a.Bis.After(a.Von) {
		return e, Eingabefehler{"Die Rückkehr muss nach der Abfahrt liegen."}
	}
	start := a.Von.Truncate(24 * time.Hour)
	if a.Bis.After(start.AddDate(0, 0, maxReisetage)) {
		return e, Eingabefehler{fmt.Sprintf("Diese Version rechnet höchstens %d Reisetage.", maxReisetage)}
	}
	weg, err := o.weg(a, start)
	if err != nil {
		return e, err
	}
	gerechnet := o.ohneKurzeAufenthalte(weg, &e)
	r := rechnung{o: o, start: start}

	lang := summe(weg) > 3*stunde
	var gestellt []essen
	var dienstlich []stueck // gerechnet ohne private Tage
	for i, d := 0, start; d.Before(a.Bis); i, d = i+1, d.AddDate(0, 0, 1) {
		am := schneide(gerechnet, i*tagMin, (i+1)*tagMin)
		t := Tag{Datum: d.Format(tagFormat), VonMin: am[0].von - i*tagMin, BisMin: am[len(am)-1].bis - i*tagMin, Essen: a.Essen[d.Format(tagFormat)], Privat: a.Privat[d.Format(tagFormat)]}
		if t.Privat {
			t.Essen = Essen{}
		} else {
			dienstlich = append(dienstlich, am...)
		}
		for _, s := range schneide(weg, i*tagMin, (i+1)*tagMin) {
			t.Teile = append(t.Teile, Teil{s.land, o.index[s.land].Name, s.von - i*tagMin, s.bis - i*tagMin})
		}
		var heute []essen
		for _, x := range []struct {
			ja bool
			um int
		}{{t.Essen.Mittag, mittagMin}, {t.Essen.Abend, abendMin}} {
			if x.ja {
				um := min(max(i*tagMin+x.um, am[0].von), am[len(am)-1].bis-1)
				heute = append(heute, essen{um, landUm(am, um)})
			}
		}
		gestellt = append(gestellt, heute...)

		if o.methode == Kalendertag && !t.Privat {
			if lang {
				t.Zwoelftel = zwoelftel(summe(am))
			}
			inland, ausland := trenne(am)
			// Das Ausland geht vor, dem Inland bleibt der Rest auf die
			// Zwölftel des Tages (LStR Rz 726 und 728).
			f := min(t.Zwoelftel, zwoelftel(summe(ausland)))
			t.Anteile = append(r.anteile(inland, t.Zwoelftel-f, heute), r.anteile(ausland, f, heute)...)
			for _, x := range t.Anteile {
				t.Betrag += x.Betrag
			}
			e.Taggeld += t.Betrag
		}
		e.Tage = append(e.Tage, t)
		// Eine Nacht gehört zu dem Tag, an dem sie beginnt (Annahme).
		if i > 0 && !e.Tage[i-1].Privat {
			r.nacht(&e, gerechnet, i, a.Naechtigung)
		}
	}
	if o.methode == Stunden24 {
		// Auf private Tage entfallen keine Zwölftel, und die 24 Stunden laufen
		// an ihnen nicht weiter (Annahme).
		r.zeitraeume(&e, dienstlich, lang, gestellt)
	}
	if r.err != nil {
		return Ergebnis{}, r.err
	}
	e.TagSatz = einheitlich(r.tagsaetze)
	e.NachtSatz = einheitlich(r.nachtsaetze)

	if a.Fahrt == Privatauto {
		if a.Kilometer < 1 || a.Kilometer > maxKilometer {
			return Ergebnis{}, Eingabefehler{fmt.Sprintf("Bitte die Kilometer angeben (1 bis %d).", maxKilometer)}
		}
		s, ok := gueltig(o.daten.KMPkw, e.Tage[0].Datum)
		if !ok {
			return Ergebnis{}, Eingabefehler{"Für diesen Zeitraum ist kein Kilometergeld hinterlegt."}
		}
		e.KMSatz = s.Cent
		e.Fahrt = s.Cent * Cent(a.Kilometer)
	}
	return e, nil
}

// weg prüft die Länderwechsel und macht daraus lückenlose Aufenthalte.
func (o *Oesterreich) weg(a Anfrage, start time.Time) ([]stueck, error) {
	minute := func(t time.Time) int { return int(t.Sub(start) / time.Minute) }
	jetzt := stueck{land: Inland, von: minute(a.Von)}
	var l []stueck
	letzter := a.Von
	for _, h := range a.Route {
		land, ok := o.index[h.Land]
		if !ok {
			return nil, Eingabefehler{"Bitte ein Land auswählen, für das Sätze hinterlegt sind."}
		}
		wechsel := fmt.Sprintf("Der Wechsel nach %s (%s)", land.Name, h.Ab.Format("2.1., 15:04"))
		switch {
		case h.Ab.Before(a.Von):
			return nil, Eingabefehler{wechsel + " liegt vor der Abfahrt."}
		case h.Ab.After(a.Bis):
			return nil, Eingabefehler{wechsel + " liegt nach der Rückkehr."}
		case h.Ab.Before(letzter):
			return nil, Eingabefehler{wechsel + " liegt vor dem Wechsel davor."}
		}
		letzter = h.Ab
		if jetzt.bis = minute(h.Ab); jetzt.von < jetzt.bis {
			l = append(l, jetzt)
		}
		jetzt = stueck{land: h.Land, von: minute(h.Ab)}
	}
	if jetzt.bis = minute(a.Bis); jetzt.von < jetzt.bis {
		l = append(l, jetzt)
	}
	return l, nil
}

// ohneKurzeAufenthalte rechnet Auslandsaufenthalte bis drei Stunden zum
// Inland (LStR Rz 726). Mehrere Länder ohne Heimkehr dazwischen zählen dabei
// zusammen (Annahme).
func (o *Oesterreich) ohneKurzeAufenthalte(weg []stueck, e *Ergebnis) []stueck {
	l := slices.Clone(weg)
	for i := 0; i < len(l); {
		j := i
		for j < len(l) && l[j].land != Inland {
			j++
		}
		if n := summe(l[i:j]); n > 0 && n <= 3*stunde {
			e.Hinweise = append(e.Hinweise, fmt.Sprintf("Der Aufenthalt im Ausland (%s) dauert höchstens drei Stunden. Dafür gilt der Inlandssatz.", o.index[l[i].land].Name))
			for k := i; k < j; k++ {
				l[k].land = Inland
			}
		}
		i = j + 1
	}
	return l
}

func trenne(l []stueck) (inland, ausland []stueck) {
	for _, s := range l {
		if s.land == Inland {
			inland = append(inland, s)
		} else {
			ausland = append(ausland, s)
		}
	}
	return inland, ausland
}

// rechnung sammelt, welche Sätze eine Reise verwendet.
type rechnung struct {
	o                      *Oesterreich
	start                  time.Time
	tagsaetze, nachtsaetze []Cent
	err                    error
}

func (r *rechnung) satz(land string, tag int) satz {
	s, ok := gueltig(r.o.index[land].Saetze, r.start.AddDate(0, 0, tag).Format(tagFormat))
	if !ok && r.err == nil {
		r.err = Eingabefehler{"Für diesen Zeitraum sind keine Sätze hinterlegt."}
	}
	return s
}

// einheitlich liefert den Satz, wenn überall derselbe gilt, sonst null.
func einheitlich(l []Cent) Cent {
	if len(l) == 0 || slices.Min(l) != slices.Max(l) {
		return 0
	}
	return l[0]
}

// anteile verteilt z Zwölftel auf die Länder in l, entweder nur Inland oder
// nur Ausland, und zieht gestellte Essen ab.
func (r *rechnung) anteile(l []stueck, z int, gestellt []essen) []Anteil {
	if z == 0 {
		return nil
	}
	var laender []string
	var minuten []int
	for _, s := range l {
		i := slices.Index(laender, s.land)
		if i < 0 {
			i = len(laender)
			laender, minuten = append(laender, s.land), append(minuten, 0)
		}
		minuten[i] += s.dauer()
	}
	inland := laender[0] == Inland
	n := 0
	for _, x := range gestellt {
		if (x.land == Inland) == inland {
			n++
		}
	}
	var erg []Anteil
	for i, zw := range verteile(z, minuten) {
		if zw == 0 {
			continue
		}
		s := r.satz(laender[i], l[0].von/tagMin)
		x := Anteil{Land: laender[i], Name: r.o.index[laender[i]].Name, Zwoelftel: zw, Satz: r.o.zahlung.tagsatz(s.Tag, inland)}
		r.tagsaetze = append(r.tagsaetze, x.Satz)
		gekuerzt := n
		if r.o.zahlung.EssenUngekuerzt {
			gekuerzt = 0
		}
		x.Betrag = taggeld(x.Satz, zw, gekuerzt, inland)
		x.Abzug = taggeld(x.Satz, zw, 0, inland) - x.Betrag
		// Was über dem steuerfreien Betrag liegt, ist Arbeitslohn (Rz 722).
		// Verglichen wird je Tag oder Zeitraum und je Land.
		x.Pflichtig = max(0, x.Betrag-taggeld(s.Tag, zw, n, inland))
		erg = append(erg, x)
	}
	return erg
}

// taggeld rechnet z Zwölftel eines Tagessatzes abzüglich gestellter Essen.
func taggeld(satz Cent, z, essen int, inland bool) Cent {
	voll := runde(int64(satz)*int64(z), 12)
	switch {
	case inland:
		// Rz 724: je Essen die Hälfte des vollen Tagessatzes, nie unter null.
		// Dass das auch für angebrochene Tage gilt, ist eine Annahme.
		return max(0, voll-Cent(essen)*runde(int64(satz), 2))
	case essen >= 2:
		// Rz 729: Ein Essen kürzt nicht, bei zweien bleibt ein Drittel.
		return runde(int64(satz)*int64(z), 36)
	}
	return voll
}

// verteile teilt z im Verhältnis der Minuten auf, ganze Zwölftel, größter
// Rest zuerst. Für mehrere Tätigkeitsländer an einem Tag nennen die
// Richtlinien keine Regel, das ist daher eine Annahme.
func verteile(z int, minuten []int) []int {
	gesamt := 0
	for _, m := range minuten {
		gesamt += m
	}
	erg, rest, offen := make([]int, len(minuten)), make([]int, len(minuten)), z
	for i, m := range minuten {
		erg[i], rest[i] = z*m/gesamt, z*m%gesamt
		offen -= erg[i]
	}
	for ; offen > 0; offen-- {
		i := slices.Index(rest, slices.Max(rest))
		erg[i]++
		rest[i] = -1
	}
	return erg
}

// nacht zählt die Nacht, die am Reisetag i endet. Es gilt das Land, in dem
// der größte Teil der Nacht liegt (§ 25d Abs. 4 RGV), gerechnet von 22 bis 6
// Uhr. Bei Gleichstand gilt das spätere.
func (r *rechnung) nacht(e *Ergebnis, l []stueck, i int, art Naechtigung) {
	var land string
	laengste := 0
	dauer := map[string]int{}
	for _, s := range schneide(l, i*tagMin-2*stunde, i*tagMin+6*stunde) {
		dauer[s.land] += s.dauer()
		if dauer[s.land] >= laengste {
			land, laengste = s.land, dauer[s.land]
		}
	}
	s := r.satz(land, i)
	zahlt := r.o.zahlung.nachtsatz(s.Nacht, land == Inland)
	r.nachtsaetze = append(r.nachtsaetze, zahlt)
	e.Naechte++
	e.Nachtliste = append(e.Nachtliste, Nacht{e.Tage[i].Datum, land, r.o.index[land].Name, zahlt, max(0, zahlt-s.Nacht)})
	if art == Pauschale {
		e.Naechtigung += zahlt
	}
}

// zeitraeume rechnet nach der 24-Stunden-Methode. Wie im Beispiel zu Rz 726
// laufen die 24 Stunden im Ausland ab dem Grenzübertritt, und dem Inland
// bleibt, was von den Zwölfteln der ganzen Reise übrig ist.
func (r *rechnung) zeitraeume(e *Ergebnis, l []stueck, lang bool, gestellt []essen) {
	if !lang {
		return
	}
	inland, ausland := trenne(l)
	f := zwoelftel(summe(ausland))
	r.fenster(e, inland, zwoelftel(summe(l))-f, gestellt)
	for i := range e.Zeitraeume {
		e.Zeitraeume[i].Rest = len(ausland) > 0
	}
	r.fenster(e, ausland, f, gestellt)
	slices.SortStableFunc(e.Zeitraeume, func(a, b Zeitraum) int { return a.Von.Compare(b.Von) })
}

// fenster teilt die Aufenthalte in Zeiträume zu 24 Stunden.
func (r *rechnung) fenster(e *Ergebnis, l []stueck, offen int, gestellt []essen) {
	for len(l) > 0 && offen > 0 {
		var f []stueck
		frei := tagMin
		for frei > 0 && len(l) > 0 {
			s := l[0]
			if s.dauer() <= frei {
				l = l[1:]
			} else {
				s.bis = s.von + frei
				l = slices.Clone(l)
				l[0].von = s.bis
			}
			frei -= s.dauer()
			f = append(f, s)
		}
		var drin []essen
		for _, x := range gestellt {
			if slices.ContainsFunc(f, func(s stueck) bool { return s.von <= x.um && x.um < s.bis }) {
				drin = append(drin, x)
			}
		}
		uhr := func(m int) time.Time { return r.start.Add(time.Duration(m) * time.Minute) }
		z := Zeitraum{Von: uhr(f[0].von), Bis: uhr(f[len(f)-1].bis), Zwoelftel: min(offen, zwoelftel(summe(f)))}
		offen -= z.Zwoelftel
		z.Anteile = r.anteile(f, z.Zwoelftel, drin)
		for _, x := range z.Anteile {
			z.Betrag += x.Betrag
		}
		e.Taggeld += z.Betrag
		e.Zeitraeume = append(e.Zeitraeume, z)
	}
}
