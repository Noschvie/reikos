// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package trip enthält den Ablauf einer Reise: anlegen, genehmigen, Belege
// erfassen, einreichen. Gerechnet wird über rules.Regelwerk, gespeichert
// über Speicher.
package trip

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Noschvie/reikos/internal/rules"
)

// Stand ist der Bearbeitungsstand einer Reise.
type Stand string

const (
	Beantragt   Stand = "beantragt"
	Genehmigt   Stand = "genehmigt"
	Eingereicht Stand = "eingereicht"
	Geprueft    Stand = "geprueft"
	Abgelehnt   Stand = "abgelehnt"
	// Zurueckgezogen: von der reisenden Person vor der Genehmigung.
	Zurueckgezogen Stand = "zurueckgezogen"
	// Storniert: Die genehmigte Reise findet nicht statt. Endgültig.
	Storniert Stand = "storniert"
	Bezahlt   Stand = "bezahlt" // in dieser Version nur in den Beispieldaten
)

var (
	// ErrNichtGefunden: Reise oder Beleg gibt es nicht.
	ErrNichtGefunden = errors.New("nicht gefunden")
	// ErrStand: Der Schritt passt nicht zum aktuellen Stand der Reise.
	ErrStand = errors.New("im aktuellen Stand der Reise nicht möglich")
	// ErrVerboten: Die Person darf diesen Schritt nicht ausführen.
	ErrVerboten = errors.New("nicht erlaubt")
)

// Aenderbar sagt, ob die reisende Person in diesem Stand Angaben zur Reise
// ändern kann.
func (s Stand) Aenderbar() bool { return s == Beantragt || s == Genehmigt || s.Ueberarbeitbar() }

// Ueberarbeitbar: Der Antrag ruht und kann geändert neu gesendet werden.
func (s Stand) Ueberarbeitbar() bool { return s == Abgelehnt || s == Zurueckgezogen }

// Entfallen: Aus dieser Reise wird nichts mehr, oder erst nach neuem Senden.
func (s Stand) Entfallen() bool { return s == Storniert || s.Ueberarbeitbar() }

// Abgerechnet: Die Abrechnung ist eingereicht oder schon geprüft, ihre Beträge
// stehen fest.
func (s Stand) Abgerechnet() bool { return s == Eingereicht || s == Geprueft || s == Bezahlt }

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
	Email string // leer = keine bekannt
	Rolle Rolle
}

// Eintrag ist ein Schritt im Verlauf einer Reise. Einträge werden nur
// angefügt, nie geändert.
type Eintrag struct {
	Zeit      time.Time
	Person    string
	Nach      Stand
	Bemerkung string
	// Aenderungen sind geänderte Angaben zu Reise und Belegen.
	Aenderungen []Aenderung
}

// Ziel ist ein Vorschlag für den Zielort. Andere Orte sind ebenso möglich.
type Ziel struct {
	Ort       string
	Land      string // Schlüssel im Regelwerk
	Kilometer int    // Vorschlag für hin und zurück ab Wien, 0 = keiner
}

// Ziele sind Beispieldaten.
var Ziele = []Ziel{
	{"Graz", rules.Inland, 400},
	{"Linz", rules.Inland, 370},
	{"Salzburg", rules.Inland, 590},
	{"München", "DE", 870},
	{"Berlin", "DE", 0},
	{"Frankfurt", "DE", 0},
	{"Zürich", "CH", 0},
	{"Prag", "CZ", 0},
}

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
	Projekt     string // Bezeichnung zum Zeitpunkt des Antrags
	Zweck       string
	Adresse     string // nur bei Auslandsreisen, für die A1-Bescheinigung
	Von, Bis    time.Time
	Ausreise    time.Time // nur bei Auslandsreisen, wie Einreise und Weitere
	Weitere     []Etappe
	Einreise    time.Time
	Fahrt       rules.Fahrt
	Kilometer   int
	Naechtigung rules.Naechtigung
	// Essen und Privat stehen bei gespeicherten Reisen je Tag in der Berechnung.
	Essen  map[string]rules.Essen
	Privat map[string]bool
}

// Ausland sagt, ob das Ziel im Ausland liegt.
func (a Antrag) Ausland() bool { return a.Land != rules.Inland }

// Reise ist eine gespeicherte Reise samt ihrer festgehaltenen Berechnung.
type Reise struct {
	Nummer  string
	Stand   Stand
	Inhaber Benutzer
	Antrag
	Berechnung rules.Ergebnis
	Belege     []Beleg // ohne Dateiinhalt
	Fotos      []Foto  // vom Handy, noch ohne Angaben; fehlen in Listen
	Verlauf    []Eintrag
	// PflichtigAb ist der erste Tag, ab dem das Taggeld nach Entscheidung des
	// Abrechners voll steuerpflichtig ist ("2027-01-18"), sonst leer.
	PflichtigAb    string
	PflichtigNacht bool // gilt auch für das Nächtigungsgeld
}

