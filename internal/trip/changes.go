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

// Aenderung ist ein geändertes Feld im Verlauf. Die Werte sind so
// festgehalten, wie sie damals angezeigt wurden. Leer heißt: keine Angabe.
type Aenderung struct {
	Feld string `json:"feld"`
	Alt  string `json:"alt"`
	Neu  string `json:"neu"`
	// Beleg unterscheidet Belege mit gleicher Bezeichnung, 0 = Angabe zur Reise.
	Beleg int64 `json:"beleg,omitempty"`
}

// Vermerk begleitet eine Änderung. Gespeichert wird nur, wenn Stand und Version
// noch stimmen. Gibt es Änderungen oder einen neuen Stand, kommt in derselben
// Transaktion ein Eintrag in den Verlauf.
type Vermerk struct {
	Stand       Stand
	Nach        Stand // neuer Stand, leer = unverändert
	Version     int   // Länge des Verlaufs, wie in Wechsel
	Person      int64
	Aenderungen []Aenderung
	Nachrichten []Nachricht
}

// Auswahl ist ein wählbarer Wert mit seiner Bezeichnung.
type Auswahl struct{ Wert, Name string }

// Fahrten und Naechtigungen in der Reihenfolge der Auswahl.
var (
	Fahrten       = []Auswahl{{string(rules.Bahn), "Bahn"}, {string(rules.Flug), "Flug"}, {string(rules.Privatauto), "Privatauto"}, {string(rules.Dienstwagen), "Dienstwagen"}}
	Naechtigungen = []Auswahl{{string(rules.Hotel), "Hotel mit Beleg"}, {string(rules.Pauschale), "Pauschale"}, {string(rules.Gestellt), "Quartier gestellt"}}
)

func bezeichnung(l []Auswahl, wert string) string {
	i := slices.IndexFunc(l, func(a Auswahl) bool { return a.Wert == wert })
	if i < 0 {
		return wert
	}
	return l[i].Name
}

// Angaben liefert die Eingaben zur Reise samt gestellten Essen und privaten
// Tagen, als Vorlage für eine Änderung.
func (r Reise) Angaben() Antrag {
	a := r.Antrag
	a.Weitere = slices.Clone(a.Weitere)
	a.Essen, a.Privat = map[string]rules.Essen{}, map[string]bool{}
	for _, t := range r.Berechnung.Tage {
		if t.Essen != (rules.Essen{}) {
			a.Essen[t.Datum] = t.Essen
		}
		if t.Privat {
			a.Privat[t.Datum] = true
		}
	}
	return a
}

// Aendere speichert neue Angaben und rechnet neu. Vor der Genehmigung lässt
// sich alles ändern. Ein abgelehnter oder zurückgezogener Antrag wird dabei neu
// gesendet. Nach der Genehmigung geht es darum, wie die Reise tatsächlich
// verlaufen ist: Ziel, Projekt und Zweck bleiben, wie sie genehmigt wurden.
func (d *Dienst) Aendere(ctx context.Context, b Benutzer, nr string, a Antrag, version int) error {
	r, err := d.erlaubt(ctx, b, nr, DarfBearbeiten)
	if err != nil {
		return err
	}
	if !r.Stand.Aenderbar() || len(r.Verlauf) != version {
		return ErrStand
	}
	if r.Stand == Genehmigt {
		a.Ziel, a.Land, a.Projekt, a.Zweck, a.Adresse = r.Ziel, r.Land, r.Projekt, r.Zweck, r.Adresse
	}
	a, e, err := d.pruefeAntrag(ctx, a, r.Projekt)
	if err != nil {
		return err
	}
	neu := r
	neu.Antrag, neu.Berechnung = a, e
	l := d.unterschiede(r, neu)
	v := Vermerk{Stand: r.Stand, Version: version, Person: b.ID}
	if r.Stand.Ueberarbeitbar() {
		v.Nach = Beantragt
	}
	if len(l) == 0 && v.Nach == "" {
		return nil // auch nicht neu rechnen, die Einstellungen können andere sein
	}
	if x, y := r.Berechnung.Pauschalen(), e.Pauschalen(); x != y {
		l = append(l, Aenderung{Feld: "Pauschalen", Alt: x.String(), Neu: y.String()})
	}
	if r.PflichtigAb != "" && !slices.ContainsFunc(e.Tage, func(t rules.Tag) bool { return t.Datum == r.PflichtigAb }) {
		// Der Tag liegt nicht mehr in der Reise, der Abrechner entscheidet neu.
		l = append(l, Aenderung{Feld: "Steuerpflichtig ab", Alt: tagesdatum(r.PflichtigAb)})
		neu.PflichtigAb, neu.PflichtigNacht = "", false
	}
	v.Aenderungen = l
	if v.Nach == Beantragt {
		an, err := d.abrechner(ctx, r.Inhaber.ID)
		if err != nil {
			return err
		}
		v.Nachrichten = d.meldungAntrag(neu, an)
	} else {
		v.Nachrichten = d.meldungGeaendert(r, neu, time.Now())
	}
	return d.speicher.ReiseAendern(ctx, neu, v)
}

