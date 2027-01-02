// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Projekt sagt, wofür eine Reise gemacht wird. Eine Reise hält die Bezeichnung
// fest, mit der sie beantragt wurde. Umbenennen und Sperren ändern sie nicht.
type Projekt struct {
	ID       int64
	Nummer   string // eindeutig, ohne Leerzeichen, ändert sich nie
	Name     string
	Gesperrt bool // für neue Reisen nicht mehr wählbar
	Reisen   int  // in jedem Stand, auch stornierte
}

// Bezeichnung ist der Text in der Auswahl und auf der Reise.
func (p Projekt) Bezeichnung() string { return p.Nummer + " " + p.Name }

var (
	// ErrVorhanden: Ein Projekt mit dieser Nummer gibt es schon.
	ErrVorhanden = errors.New("schon vorhanden")
	// ErrVerwendet: Zu dem Projekt gibt es Reisen.
	ErrVerwendet = errors.New("wird verwendet")
	// ErrKeinProjekt: Das Projekt fehlt oder ist nicht wählbar.
	ErrKeinProjekt = fehler("Bitte ein Projekt auswählen.")
)

const (
	maxProjektnummer = 20
	maxProjektname   = 100
)

// Projekte liefert Abrechnern alle Projekte, auch die gesperrten.
func (d *Dienst) Projekte(ctx context.Context, b Benutzer) ([]Projekt, error) {
	if b.Rolle != Abrechner {
		return nil, ErrVerboten
	}
	return d.speicher.Projekte(ctx)
}

// Projektauswahl liefert die Bezeichnungen für das Reiseformular. bisher ist
// das Projekt einer bestehenden Reise, es bleibt immer wählbar.
func (d *Dienst) Projektauswahl(ctx context.Context, bisher string) ([]string, error) {
	alle, err := d.speicher.Projekte(ctx)
	if err != nil {
		return nil, err
	}
	var l []string
	for _, p := range alle {
		if !p.Gesperrt {
			l = append(l, p.Bezeichnung())
		}
	}
	if bisher != "" && !slices.Contains(l, bisher) {
		l = slices.Insert(l, 0, bisher)
	}
	return l, nil
}

// ProjektAnlegen nimmt ein neues Projekt auf.
func (d *Dienst) ProjektAnlegen(ctx context.Context, b Benutzer, nummer, name string) error {
	if b.Rolle != Abrechner {
		return ErrVerboten
	}
	nummer = strings.TrimSpace(nummer)
	switch {
	case unlesbar(nummer):
		return errUnlesbar
	case nummer == "" || len(strings.Fields(nummer)) > 1 || utf8.RuneCountInString(nummer) > maxProjektnummer:
		return fehler(fmt.Sprintf("Bitte eine Nummer ohne Leerzeichen angeben, mit höchstens %d Zeichen.", maxProjektnummer))
	}
	name, err := projektname(name)
	if err != nil {
		return err
	}
	err = d.speicher.ProjektAnlegen(ctx, Projekt{Nummer: nummer, Name: name})
	if errors.Is(err, ErrVorhanden) {
		return fehler("Ein Projekt mit der Nummer " + nummer + " gibt es schon.")
	}
	return err
}

// ProjektUmbenennen ändert den Namen für künftige Reisen.
func (d *Dienst) ProjektUmbenennen(ctx context.Context, b Benutzer, id int64, name string) error {
	if b.Rolle != Abrechner {
		return ErrVerboten
	}
	name, err := projektname(name)
	if err != nil {
		return err
	}
	return d.speicher.ProjektUmbenennen(ctx, id, name)
}

// ProjektSperren nimmt ein Projekt aus der Auswahl oder gibt es wieder frei.
func (d *Dienst) ProjektSperren(ctx context.Context, b Benutzer, id int64, gesperrt bool) error {
	if b.Rolle != Abrechner {
		return ErrVerboten
	}
	return d.speicher.ProjektSperren(ctx, id, gesperrt)
}

// ProjektLoeschen entfernt ein Projekt, zu dem es keine Reise gibt.
func (d *Dienst) ProjektLoeschen(ctx context.Context, b Benutzer, id int64) error {
	if b.Rolle != Abrechner {
		return ErrVerboten
	}
	err := d.speicher.ProjektLoeschen(ctx, id)
	if errors.Is(err, ErrVerwendet) {
		return fehler("Zu diesem Projekt gibt es Reisen. Es lässt sich nur sperren.")
	}
	return err
}

// projektname prüft den Namen. Mehrfache Leerzeichen fallen weg, weil der
// Browser sie in einer Auswahlliste auch nicht überträgt.
func projektname(s string) (string, error) {
	if unlesbar(s) {
		return "", errUnlesbar
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || utf8.RuneCountInString(s) > maxProjektname {
		return "", fehler(fmt.Sprintf("Bitte einen Namen angeben, mit höchstens %d Zeichen.", maxProjektname))
	}
	return s, nil
}
