// Package reise enthält den Ablauf einer Reise: anlegen, genehmigen, Belege
// erfassen, einreichen. Gerechnet wird über regeln.Regelwerk, gespeichert
// über Speicher.
package reise

import (
	"context"
	"errors"
	"time"

	"github.com/Noschvie/reikos/internal/regeln"
)

// Stand ist der Bearbeitungsstand einer Reise.
type Stand string

const (
	Beantragt   Stand = "beantragt"
	Genehmigt   Stand = "genehmigt"
	Eingereicht Stand = "eingereicht"
	Bezahlt     Stand = "bezahlt" // in dieser Version nur in den Beispieldaten
)

var (
	// ErrNichtGefunden: Reise oder Beleg gibt es nicht.
	ErrNichtGefunden = errors.New("nicht gefunden")
	// ErrStand: Der Schritt passt nicht zum aktuellen Stand der Reise.
	ErrStand = errors.New("im aktuellen Stand der Reise nicht möglich")
)

// Ziel ist ein auswählbarer Zielort.
type Ziel struct {
	Ort       string
	Land      string
	LandName  string
	Kilometer int // Vorschlag für hin und zurück ab Wien
}

// Ausland sagt, ob eine A1-Bescheinigung nötig ist.
func (z Ziel) Ausland() bool { return z.Land != "AT" }

// Ziele und Projekte sind Beispieldaten.
var (
	Ziele = []Ziel{
		{"Graz", "AT", "Österreich", 400},
		{"Linz", "AT", "Österreich", 370},
		{"Salzburg", "AT", "Österreich", 590},
		{"München", "DE", "Deutschland", 870},
	}
	Projekte = []string{"2041 Kundenportal", "1007 Vertrieb", "1003 Weiterbildung"}
)

// Antrag sind die Eingaben beim Anlegen einer Reise.
type Antrag struct {
	Ziel        string
	Projekt     string
	Zweck       string
	Adresse     string // nur bei Auslandsreisen, für die A1-Bescheinigung
	Von, Bis    time.Time
	Fahrt       regeln.Fahrt
	Kilometer   int
	Naechtigung regeln.Naechtigung
	Essen       map[string]regeln.Essen
}

// Reise ist eine gespeicherte Reise samt ihrer festgehaltenen Berechnung.
type Reise struct {
	Nummer string
	Stand  Stand
	Antrag
	Berechnung regeln.Ergebnis
	Belege     []Beleg // ohne Dateiinhalt
}

// Erstattung ist die Summe aus Pauschalen und Belegen.
func (r Reise) Erstattung() regeln.Cent { return r.Berechnung.Pauschalen() + r.Belegsumme() }

// Belegsumme zählt alle Belege zusammen.
func (r Reise) Belegsumme() regeln.Cent {
	var s regeln.Cent
	for _, b := range r.Belege {
		s += b.Betrag
	}
	return s
}

// Fehlende nennt Belege, die nach den Angaben zur Reise zu erwarten wären.
func (r Reise) Fehlende() []string {
	hat := map[Art]bool{}
	for _, b := range r.Belege {
		hat[b.Art] = true
	}
	var f []string
	if r.Antrag.Naechtigung == regeln.Hotel && r.Berechnung.Naechte > 0 && !hat[ArtHotel] {
		f = append(f, "Hotelrechnung")
	}
	if r.Antrag.Fahrt == regeln.Bahn && !hat[ArtBahn] {
		f = append(f, "Bahnticket")
	}
	return f
}

// Art ist die Kategorie eines Belegs.
type Art string

const (
	ArtHotel    Art = "hotel"
	ArtBahn     Art = "bahn"
	ArtTaxi     Art = "taxi"
	ArtSonstige Art = "sonstige"
)

// Arten in der Reihenfolge der Auswahl, mit ihren Bezeichnungen.
var Arten = []struct {
	Art  Art
	Name string
}{{ArtHotel, "Hotel"}, {ArtBahn, "Bahnticket"}, {ArtTaxi, "Taxi"}, {ArtSonstige, "Sonstiges"}}

// Steuersaetze sind die wählbaren Umsatzsteuersätze in Prozent.
var Steuersaetze = []int{0, 10, 13, 20}

// Beleg ist ein Beleg ohne seinen Dateiinhalt.
type Beleg struct {
	ID     int64
	Art    Art
	Name   string
	Betrag regeln.Cent
	Steuer int // Umsatzsteuersatz in Prozent
	Typ    string
}

// Umsatzsteuer rechnet die enthaltene Umsatzsteuer heraus.
func (b Beleg) Umsatzsteuer() regeln.Cent {
	n := int64(100 + b.Steuer)
	return regeln.Cent((2*int64(b.Betrag)*int64(b.Steuer) + n) / (2 * n))
}

// Speicher legt Reisen ab. Änderungen an Belegen und am Stand prüfen den
// erwarteten Stand in derselben Datenbankanweisung und liefern sonst ErrStand.
type Speicher interface {
	Reisen(ctx context.Context) ([]Reise, error)
	Reise(ctx context.Context, nummer string) (Reise, error)
	// Anlegen vergibt die nächste freie Nummer im Jahr des Reisebeginns,
	// wenn r.Nummer leer ist.
	Anlegen(ctx context.Context, r Reise) (nummer string, err error)
	SetzeStand(ctx context.Context, nummer string, von, nach Stand) error

	BelegAnlegen(ctx context.Context, nummer string, erlaubt Stand, b Beleg, datei []byte) (int64, error)
	BelegAendern(ctx context.Context, nummer string, erlaubt Stand, b Beleg) error
	BelegLoeschen(ctx context.Context, nummer string, erlaubt Stand, id int64) error
	BelegDatei(ctx context.Context, nummer string, id int64) (typ string, datei []byte, err error)
}
