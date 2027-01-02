// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package rules berechnet Taggeld, Nächtigungsgeld und Kilometergeld.
// Es kennt weder Datenbank noch Oberfläche.
package rules

import (
	"fmt"
	"slices"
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
	Flug        Fahrt = "flug"
	Privatauto  Fahrt = "auto"
	Dienstwagen Fahrt = "dienst"
)

// Essen hält fest, welche Mahlzeiten an einem Tag gestellt wurden.
type Essen struct {
	Mittag bool
	Abend  bool
}

// Methode sagt, worauf sich die zwölf Zwölftel eines Taggelds beziehen.
type Methode string

const (
	Kalendertag Methode = "kalendertag"
	Stunden24   Methode = "24stunden"
)

// Inland ist der Schlüssel für Österreich.
const Inland = "AT"

// Land ist ein Land oder ein Ort mit eigenem Satz.
type Land struct {
	Schluessel string   `json:"schluessel"` // "DE", "DE-GRENZORT", ...
	Name       string   `json:"name"`
	Region     string   `json:"region"`
	Orte       []string `json:"orte"` // Städte, für die genau dieser Satz gilt
}

// Halt sagt, dass die Reise ab diesem Zeitpunkt in einem anderen Land
// weitergeht. Bei Flügen zählen Abflug und Landung im Inland.
type Halt struct {
	Ab   time.Time
	Land string // Schlüssel
}

// Anfrage enthält alles, wovon die Pauschalen abhängen.
type Anfrage struct {
	// Von und Bis sind Ortszeiten, abgelegt als UTC. Dadurch hat jeder
	// Kalendertag 24 Stunden, auch bei der Zeitumstellung.
	Von, Bis time.Time
	// Route sind die Länderwechsel. Die Reise beginnt im Inland, ohne
	// Einträge bleibt sie dort.
	Route []Halt
	Essen map[string]Essen // Schlüssel: "2027-01-18"
	// Privat sind die privaten Tage der Reise, Schlüssel wie bei Essen.
	Privat      map[string]bool
	Naechtigung Naechtigung
	Fahrt       Fahrt
	Kilometer   int
}

// Teil ist der Aufenthalt in einem Land an einem Kalendertag.
type Teil struct {
	Land   string
	Name   string
	VonMin int
	BisMin int
}

// Dauer liefert die Minuten des Aufenthalts.
func (t Teil) Dauer() int { return t.BisMin - t.VonMin }

// Anteil ist das Taggeld für ein Land. Satz und Betrag sind, was der
// Dienstgeber zahlt.
type Anteil struct {
	Land      string
	Name      string
	Zwoelftel int
	Satz      Cent // voller Tagessatz
	Abzug     Cent // für gestellte Essen
	Betrag    Cent // nach Abzug
	Pflichtig Cent `json:",omitempty"` // Teil des Betrags über der steuerfreien Grenze
}

// Tag ist ein Kalendertag der Reise. Bei der 24-Stunden-Methode bleiben
// Zwoelftel, Anteile und Betrag leer, gerechnet wird in Zeitraeume.
type Tag struct {
	Datum     string // "2027-01-18"
	VonMin    int    // Minuten seit Mitternacht
	BisMin    int
	Zwoelftel int
	Essen     Essen
	Privat    bool `json:",omitempty"` // kein Taggeld, für die Nacht danach kein Nächtigungsgeld
	Betrag    Cent
	Teile     []Teil   // fehlt bei Reisen aus älteren Versionen
	Anteile   []Anteil // ebenso
}

// Zeitraum sind bis zu 24 Stunden Inland oder Ausland. Er kann Lücken haben,
// wenn die Reise dazwischen auf der anderen Seite der Grenze war.
type Zeitraum struct {
	Von, Bis  time.Time
	Rest      bool // Inlandsanteil einer Auslandsreise, kein fester Zeitraum
	Zwoelftel int
	Anteile   []Anteil
	Betrag    Cent
}

// Nacht ist eine Nächtigung und der Satz, der dafür gilt.
type Nacht struct {
	Datum string // Tag, an dem die Nacht endet
	Land  string
	Name  string
	Satz  Cent
	// Pflichtig ist der Teil des Satzes über der steuerfreien Grenze.
	Pflichtig Cent `json:",omitempty"`
}

// Ergebnis ist die Berechnung einer ganzen Reise. Es wird mit der Reise
// gespeichert, damit sich spätere Satzänderungen nicht auf sie auswirken.
type Ergebnis struct {
	Methode     Methode
	Tage        []Tag
	Zeitraeume  []Zeitraum // nur bei der 24-Stunden-Methode
	Nachtliste  []Nacht
	Naechte     int  // wie Nachtliste ohne Nächte, die an privaten Tagen beginnen
	TagSatz     Cent // 0, wenn mehrere Sätze gelten
	NachtSatz   Cent // ebenso
	KMSatz      Cent
	Taggeld     Cent
	Naechtigung Cent
	Fahrt       Cent
	Hinweise    []string
	// VorsteuerSatz ist der Umsatzsteuersatz in Promille, der aus Taggeld und
	// Nächtigungsgeld herausgerechnet wird. 0 heißt: wird nicht abgezogen.
	VorsteuerSatz int `json:",omitempty"`
}

// PrivateTage liefert die privaten Tage der Reise.
func (e Ergebnis) PrivateTage() []Tag {
	return slices.DeleteFunc(slices.Clone(e.Tage), func(t Tag) bool { return !t.Privat })
}

// Pauschalen ist die Summe aller Beträge, die keinen Beleg brauchen.
func (e Ergebnis) Pauschalen() Cent { return e.Taggeld + e.Naechtigung + e.Fahrt }

// Regelwerk berechnet die Pauschalen einer Reise. Ein anderes Regelwerk
// (Kollektivvertrag, fremdes System) lässt sich hier
// einsetzen, ohne Oberfläche oder Speicherung zu ändern.
type Regelwerk interface {
	Berechne(Anfrage) (Ergebnis, error)
	// Laender nennt alle Länder mit Sätzen, das Inland zuerst.
	Laender() []Land
	// Steuersaetze nennt die Umsatzsteuersätze in Promille, die an einem Tag
	// ("2027-01-18") gelten, mit 0 beginnend.
	Steuersaetze(tag string) []int
}

// Eingabefehler ist ein Fehler, den die reisende Person selbst beheben kann.
type Eingabefehler struct{ Text string }

func (e Eingabefehler) Error() string { return e.Text }

// Dauer liefert die Reiseminuten des Tages.
func (t Tag) Dauer() int { return t.BisMin - t.VonMin }