// unterschiede vergleicht die Angaben zweier Fassungen einer Reise.
func (d *Dienst) unterschiede(alt, neu Reise) []Aenderung {
	zeit := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format("2.1.2006, 15:04")
	}
	felder := func(r Reise) []Aenderung {
		var orte, essen []string
		for _, w := range r.Weitere {
			orte = append(orte, fmt.Sprintf("%s (%s) ab %s", w.Ort, d.Landname(w.Land), zeit(w.Ab)))
		}
		for _, t := range r.Berechnung.Tage {
			var l []string
			if t.Essen.Mittag {
				l = append(l, "Mittag")
			}
			if t.Essen.Abend {
				l = append(l, "Abend")
			}
			if len(l) > 0 {
				essen = append(essen, tagesdatum(t.Datum)+" "+strings.Join(l, " und "))
			}
		}
		km := ""
		if r.Antrag.Fahrt == rules.Privatauto {
			km = fmt.Sprintf("%d km", r.Kilometer)
		}
		return []Aenderung{
			{Feld: "Ziel", Neu: fmt.Sprintf("%s (%s)", r.Ziel, d.Landname(r.Land))},
			{Feld: "Projekt", Neu: r.Projekt},
			{Feld: "Reisezweck", Neu: r.Zweck},
			{Feld: "Adresse am Zielort", Neu: r.Adresse},
			{Feld: "Abfahrt", Neu: zeit(r.Von)},
			{Feld: "Rückkehr", Neu: zeit(r.Bis)},
			{Feld: "Ausreise", Neu: zeit(r.Ausreise)},
			{Feld: "Weitere Orte", Neu: strings.Join(orte, "; ")},
			{Feld: "Einreise", Neu: zeit(r.Einreise)},
			{Feld: "Verkehrsmittel", Neu: bezeichnung(Fahrten, string(r.Antrag.Fahrt))},
			{Feld: "Kilometer", Neu: km},
			{Feld: "Nächtigung", Neu: bezeichnung(Naechtigungen, string(r.Antrag.Naechtigung))},
			{Feld: "Gestellte Essen", Neu: strings.Join(essen, ", ")},
			{Feld: "Private Tage", Neu: r.privateTage()},
		}
	}
	var l []Aenderung
	vorher := felder(alt)
	for i, f := range felder(neu) {
		if f.Alt = vorher[i].Neu; f.Alt != f.Neu {
			l = append(l, f)
		}
	}
	return l
}

// privateTage zählt die privaten Tage auf, leer heißt keine.
func (r Reise) privateTage() string {
	var l []string
	for _, t := range r.Berechnung.PrivateTage() {
		l = append(l, tagesdatum(t.Datum))
	}
	return strings.Join(l, ", ")
}

func tagesdatum(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return t.Format("2.1.2006")
}

