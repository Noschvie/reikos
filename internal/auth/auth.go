// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package auth stellt fest, wer die Anwendung benutzt, und verwaltet
// die Sitzungen. Woher die Person kommt (LDAP, später OIDC), ist gekapselt:
// Jeder Weg liefert eine Person und ruft Starte auf.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Noschvie/reikos/internal/trip"
)

// Dauer ist die Gültigkeit einer Sitzung ab der Anmeldung.
const Dauer = 12 * time.Hour

const (
	maxVersuche = 10
	sperrdauer  = 5 * time.Minute
)

var (
	// ErrFalsch gilt für unbekannte Namen und falsche Passwörter gleichermaßen.
	ErrFalsch = errors.New("Benutzername oder Passwort ist falsch")
	// ErrKeinZugang: Das Konto stimmt, gehört aber zu keiner Gruppe von reikos.
	ErrKeinZugang = errors.New("kein Zugang zu reikos")
	// ErrGesperrt: zu viele Fehlversuche.
	ErrGesperrt = errors.New("zu viele Versuche")
	// ErrKeineSitzung: nicht angemeldet oder abgelaufen.
	ErrKeineSitzung = errors.New("keine gültige Sitzung")
)

// Person ist das Ergebnis einer erfolgreichen Anmeldung.
type Person struct {
	Anbieter string // z. B. "ldap"
	// Kennung ist beim Anbieter eindeutig und ändert sich nie. Weder
	// E-Mail-Adresse noch Name eignen sich dafür.
	Kennung string
	Name    string
	Email   string // für Benachrichtigungen, leer = keine
	Rolle   trip.Rolle
}

// Pruefer prüft Benutzername und Passwort. Er liefert ErrFalsch oder
// ErrKeinZugang, jeder andere Fehler gilt als Störung.
type Pruefer interface {
	Pruefe(ctx context.Context, benutzername, passwort string) (Person, error)
}

// Speicher hält Benutzer und Sitzungen. Von Sitzungen kennt er nur den
// Hashwert, nicht den Schlüssel im Cookie.
type Speicher interface {
	// BenutzerSpeichern legt die Person an oder aktualisiert Name, E-Mail und Rolle.
	BenutzerSpeichern(ctx context.Context, p Person) (trip.Benutzer, error)
	SitzungAnlegen(ctx context.Context, schluessel [32]byte, benutzer int64, jetzt, ablauf time.Time) error
	// Sitzung liefert ErrKeineSitzung, wenn es sie nicht gibt oder sie abgelaufen ist.
	Sitzung(ctx context.Context, schluessel [32]byte, jetzt time.Time) (trip.Benutzer, error)
	SitzungLoeschen(ctx context.Context, schluessel [32]byte) error
}

// Dienst meldet an und ab.
type Dienst struct {
	pruefer  Pruefer
	speicher Speicher
	jetzt    func() time.Time

	mu       sync.Mutex
	versuche map[string]*zaehler
}

type zaehler struct {
	anzahl int
	bis    time.Time
}

// NeuerDienst verbindet Prüfer und Speicher.
func NeuerDienst(p Pruefer, s Speicher) *Dienst {
	return &Dienst{pruefer: p, speicher: s, jetzt: time.Now, versuche: map[string]*zaehler{}}
}

// Anmelden prüft das Passwort und beginnt eine Sitzung.
func (d *Dienst) Anmelden(ctx context.Context, benutzername, passwort string) (string, trip.Benutzer, error) {
	benutzername = strings.TrimSpace(benutzername)
	// Ein leeres Passwort gilt bei LDAP als anonyme Anmeldung und hätte Erfolg.
	if benutzername == "" || passwort == "" || len(benutzername) > 100 || len(passwort) > 1000 {
		return "", trip.Benutzer{}, ErrFalsch
	}
	name := strings.ToLower(benutzername)
	if !d.zaehle(name) {
		return "", trip.Benutzer{}, ErrGesperrt
	}
	p, err := d.pruefer.Pruefe(ctx, benutzername, passwort)
	if !errors.Is(err, ErrFalsch) {
		d.mu.Lock()
		delete(d.versuche, name)
		d.mu.Unlock()
	}
	if err != nil {
		return "", trip.Benutzer{}, err
	}
	return d.Starte(ctx, p)
}

// zaehle vermerkt einen Versuch und sagt, ob er noch erlaubt ist.
func (d *Dienst) zaehle(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	jetzt := d.jetzt()
	for n, z := range d.versuche {
		if !jetzt.Before(z.bis) {
			delete(d.versuche, n)
		}
	}
	z := d.versuche[name]
	if z == nil {
		z = &zaehler{bis: jetzt.Add(sperrdauer)}
		d.versuche[name] = z
	}
	z.anzahl++
	return z.anzahl <= maxVersuche
}

// Starte beginnt eine Sitzung für eine bereits geprüfte Person und liefert
// den Schlüssel für das Cookie. Hier schließt später auch OIDC an.
func (d *Dienst) Starte(ctx context.Context, p Person) (string, trip.Benutzer, error) {
	if p.Anbieter == "" || p.Kennung == "" || !p.Rolle.Gueltig() {
		return "", trip.Benutzer{}, errors.New("Anmeldung ohne feste Kennung oder Rolle")
	}
	b, err := d.speicher.BenutzerSpeichern(ctx, p)
	if err != nil {
		return "", b, err
	}
	schluessel := rand.Text() + rand.Text()
	jetzt := d.jetzt()
	return schluessel, b, d.speicher.SitzungAnlegen(ctx, sha256.Sum256([]byte(schluessel)), b.ID, jetzt, jetzt.Add(Dauer))
}

// Benutzer liefert die Person zu einem Schlüssel aus dem Cookie.
func (d *Dienst) Benutzer(ctx context.Context, schluessel string) (trip.Benutzer, error) {
	return d.speicher.Sitzung(ctx, sha256.Sum256([]byte(schluessel)), d.jetzt())
}

// Abmelden beendet die Sitzung auch auf dem Server.
func (d *Dienst) Abmelden(ctx context.Context, schluessel string) error {
	return d.speicher.SitzungLoeschen(ctx, sha256.Sum256([]byte(schluessel)))
}
