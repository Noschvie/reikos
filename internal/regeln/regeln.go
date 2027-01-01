// Package regeln berechnet Taggeld, Nächtigungsgeld und Kilometergeld.
// Es kennt weder Datenbank noch Oberfläche.
package regeln

import (
	"fmt"
	"strings"
	"time"
)

// Cent ist ein Geldbetrag in Eurocent. Gerechnet wird nur mit ganzen Zahlen.
type Cent int64

// String liefert die österreichische Schreibweise, z. B. "1.234,50 €".
func (c Cent) String() string {
	vz := ""
	if c < 0 {
		vz, c = "-", -c
	}
	ganz := fmt.Sprint(int64(c) / 100)
	var b strings.Builder
	for i, r := range ganz {
		if i > 0 && (len(ganz)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s%s,%02d €", vz, b.String(), int64(c)%100)
}

// Naechtigung sagt, wie eine Übernachtung abgegolten wird.
type Naechtigung string

const (
	Hotel     Naechtigung = "hotel"    // Ersatz laut Beleg, keine Pauschale
	Pauschale Naechtigung = "pauschal" // Nächtigungsgeld
	Gestellt  Naechtigung = "gestellt" // Quartier gestellt, kein Ersatz
)

// Fahrt ist das gewählte Verkehrsmittel.
type Fahrt string

const (
	Bahn        Fahrt = "bahn"
	Privatauto  Fahrt = "auto"
	Dienstwagen Fahrt = "dienst"
)

// Essen hält fest, welche Mahlzeiten an einem Tag gestellt wurden.
type Essen struct {
	Mittag bool
	Abend  bool
}

// Anfrage enthält alles, wovon die Pauschalen abhängen.
type Anfrage struct {
	Land string // "AT", "DE", ...
	// Von und Bis sind Ortszeiten, abgelegt als UTC. Dadurch hat jeder
	// Kalendertag 24 Stunden, auch bei der Zeitumstellung.
	Von, Bis    time.Time
	Essen       map[string]Essen // Schlüssel: "2027-01-18"
	Naechtigung Naechtigung
	Fahrt       Fahrt
	Kilometer   int
}

// Tag ist die nachvollziehbare Berechnung eines Kalendertags.
type Tag struct {
	Datum     string // "2027-01-18"
	VonMin    int    // Minuten seit Mitternacht
	BisMin    int
	Zwoelftel int
	Essen     Essen
	Betrag    Cent
}

// Ergebnis ist die Berechnung einer ganzen Reise. Es wird mit der Reise
// gespeichert, damit sich spätere Satzänderungen nicht auf sie auswirken.
type Ergebnis struct {
	Tage        []Tag
	Naechte     int
	TagSatz     Cent // Satz am ersten Reisetag
	NachtSatz   Cent
	KMSatz      Cent
	Taggeld     Cent
	Naechtigung Cent
	Fahrt       Cent
}

// Pauschalen ist die Summe aller Beträge, die keinen Beleg brauchen.
func (e Ergebnis) Pauschalen() Cent { return e.Taggeld + e.Naechtigung + e.Fahrt }

// Regelwerk berechnet die Pauschalen einer Reise. Ein anderes Regelwerk
// (24-Stunden-Methode, Kollektivvertrag, fremdes System) lässt sich hier
// einsetzen, ohne Oberfläche oder Speicherung zu ändern.
type Regelwerk interface {
	Berechne(Anfrage) (Ergebnis, error)
}

// Eingabefehler ist ein Fehler, den die reisende Person selbst beheben kann.
type Eingabefehler struct{ Text string }

func (e Eingabefehler) Error() string { return e.Text }

// Dauer liefert die Reiseminuten des Tages.
func (t Tag) Dauer() int { return t.BisMin - t.VonMin }
