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
	Geprueft    Stand = "geprueft"
	Abgelehnt   Stand = "abgelehnt"
	Bezahlt     Stand = "bezahlt" // in dieser Version nur in den Beispieldaten
)

var (
	// ErrNichtGefunden: Reise oder Beleg gibt es nicht.
	ErrNichtGefunden = errors.New("nicht gefunden")
	// ErrStand: Der Schritt passt nicht zum aktuellen Stand der Reise.
	ErrStand = errors.New("im aktuellen Stand der Reise nicht möglich")
	// ErrVerboten: Die Person darf diesen Schritt nicht ausführen.
	ErrVerboten = errors.New("nicht erlaubt")
)

// Rolle bestimmt, was eine Person darf.
type Rolle string

const (
	// Reisender sieht und bearbeitet nur eigene Reisen.
	Reisender Rolle = "reisender"
	// Abrechner sieht alle Reisen, genehmigt und prüft fremde und hat wie
	// alle auch eigene.
	Abrechner Rolle = "abrechner"
)

// Gueltig sagt, ob es die Rolle gibt.
func (r Rolle) Gueltig() bool { return r == Reisender || r == Abrechner }

// Benutzer ist eine angemeldete Person.
type Benutzer struct {
	ID    int64
	Name  string
	Rolle Rolle
}

// Eintrag ist ein Schritt im Verlauf einer Reise. Einträge werden nur
// angefügt, nie geändert.
type Eintrag struct {
	Zeit      time.Time
	Person    string
	Nach      Stand
	Bemerkung string
}

// Ziel ist ein Vorschlag für den Zielort. Andere Orte sind ebenso möglich.
type Ziel struct {
	Ort       string
	Land      string // Schlüssel im Regelwerk
	Kilometer int    // Vorschlag für hin und zurück ab Wien, 0 = keiner
}

// Ziele und Projekte sind Beispieldaten.
var (
	Ziele = []Ziel{
		{"Graz", regeln.Inland, 400},
		{"Linz", regeln.Inland, 370},
		{"Salzburg", regeln.Inland, 590},
		{"München", "DE", 870},
		{"Berlin", "DE", 0},
		{"Frankfurt", "DE", 0},
		{"Zürich", "CH", 0},
		{"Prag", "CZ", 0},
	}
	Projekte = []string{"2041 Kundenportal", "1007 Vertrieb", "1003 Weiterbildung"}
)

// Etappe ist ein weiterer Ort, an dem die Person auf derselben Reise arbeitet.
type Etappe struct {
	Ab   time.Time `json:"ab"`
	Ort  string    `json:"ort"`
	Land string    `json:"land"`
}

// Antrag sind die Eingaben beim Anlegen einer Reise.
type Antrag struct {
	Ziel        string // Ort
	Land        string // Schlüssel im Regelwerk
	Projekt     string
	Zweck       string
	Adresse     string // nur bei Auslandsreisen, für die A1-Bescheinigung
	Von, Bis    time.Time
	Ausreise    time.Time // nur bei Auslandsreisen, wie Einreise und Weitere
	Weitere     []Etappe
	Einreise    time.Time
	Fahrt       regeln.Fahrt
	Kilometer   int
	Naechtigung regeln.Naechtigung
	Essen       map[string]regeln.Essen
}

// Ausland sagt, ob das Ziel im Ausland liegt.
func (a Antrag) Ausland() bool { return a.Land != regeln.Inland }

// Reise ist eine gespeicherte Reise samt ihrer festgehaltenen Berechnung.
type Reise struct {
	Nummer  string
	Stand   Stand
	Inhaber Benutzer
	Antrag
	Berechnung regeln.Ergebnis
	Belege     []Beleg // ohne Dateiinhalt
	Verlauf    []Eintrag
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
	if r.Antrag.Fahrt == regeln.Flug && !hat[ArtFlug] {
		f = append(f, "Flugticket")
	}
	return f
}

// Art ist die Kategorie eines Belegs.
type Art string

const (
	ArtHotel    Art = "hotel"
	ArtBahn     Art = "bahn"
	ArtFlug     Art = "flug"
	ArtTaxi     Art = "taxi"
	ArtSonstige Art = "sonstige"
)

// Arten in der Reihenfolge der Auswahl, mit ihren Bezeichnungen.
var Arten = []struct {
	Art  Art
	Name string
}{{ArtHotel, "Hotel"}, {ArtBahn, "Bahnticket"}, {ArtFlug, "Flugticket"}, {ArtTaxi, "Taxi"}, {ArtSonstige, "Sonstiges"}}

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

// Wechsel beschreibt einen Übergang im Ablauf.
type Wechsel struct {
	Von, Nach Stand
	// Version ist die Länge des Verlaufs, den die Person vor sich hatte.
	// So wird nichts genehmigt, was sich inzwischen geändert hat.
	Version   int
	Person    int64
	Bemerkung string
}

// Speicher legt Reisen ab. Rechte prüft der Dienst, nicht der Speicher.
// Änderungen an Belegen und am Stand prüfen den erwarteten Stand in derselben
// Transaktion und liefern sonst ErrStand.
type Speicher interface {
	// Reisen liefert alle Reisen ohne Verlauf, die neueste zuerst.
	Reisen(ctx context.Context) ([]Reise, error)
	Reise(ctx context.Context, nummer string) (Reise, error)
	// Anlegen speichert r für r.Inhaber und beginnt den Verlauf. Ist r.Nummer
	// leer, vergibt es die nächste freie Nummer im Jahr des Reisebeginns.
	Anlegen(ctx context.Context, r Reise) (nummer string, err error)
	Wechsle(ctx context.Context, nummer string, w Wechsel) error

	BelegAnlegen(ctx context.Context, nummer string, erlaubt Stand, b Beleg, datei []byte) (int64, error)
	BelegAendern(ctx context.Context, nummer string, erlaubt Stand, b Beleg) error
	BelegLoeschen(ctx context.Context, nummer string, erlaubt Stand, id int64) error
	BelegDatei(ctx context.Context, nummer string, id int64) (typ string, datei []byte, err error)
}