// geprueft ist das Feld für die Erstattung, wie sie zuletzt geprüft wurde.
const geprueft = "Geprüfte Erstattung"

// bisherGeprueft ist die Erstattung vor dem letzten Wiederöffnen, sonst leer.
func (r Reise) bisherGeprueft() string {
	alt := ""
	for i, e := range r.Verlauf {
		if i > 0 && r.Verlauf[i-1].Nach == Geprueft && e.Nach == Eingereicht {
			for _, a := range e.Aenderungen {
				alt = a.Alt
			}
		}
	}
	return alt
}

// WiederGeoeffnet sagt, ob die Abrechnung schon einmal fertig geprüft war.
func (r Reise) WiederGeoeffnet() bool { return r.Stand == Eingereicht && r.bisherGeprueft() != "" }

// Geaendert fasst zusammen, was sich seit der letzten Entscheidung geändert
// hat, also seit der Genehmigung, seit der abgeschlossenen Prüfung oder,
// solange ein Antrag wartet, seit der Ablehnung: je Feld der erste alte und der letzte neue Wert.
// Was wieder auf dem alten Wert steht, fehlt.
func (r Reise) Geaendert() []Aenderung {
	ab := 0
	for i, e := range r.Verlauf {
		if e.Nach == Abgelehnt || e.Nach == Geprueft || e.Nach == Genehmigt && i > 0 && r.Verlauf[i-1].Nach == Beantragt {
			ab = i + 1
		}
	}
	if ab == 0 && r.Stand == Beantragt {
		return nil // noch nichts entschieden
	}
	var l []Aenderung
	for _, e := range r.Verlauf[ab:] {
		for _, a := range e.Aenderungen {
			i := slices.IndexFunc(l, func(x Aenderung) bool {
				return x.Beleg == a.Beleg && (a.Beleg != 0 || x.Feld == a.Feld)
			})
			if i < 0 {
				l = append(l, a)
				continue
			}
			l[i].Feld, l[i].Neu = a.Feld, a.Neu
		}
	}
	return slices.DeleteFunc(l, func(a Aenderung) bool { return a.Alt == a.Neu })
}

// belegvermerk beschreibt eine Änderung an einem Beleg. Vor dem ersten
// Einreichen sind Belege ein Entwurf und kommen nicht in den Verlauf.
func belegvermerk(r Reise, wer Benutzer, alt, neu *Beleg) Vermerk {
	v := Vermerk{Stand: Genehmigt, Version: len(r.Verlauf), Person: wer.ID}
	if !slices.ContainsFunc(r.Verlauf, func(e Eintrag) bool { return e.Nach == Eingereicht }) {
		return v
	}
	a := Aenderung{Alt: alt.kurz(), Neu: neu.kurz()}
	if a.Alt == a.Neu {
		return v
	}
	b := cmp.Or(neu, alt)
	a.Feld = fmt.Sprintf("Beleg „%s“", b.Name)
	if alt != nil {
		a.Beleg = alt.ID
	}
	v.Aenderungen = []Aenderung{a}
	return v
}

// kurz nennt alle Angaben zu einem Beleg in einer Zeile.
func (b *Beleg) kurz() string {
	if b == nil {
		return ""
	}
	k, _ := kategorie(b.Art)
	teile := []string{b.Name}
	if k.Name != b.Name {
		teile = append(teile, k.Name)
	}
	if b.Datum != "" {
		teile = append(teile, tagesdatum(b.Datum))
	}
	if b.Ausland {
		teile = append(teile, "ausländisch")
	}
	if b.Fremd != nil {
		teile = append(teile, fmt.Sprintf("%s (%s)", b.Fremd.Summe(), b.Fremd.Kurstext()))
	}
	for _, p := range b.Positionen {
		s := p.Brutto.String()
		if !b.Ausland {
			s += fmt.Sprintf(" (%s, USt %s)", Prozent(p.Satz), p.Steuer)
		}
		teile = append(teile, s)
	}
	return strings.Join(teile, ", ")
}
