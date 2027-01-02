// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
)

// Nachricht ist eine E-Mail an eine Adresse. Der Speicher legt sie in derselben
// Transaktion ab wie den Schritt, den sie meldet.
type Nachricht struct{ An, Betreff, Text string }

// Meldungen stellt ein, wer E-Mails bekommt.
type Meldungen struct {
	// Adresse der Anwendung für Links, z. B. "https://reisen.example.com".
	Adresse string
	// Abrechnung ist ein gemeinsames Postfach. Ist es leer, geht die E-Mail an
	// alle Abrechner.
	Abrechnung string
	// A1 bekommt die Angaben für die A1-Bescheinigung, leer = niemand.
	A1 string
}

// Melde schaltet E-Mails ein. Ohne diesen Aufruf entstehen keine.
func (d *Dienst) Melde(m Meldungen) { d.meldungen = &m }

// a1Laender: EU, EWR, Schweiz und Vereinigtes Königreich. Österreich fehlt,
// dort gilt ohnehin die eigene Sozialversicherung.
var a1Laender = strings.Fields("BE BG CH CY CZ DE DK EE ES FI FR GB GR HR HU IE IS IT LI LT LU LV MT NL NO PL PT RO SE SI SK")

// BrauchtA1 sagt, ob die Person in einem Land arbeitet, für das es die
// A1-Bescheinigung gibt.
func (a Antrag) BrauchtA1() bool {
	a1 := func(land string) bool {
		staat, _, _ := strings.Cut(land, "-") // "DE-GRENZORT"
		return slices.Contains(a1Laender, staat)
	}
	return a1(a.Land) || slices.ContainsFunc(a.Weitere, func(e Etappe) bool { return a1(e.Land) })
}

// abrechner liefert die Adressen für alles, was zu genehmigen oder zu prüfen
// ist. Die eigene Reise bearbeitet niemand selbst.
func (d *Dienst) abrechner(ctx context.Context, inhaber int64) ([]string, error) {
	if d.meldungen == nil {
		return nil, nil
	}
	if d.meldungen.Abrechnung != "" {
		return []string{d.meldungen.Abrechnung}, nil
	}
	l, err := d.speicher.Abrechner(ctx)
	var an []string
	for _, b := range l {
		if b.ID != inhaber {
			an = append(an, b.Email)
		}
	}
	return an, err
}

// meldungAntrag geht an die Abrechner, wenn ein Antrag gesendet wird.
func (d *Dienst) meldungAntrag(r Reise, an []string) []Nachricht {
	return d.verfasse(an, "Reise zu genehmigen", "Ein Antrag wartet auf die Genehmigung.", r, "")
}

// meldungen verfasst die E-Mails zu einem Wechsel des Stands. r ist die Reise
// vor dem Wechsel.
func (d *Dienst) meldungenZu(ctx context.Context, r Reise, w Wechsel) ([]Nachricht, error) {
	if d.meldungen == nil {
		return nil, nil
	}
	person := []string{r.Inhaber.Email}
	switch {
	case w.Nach == Eingereicht && w.Von == Geprueft:
		return d.verfasse(person, "Abrechnung wieder geöffnet", "Deine geprüfte Abrechnung wird noch einmal geprüft. Du musst nur etwas tun, wenn du sie zurückbekommst.", r, w.Bemerkung), nil
	case w.Nach == Eingereicht:
		an, err := d.abrechner(ctx, r.Inhaber.ID)
		return d.verfasse(an, "Abrechnung zu prüfen", "Eine Abrechnung wartet auf die Prüfung.", r, w.Bemerkung), err
	case w.Nach == Genehmigt && w.Von == Beantragt:
		l := d.verfasse(person, "Reise genehmigt", "Deine Reise ist genehmigt. Bitte reiche die Abrechnung danach spätestens am "+r.Einreichfrist().Format("2.1.2006")+" ein.", r, w.Bemerkung)
		if r.BrauchtA1() {
			l = append(l, d.meldungA1("A1-Bescheinigung nötig", "Für diese genehmigte Reise braucht es eine A1-Bescheinigung.", r)...)
		}
		return l, nil
	case w.Nach == Genehmigt:
		return d.verfasse(person, "Abrechnung zurückgegeben", "Bitte ergänze deine Abrechnung und reiche sie noch einmal ein.", r, w.Bemerkung), nil
	case w.Nach == Abgelehnt:
		return d.verfasse(person, "Reise abgelehnt", "Dein Antrag ist abgelehnt. Du kannst ihn überarbeiten und erneut senden.", r, w.Bemerkung), nil
	case w.Nach == Geprueft:
		return d.verfasse(person, "Abrechnung geprüft", "Deine Abrechnung ist geprüft. Erstattung: "+r.Erstattung().String(), r, w.Bemerkung), nil
	case w.Nach == Storniert && r.BrauchtA1():
		return d.meldungA1("A1-Bescheinigung nicht mehr nötig", "Diese Reise findet nicht statt.", r), nil
	}
	return nil, nil
}

