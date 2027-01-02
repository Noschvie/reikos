// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Noschvie/reikos/internal/rules"
)

// Dienst führt alle Schritte einer Reise aus. Er prüft Rechte und Eingaben,
// deshalb führt jeder Zugriff auf gespeicherte Reisen hier vorbei.
type Dienst struct {
	regeln    rules.Regelwerk
	speicher  Speicher
	meldungen *Meldungen // nil = keine E-Mails
	kurse     Kursquelle // nil = nur von Hand
}

// NeuerDienst verbindet Regelwerk und Speicher.
func NeuerDienst(r rules.Regelwerk, s Speicher) *Dienst { return &Dienst{regeln: r, speicher: s} }

func fehler(text string) error { return rules.Eingabefehler{Text: text} }

const maxEtappen = 10

// Laender liefert die auswählbaren Länder, das Inland zuerst.
func (d *Dienst) Laender() []rules.Land { return d.regeln.Laender() }

// Landname liefert die Bezeichnung zu einem Schlüssel.
func (d *Dienst) Landname(schluessel string) string {
	for _, l := range d.Laender() {
		if l.Schluessel == schluessel {
			return l.Name
		}
	}
	return schluessel
}

// Berechne rechnet einen Antrag durch, ohne ihn zu speichern.
func (d *Dienst) Berechne(a Antrag) (rules.Ergebnis, error) {
	if !slices.Contains([]rules.Fahrt{rules.Bahn, rules.Flug, rules.Privatauto, rules.Dienstwagen}, a.Fahrt) {
		return rules.Ergebnis{}, fehler("Bitte ein Verkehrsmittel auswählen.")
	}
	if !slices.Contains([]rules.Naechtigung{rules.Hotel, rules.Pauschale, rules.Gestellt}, a.Naechtigung) {
		return rules.Ergebnis{}, fehler("Bitte die Art der Nächtigung auswählen.")
	}
	r, err := route(a)
	if err != nil {
		return rules.Ergebnis{}, err
	}
	return d.regeln.Berechne(rules.Anfrage{
		Von: a.Von, Bis: a.Bis, Route: r, Essen: a.Essen, Privat: a.Privat,
		Naechtigung: a.Naechtigung, Fahrt: a.Fahrt, Kilometer: a.Kilometer,
	})
}

// route macht aus den Angaben zur Auslandsreise die Länderwechsel.
func route(a Antrag) ([]rules.Halt, error) {
	if a.Land == "" {
		return nil, fehler("Bitte das Land auswählen.")
	}
	if !a.Ausland() {
		return nil, nil
	}
	hin, zurueck := "den Grenzübertritt bei der Ausreise", "den Grenzübertritt bei der Einreise"
	if a.Fahrt == rules.Flug {
		hin, zurueck = "den Abflug in Österreich", "die Landung in Österreich"
	}
	if a.Ausreise.IsZero() {
		return nil, fehler("Bitte Datum und Uhrzeit für " + hin + " angeben.")
	}
	if a.Einreise.IsZero() {
		return nil, fehler("Bitte Datum und Uhrzeit für " + zurueck + " angeben.")
	}
	if len(a.Weitere) > maxEtappen {
		return nil, fehler(fmt.Sprintf("Höchstens %d weitere Orte sind möglich.", maxEtappen))
	}
	r := []rules.Halt{{Ab: a.Ausreise, Land: a.Land}}
	for _, e := range a.Weitere {
		if e.Ab.IsZero() || e.Land == "" {
			return nil, fehler("Bitte bei jedem weiteren Ort Land, Datum und Uhrzeit angeben.")
		}
		r = append(r, rules.Halt{Ab: e.Ab, Land: e.Land})
	}
	return append(r, rules.Halt{Ab: a.Einreise, Land: rules.Inland}), nil
}

// Beantrage prüft und speichert eine neue Reise. Die Berechnung wird mit
// gespeichert und ändert sich nur, wenn die reisende Person die Angaben ändert.
func (d *Dienst) Beantrage(ctx context.Context, b Benutzer, a Antrag) (string, error) {
	a, e, err := d.pruefeAntrag(ctx, a, "")
	if err != nil {
		return "", err
	}
	an, err := d.abrechner(ctx, b.ID)
	if err != nil {
		return "", err
	}
	r := Reise{Stand: Beantragt, Inhaber: b, Antrag: a, Berechnung: e}
	return d.speicher.Anlegen(ctx, r, func(nr string) []Nachricht {
		r.Nummer = nr
		return d.meldungAntrag(r, an)
	})
}