// Erstattung ist die Summe aus Pauschalen und Belegen, null bei einer
// entfallenen Reise.
func (r Reise) Erstattung() rules.Cent {
	if r.Stand.Entfallen() {
		return 0
	}
	return r.Berechnung.Pauschalen() + r.Belegsumme()
}

// Freigaben liefert je Schritt den letzten gültigen Eintrag: genehmigt,
// eingereicht, geprüft und ausbezahlt. Was zurückgegeben oder wieder geöffnet
// wurde, zählt nicht mehr.
func (r Reise) Freigaben() []Eintrag {
	var l []Eintrag
	vorher := Stand("")
	for _, e := range r.Verlauf {
		rang := slices.Index([]Stand{Genehmigt, Eingereicht, Geprueft, Bezahlt}, e.Nach)
		switch {
		case e.Nach == vorher: // nur Angaben geändert
		case rang < 0:
			l = nil
		case rang < len(l): // zurückgegeben oder wieder geöffnet
			l = l[:rang+1]
		default:
			l = append(l, e)
		}
		vorher = e.Nach
	}
	return l
}

// Belegsumme zählt alle Belege zusammen.
func (r Reise) Belegsumme() rules.Cent {
	var s rules.Cent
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
	if r.Antrag.Naechtigung == rules.Hotel && r.Berechnung.Naechte > 0 && !hat[ArtHotel] {
		f = append(f, "Hotelrechnung")
	}
	if r.Antrag.Fahrt == rules.Bahn && !hat[ArtBahn] {
		f = append(f, "Bahnticket")
	}
	if r.Antrag.Fahrt == rules.Flug && !hat[ArtFlug] {
		f = append(f, "Flugticket")
	}
	return f
}

// Art ist die Kategorie eines Belegs.
type Art string

const (
	ArtHotel       Art = "hotel"
	ArtBahn        Art = "bahn"
	ArtFlug        Art = "flug"
	ArtTaxi        Art = "taxi"
	ArtParken      Art = "parken"
	ArtMaut        Art = "maut"
	ArtTreibstoff  Art = "treibstoff"
	ArtMietwagen   Art = "mietwagen"
	ArtVerpflegung Art = "verpflegung"
	ArtBewirtung   Art = "bewirtung"
	ArtSonstige    Art = "sonstige"
)

// Kategorie beschreibt eine Art von Beleg.
type Kategorie struct {
	Art  Art
	Name string
	Satz int // üblicher Umsatzsteuersatz in Promille, als Vorschlag
	// OhneAbzug begründet, warum die Umsatzsteuer hier im Regelfall keine
	// abziehbare Vorsteuer ist. Leer heißt abziehbar.
	OhneAbzug string
}

const pkw = "Kosten für Pkw"

// Arten in der Reihenfolge der Auswahl.
var Arten = []Kategorie{
	{ArtHotel, "Hotel", 100, ""},
	{ArtBahn, "Bahnticket", 100, ""},
	{ArtFlug, "Flugticket", 130, ""},
	{ArtTaxi, "Taxi", 100, ""},
	{ArtParken, "Parken", 200, pkw},
	{ArtMaut, "Maut", 200, pkw},
	{ArtTreibstoff, "Treibstoff", 200, pkw},
	{ArtMietwagen, "Mietwagen", 200, pkw},
	{ArtVerpflegung, "Eigenes Essen", 100, "nur über das Taggeld abziehbar"},
	{ArtBewirtung, "Geschäftsessen", 100, "nur mit Nachweis der Werbung"},
	{ArtSonstige, "Sonstiges", 200, ""},
}

func kategorie(a Art) (Kategorie, bool) {
	i := slices.IndexFunc(Arten, func(k Kategorie) bool { return k.Art == a })
	if i < 0 {
		return Kategorie{}, false
	}
	return Arten[i], true
}

// Position ist der Teil eines Belegs mit einem Umsatzsteuersatz.
type Position struct {
	Satz   int        `json:"satz"` // Promille
	Brutto rules.Cent `json:"brutto"`
	Steuer rules.Cent `json:"steuer"` // laut Beleg, sonst herausgerechnet
}

// Abweichung sagt, wie weit die Steuer vom Satz abweicht.
func (p Position) Abweichung() rules.Cent { return p.Steuer - rules.Enthalten(p.Brutto, p.Satz) }

// Beleg ist ein Beleg ohne seinen Dateiinhalt.
type Beleg struct {
	ID         int64
	Art        Art
	Name       string
	Datum      string     // "2027-01-18", leer bei Belegen aus älteren Versionen
	Betrag     rules.Cent // Summe der Positionen
	Ausland    bool       // ausländischer Beleg, enthält keine österreichische Umsatzsteuer
	Positionen []Position
	// Fremd ist gesetzt, wenn der Beleg nicht in Euro ausgestellt ist. Betrag
	// und Positionen sind dann umgerechnet.
	Fremd *Fremdbetrag
	Typ   string
	// Abzug ist die Entscheidung des Abrechners, ob die Umsatzsteuer als
	// Vorsteuer abgezogen wird. nil heißt: Vorgabe der Kategorie.
	Abzug *bool
}