// meldungGeaendert berichtigt die A1-Meldung, wenn sich bei einer genehmigten
// Reise Tage oder Orte ändern. Ist sie vorbei, kommt das zu spät.
func (d *Dienst) meldungGeaendert(alt, neu Reise, jetzt time.Time) []Nachricht {
	if alt.Stand != Genehmigt || !alt.BrauchtA1() && !neu.BrauchtA1() || neu.Bis.Before(jetzt) || d.a1Angaben(alt) == d.a1Angaben(neu) {
		return nil
	}
	if !neu.BrauchtA1() {
		return d.meldungA1("A1-Bescheinigung nicht mehr nötig", "Bei dieser Reise haben sich die Orte geändert.", neu)
	}
	return d.meldungA1("A1-Bescheinigung: Angaben geändert", "Bei dieser genehmigten Reise haben sich Tage oder Orte geändert. Es gelten die Angaben unten.", neu)
}

func (d *Dienst) meldungA1(betreff, satz string, r Reise) []Nachricht {
	if d.meldungen == nil || d.meldungen.A1 == "" {
		return nil
	}
	// Ohne Link: Die Stelle hat meist keinen Zugang zu reikos.
	return []Nachricht{{An: d.meldungen.A1, Betreff: d.betreff(betreff, r), Text: satz + "\n\n" + d.a1Angaben(r) + fuss}}
}

func (d *Dienst) a1Angaben(r Reise) string {
	t := fmt.Sprintf("Person: %s\nReise: %s\nZeitraum: %s\nOrt: %s (%s)\nName und Adresse am Zielort: %s\n",
		r.Inhaber.Name, r.Nummer, r.tage(), r.Ziel, d.Landname(r.Land), r.Adresse)
	if p := r.privateTage(); p != "" {
		t += "Davon privat: " + p + "\n"
	}
	for _, w := range r.Weitere {
		t += fmt.Sprintf("Weiterer Ort: %s (%s) ab %s\n", w.Ort, d.Landname(w.Land), w.Ab.Format("2.1.2006"))
	}
	return t
}

const fuss = "\nDiese Nachricht hat reikos automatisch verschickt.\n"

func (d *Dienst) betreff(was string, r Reise) string {
	return fmt.Sprintf("%s: %s, %s, %s (%s)", was, r.Inhaber.Name, r.Ziel, r.tage(), r.Nummer)
}

// verfasse schreibt dieselbe Nachricht an jede bekannte Adresse.
func (d *Dienst) verfasse(an []string, betreff, satz string, r Reise, bemerkung string) []Nachricht {
	t := satz + "\n\n"
	if bemerkung != "" {
		t += "Bemerkung: " + bemerkung + "\n\n"
	}
	ort := r.Ziel
	if r.Land != rules.Inland {
		ort += " (" + d.Landname(r.Land) + ")"
	}
	t += fmt.Sprintf("Person: %s\nReise: %s, %s\nZeitraum: %s\nZweck: %s\n", r.Inhaber.Name, r.Nummer, ort, r.tage(), r.Zweck)
	if p := r.privateTage(); p != "" {
		t += "Davon privat: " + p + "\n"
	}
	var l []Nachricht
	for _, a := range an {
		if a == "" {
			continue
		}
		if len(l) == 0 && d.meldungen.Adresse != "" {
			t += "\n" + d.meldungen.Adresse + "/reisen/" + url.PathEscape(r.Nummer) + "\n"
		}
		l = append(l, Nachricht{An: a, Betreff: d.betreff(betreff, r), Text: t + fuss})
	}
	return l
}

// tage nennt die Reisetage, z. B. "25.1.2027 bis 27.1.2027".
func (r Reise) tage() string {
	von, bis := r.Von.Format("2.1.2006"), r.Bis.Format("2.1.2006")
	if von == bis {
		return von
	}
	return von + " bis " + bis
}