// pruefeAntrag prüft alle Angaben eines Antrags und rechnet ihn durch. bisher
// ist das Projekt einer bestehenden Reise, sonst leer.
func (d *Dienst) pruefeAntrag(ctx context.Context, a Antrag, bisher string) (Antrag, rules.Ergebnis, error) {
	e, err := d.Berechne(a)
	if err != nil {
		return a, e, err
	}
	if len(e.PrivateTage()) == len(e.Tage) {
		return a, e, fehler("Mindestens ein Tag der Reise muss dienstlich sein.")
	}
	projekte, err := d.Projektauswahl(ctx, bisher)
	if err != nil {
		return a, e, err
	}
	a.Zweck, a.Adresse, a.Ziel = strings.TrimSpace(a.Zweck), strings.TrimSpace(a.Adresse), strings.TrimSpace(a.Ziel)
	switch {
	case slices.ContainsFunc([]string{a.Ziel, a.Zweck, a.Adresse}, unlesbar):
		return a, e, errUnlesbar
	case a.Ziel == "" || zuLang(a.Ziel):
		return a, e, fehler("Bitte den Zielort angeben, mit höchstens 200 Zeichen.")
	case !slices.Contains(projekte, a.Projekt):
		return a, e, ErrKeinProjekt
	case a.Zweck == "":
		return a, e, fehler("Bitte den Reisezweck angeben.")
	case zuLang(a.Zweck) || zuLang(a.Adresse):
		return a, e, fehler("Reisezweck und Adresse dürfen höchstens 200 Zeichen haben.")
	case a.Ausland() && a.Adresse == "":
		return a, e, fehler("Bitte Name und Adresse am Zielort angeben.")
	}
	a, err = bereinige(a)
	return a, e, err
}

// bereinige prüft die weiteren Orte und entfernt, was nicht zur Art der Reise
// passt.
func bereinige(a Antrag) (Antrag, error) {
	a.Essen, a.Privat = nil, nil // stehen je Reisetag in der Berechnung
	if a.Fahrt != rules.Privatauto {
		a.Kilometer = 0
	}
	if !a.Ausland() {
		a.Adresse, a.Ausreise, a.Einreise, a.Weitere = "", time.Time{}, time.Time{}, nil
		return a, nil
	}
	a.Weitere = slices.Clone(a.Weitere)
	for i := range a.Weitere {
		w := &a.Weitere[i]
		if w.Ort = strings.TrimSpace(w.Ort); w.Ort == "" || zuLang(w.Ort) {
			return a, fehler("Bitte jeden weiteren Ort benennen, mit höchstens 200 Zeichen.")
		}
		if unlesbar(w.Ort) {
			return a, errUnlesbar
		}
	}
	return a, nil
}

func zuLang(s string) bool { return utf8.RuneCountInString(s) > 200 }

var errUnlesbar = fehler("Der Text enthält Zeichen, die sich nicht speichern lassen.")

// unlesbar erkennt, was PostgreSQL als Text ablehnt.
func unlesbar(s string) bool { return !utf8.ValidString(s) || strings.ContainsRune(s, 0) }

// Eigene liefert die Reisen der Person, die neueste zuerst.
func (d *Dienst) Eigene(ctx context.Context, b Benutzer) ([]Reise, error) {
	l, err := d.speicher.Reisen(ctx)
	return slices.DeleteFunc(l, func(r Reise) bool { return r.Inhaber.ID != b.ID }), err
}