// OhneAbzug begründet, warum die Vorgabe keinen Abzug vorsieht.
func (b Beleg) OhneAbzug() string {
	k, _ := kategorie(b.Art)
	return k.OhneAbzug
}

// Abziehbar sagt, ob die Umsatzsteuer als Vorsteuer zählt.
func (b Beleg) Abziehbar() bool {
	if b.Ausland {
		return false
	}
	if b.Abzug != nil {
		return *b.Abzug
	}
	return b.OhneAbzug() == ""
}

// Umsatzsteuer ist die auf dem Beleg enthaltene österreichische Umsatzsteuer.
func (b Beleg) Umsatzsteuer() (s rules.Cent) {
	for _, p := range b.Positionen {
		s += p.Steuer
	}
	return s
}

// Wechsel beschreibt einen Übergang im Ablauf.
type Wechsel struct {
	Von, Nach Stand
	// Version ist die Länge des Verlaufs, den die Person vor sich hatte.
	// So wird nichts genehmigt, was sich inzwischen geändert hat.
	Version   int
	Person    int64
	Bemerkung string
	// OhneBelege verlangt, dass es zur Reise keine Belege gibt.
	OhneBelege bool
	// OhneFotos verlangt, dass keine Fotos mehr auf Angaben warten.
	OhneFotos   bool
	Aenderungen []Aenderung
	Nachrichten []Nachricht
}

// Speicher legt Reisen ab. Rechte prüft der Dienst, nicht der Speicher.
// Änderungen an Belegen und am Stand prüfen den erwarteten Stand in derselben
// Transaktion und liefern sonst ErrStand.
type Speicher interface {
	Fotospeicher

	// Reisen liefert alle Reisen ohne Verlauf, die neueste zuerst.
	Reisen(ctx context.Context) ([]Reise, error)
	Reise(ctx context.Context, nummer string) (Reise, error)
	// Beginne sagt je Nummer, seit wann die Reise in ihrem Stand ist.
	Beginne(ctx context.Context) (map[string]Beginn, error)
	// Anlegen speichert r für r.Inhaber und beginnt den Verlauf. Ist r.Nummer
	// leer, vergibt es die nächste freie Nummer im Jahr des Reisebeginns.
	// melde verfasst die E-Mails dazu, sobald die Nummer feststeht, oder ist nil.
	// Gibt es das Projekt nicht mehr, liefert es wie ReiseAendern ErrKeinProjekt.
	Anlegen(ctx context.Context, r Reise, melde func(nummer string) []Nachricht) (nummer string, err error)
	Wechsle(ctx context.Context, nummer string, w Wechsel) error

	// Projekte liefert alle Projekte nach Nummer.
	Projekte(ctx context.Context) ([]Projekt, error)
	// ProjektAnlegen liefert ErrVorhanden, wenn es die Nummer schon gibt.
	// Groß- und Kleinschreibung zählt dabei nicht.
	ProjektAnlegen(ctx context.Context, p Projekt) error
	ProjektUmbenennen(ctx context.Context, id int64, name string) error
	ProjektSperren(ctx context.Context, id int64, gesperrt bool) error
	// ProjektLoeschen liefert ErrVerwendet, solange eine Reise darauf verweist.
	ProjektLoeschen(ctx context.Context, id int64) error

	// Abrechner liefert alle mit dieser Rolle, die E-Mails bekommen sollen.
	Abrechner(ctx context.Context) ([]Benutzer, error)

	// SteuerSpeichern hält steuerliche Angaben fest, wenn Stand und Version
	// noch stimmen, und vermerkt das im Verlauf.
	SteuerSpeichern(ctx context.Context, nummer string, erlaubt Stand, s Steuerangaben) error

	// ReiseAendern speichert Angaben, Berechnung und steuerpflichtige Tage der
	// Reise r.Nummer und wechselt den Stand, wenn v.Nach gesetzt ist.
	ReiseAendern(ctx context.Context, r Reise, v Vermerk) error

	// BelegAnlegen trägt die neue Nummer bei den Änderungen in v ein.
	BelegAnlegen(ctx context.Context, nummer string, v Vermerk, b Beleg, datei []byte) (int64, error)
	// BelegAendern lässt Abzug unverändert. Ändern sich Art oder Ausland,
	// gilt wieder die Vorgabe.
	BelegAendern(ctx context.Context, nummer string, v Vermerk, b Beleg) error
	BelegLoeschen(ctx context.Context, nummer string, v Vermerk, id int64) error
	BelegDatei(ctx context.Context, nummer string, id int64) (typ string, datei []byte, err error)
}