// ZuBearbeiten liefert einem Abrechner die Reisen aller anderen. Was auf ihn
// wartet, steht vorne.
func (d *Dienst) ZuBearbeiten(ctx context.Context, b Benutzer) ([]Reise, error) {
	if b.Rolle != Abrechner {
		return nil, ErrVerboten
	}
	l, err := d.speicher.Reisen(ctx)
	if err != nil {
		return nil, err
	}
	l = slices.DeleteFunc(l, func(r Reise) bool { return r.Inhaber.ID == b.ID })
	rang := func(r Reise) int {
		if r.Stand == Beantragt || r.Stand == Eingereicht {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(l, func(x, y Reise) int { return rang(x) - rang(y) })
	return l, nil
}

// Reise liefert eine Reise samt Belegen und Verlauf. Fremde Reisen sehen nur
// Abrechner. Alle anderen erfahren nicht einmal, dass es sie gibt.
func (d *Dienst) Reise(ctx context.Context, b Benutzer, nr string) (Reise, error) {
	if unlesbar(nr) {
		return Reise{}, ErrNichtGefunden
	}
	r, err := d.speicher.Reise(ctx, nr)
	if err == nil && r.Inhaber.ID != b.ID && b.Rolle != Abrechner {
		err = ErrNichtGefunden
	}
	if err != nil {
		return Reise{}, err
	}
	return r, nil
}

// DarfBearbeiten: Anträge ändern und Belege erfassen darf nur die reisende Person.
func DarfBearbeiten(b Benutzer, r Reise) bool { return r.Inhaber.ID == b.ID }

// DarfEntscheiden: Genehmigen und prüfen dürfen nur Abrechner, und nie die
// eigene Reise (Vier-Augen-Prinzip).
func DarfEntscheiden(b Benutzer, r Reise) bool {
	return b.Rolle == Abrechner && r.Inhaber.ID != b.ID
}

// erlaubt liest die Reise und prüft ein Recht. Der Inhaber einer Reise ändert
// sich nie, das Ergebnis bleibt daher bis zum Schreiben gültig.
func (d *Dienst) erlaubt(ctx context.Context, b Benutzer, nr string, darf func(Benutzer, Reise) bool) (Reise, error) {
	r, err := d.Reise(ctx, b, nr)
	if err == nil && !darf(b, r) {
		err = ErrVerboten
	}
	return r, err
}

// Entscheidung ist ein Schritt, den ein Abrechner auslöst.
type Entscheidung string

const (
	Genehmigen   Entscheidung = "genehmigen"
	Ablehnen     Entscheidung = "ablehnen"
	Zurueckgeben Entscheidung = "zurueckgeben"
	Abschliessen Entscheidung = "abschliessen"
	// Wiederoeffnen nimmt eine abgeschlossene Prüfung zurück.
	Wiederoeffnen Entscheidung = "wiederoeffnen"
)

// Entscheide führt eine Entscheidung aus. Ablehnen, Zurückgeben und
// Wiederöffnen brauchen eine Begründung.
func (d *Dienst) Entscheide(ctx context.Context, b Benutzer, nr string, e Entscheidung, version int, bemerkung string) error {
	r, err := d.erlaubt(ctx, b, nr, DarfEntscheiden)
	if err != nil {
		return err
	}
	w := Wechsel{Version: version, Person: b.ID, Bemerkung: strings.TrimSpace(bemerkung)}
	switch e {
	case Genehmigen:
		w.Von, w.Nach = Beantragt, Genehmigt
	case Ablehnen:
		w.Von, w.Nach = Beantragt, Abgelehnt
	case Zurueckgeben:
		w.Von, w.Nach = Eingereicht, Genehmigt
	case Abschliessen:
		w.Von, w.Nach = Eingereicht, Geprueft
		if alt := r.bisherGeprueft(); alt != "" {
			w.Aenderungen = []Aenderung{{Feld: geprueft, Alt: alt, Neu: r.Erstattung().String()}}
		}
	case Wiederoeffnen:
		w.Von, w.Nach = Geprueft, Eingereicht
		w.Aenderungen = []Aenderung{{Feld: geprueft, Alt: r.Erstattung().String(), Neu: "offen"}}
	default:
		return ErrNichtGefunden
	}
	if (e == Ablehnen || e == Zurueckgeben || e == Wiederoeffnen) && w.Bemerkung == "" {
		return fehler("Bitte eine Bemerkung angeben, damit klar ist, was zu tun ist.")
	}
	return d.wechsle(ctx, r, w)
}

func pruefeBemerkung(s string) error {
	if unlesbar(s) {
		return errUnlesbar
	}
	if utf8.RuneCountInString(s) > 1000 {
		return fehler("Die Bemerkung darf höchstens 1000 Zeichen haben.")
	}
	return nil
}

// ReicheEin übergibt die Abrechnung zur Prüfung, auf Wunsch mit einer
// Bemerkung. Danach sind Angaben und Belege gesperrt. Warten noch Fotos auf
// Angaben, geht es nicht, sonst fielen diese Kosten unbemerkt weg.
func (d *Dienst) ReicheEin(ctx context.Context, b Benutzer, nr string, version int, bemerkung string) error {
	r, err := d.erlaubt(ctx, b, nr, DarfBearbeiten)
	if err != nil {
		return err
	}
	if r.Stand == Genehmigt && len(r.Fotos) > 0 {
		return fehler("Zu Dateien vom Handy fehlen noch die Angaben. Bitte ergänzen oder die Dateien löschen.")
	}
	return d.wechsle(ctx, r, Wechsel{Von: Genehmigt, Nach: Eingereicht, Version: version, Person: b.ID, Bemerkung: bemerkung, OhneFotos: true})
}

// ZieheZurueck nimmt einen Antrag vor der Genehmigung zurück, auf Wunsch mit
// einer Bemerkung. Er lässt sich später geändert neu senden.
func (d *Dienst) ZieheZurueck(ctx context.Context, b Benutzer, nr string, version int, bemerkung string) error {
	r, err := d.erlaubt(ctx, b, nr, DarfBearbeiten)
	if err != nil {
		return err
	}
	return d.wechsle(ctx, r, Wechsel{Von: Beantragt, Nach: Zurueckgezogen, Version: version, Person: b.ID, Bemerkung: bemerkung})
}

// Storniere beendet eine genehmigte Reise, die nicht stattfindet. Mit Belegen
// geht das nicht, sonst fielen angefallene Kosten unbemerkt weg.
func (d *Dienst) Storniere(ctx context.Context, b Benutzer, nr string, version int, grund string) error {
	r, err := d.erlaubt(ctx, b, nr, DarfBearbeiten)
	switch {
	case err != nil:
		return err
	case r.Stand != Genehmigt:
		return ErrStand
	case len(r.Belege)+len(r.Fotos) > 0:
		return fehler("Zu dieser Reise gibt es Belege. Zum Stornieren bitte zuerst die Belege löschen.")
	case strings.TrimSpace(grund) == "":
		return fehler("Bitte angeben, warum die Reise entfällt.")
	}
	return d.wechsle(ctx, r, Wechsel{Von: Genehmigt, Nach: Storniert, Version: version, Person: b.ID, Bemerkung: grund, OhneBelege: true, OhneFotos: true})
}

// wechsle prüft die Bemerkung, verfasst die E-Mails und führt den Schritt aus.
func (d *Dienst) wechsle(ctx context.Context, r Reise, w Wechsel) (err error) {
	w.Bemerkung = strings.TrimSpace(w.Bemerkung)
	if err := pruefeBemerkung(w.Bemerkung); err != nil {
		return err
	}
	if w.Nachrichten, err = d.meldungenZu(ctx, r, w); err != nil {
		return err
	}
	return d.speicher.Wechsle(ctx, r.Nummer, w)
}

const maxPositionen = 6

// pruefeBeleg prüft die Angaben und ergänzt Bezeichnung und Summe. Die
// Steuer jeder Position steht schon fest. Fremde Währung rechnet es um.
func (d *Dienst) pruefeBeleg(ctx context.Context, b *Beleg, r Reise) error {
	k, ok := kategorie(b.Art)
	if !ok {
		return fehler("Bitte die Art des Belegs auswählen.")
	}
	if b.Name = strings.TrimSpace(b.Name); b.Name == "" {
		b.Name = k.Name
	}
	switch {
	case unlesbar(b.Name):
		return errUnlesbar
	case zuLang(b.Name):
		return fehler("Die Bezeichnung darf höchstens 200 Zeichen haben.")
	}
	tag, err := time.Parse(time.DateOnly, b.Datum)
	if err != nil {
		return fehler("Bitte das Datum des Belegs angeben.")
	}
	if tag.Before(r.Von.AddDate(-1, 0, 0)) || tag.After(r.Bis.AddDate(1, 0, 0)) {
		return fehler("Das Datum des Belegs liegt mehr als ein Jahr neben der Reise.")
	}
	if err := d.rechneUm(ctx, b, r, tag); err != nil {
		return err
	}
	if len(b.Positionen) == 0 || len(b.Positionen) > maxPositionen {
		return fehler(fmt.Sprintf("Ein Beleg braucht 1 bis %d Beträge.", maxPositionen))
	}
	b.Positionen = slices.Clone(b.Positionen)
	saetze := d.Steuersaetze(b.Datum)
	b.Betrag = 0
	for i := range b.Positionen {
		p := &b.Positionen[i]
		if b.Ausland {
			p.Satz, p.Steuer = 0, 0
		}
		switch {
		case p.Brutto <= 0:
			return fehler("Der Betrag muss größer als null sein.")
		case !slices.Contains(saetze, p.Satz):
			return fehler(fmt.Sprintf("Der Umsatzsteuersatz galt am %s nicht. Bitte einen anderen auswählen.", tag.Format("2.1.2006")))
		case p.Satz == 0 && p.Steuer != 0:
			return fehler("Bei 0 % kann keine Umsatzsteuer enthalten sein.")
		case p.Steuer < 0 || p.Steuer >= p.Brutto:
			return fehler("Die Umsatzsteuer muss kleiner als der Betrag sein.")
		}
		b.Betrag += p.Brutto
	}
	return nil
}

// Steuersaetze nennt die Umsatzsteuersätze in Promille, die an einem Tag gelten.
func (d *Dienst) Steuersaetze(tag string) []int { return d.regeln.Steuersaetze(tag) }

// BelegHinzufuegen speichert einen Beleg samt Datei.
func (d *Dienst) BelegHinzufuegen(ctx context.Context, wer Benutzer, nr string, b Beleg, datei []byte) (int64, error) {
	r, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten)
	if err != nil {
		return 0, err
	}
	b.ID = 0
	if b.Typ, err = dateityp(datei); err != nil {
		return 0, err
	}
	if err := d.pruefeBeleg(ctx, &b, r); err != nil {
		return 0, err
	}
	return d.speicher.BelegAnlegen(ctx, nr, belegvermerk(r, wer, nil, &b), b, datei)
}

// BelegAendern ändert die Angaben zu einem Beleg, nicht die Datei.
func (d *Dienst) BelegAendern(ctx context.Context, wer Benutzer, nr string, b Beleg) error {
	r, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten)
	if err != nil {
		return err
	}
	if err := d.pruefeBeleg(ctx, &b, r); err != nil {
		return err
	}
	alt, err := r.beleg(b.ID)
	if err != nil {
		return err
	}
	return d.speicher.BelegAendern(ctx, nr, belegvermerk(r, wer, alt, &b), b)
}

// BelegLoeschen entfernt einen Beleg, solange die Reise nicht eingereicht ist.
func (d *Dienst) BelegLoeschen(ctx context.Context, wer Benutzer, nr string, id int64) error {
	r, err := d.erlaubt(ctx, wer, nr, DarfBearbeiten)
	if err != nil {
		return err
	}
	alt, err := r.beleg(id)
	if err != nil {
		return err
	}
	return d.speicher.BelegLoeschen(ctx, nr, belegvermerk(r, wer, alt, nil), id)
}

// beleg sucht einen Beleg dieser Reise. Außerhalb der Erfassung gilt ErrStand,
// auch wenn es den Beleg nicht gibt.
func (r Reise) beleg(id int64) (*Beleg, error) {
	if r.Stand != Genehmigt {
		return nil, ErrStand
	}
	i := slices.IndexFunc(r.Belege, func(b Beleg) bool { return b.ID == id })
	if i < 0 {
		return nil, ErrNichtGefunden
	}
	return &r.Belege[i], nil
}

// BelegDatei liefert das Belegbild an alle, die die Reise sehen dürfen.
func (d *Dienst) BelegDatei(ctx context.Context, wer Benutzer, nr string, id int64) (string, []byte, error) {
	if _, err := d.Reise(ctx, wer, nr); err != nil {
		return "", nil, err
	}
	return d.speicher.BelegDatei(ctx, nr, id)
}
