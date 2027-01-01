package reise

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Noschvie/reikos/internal/regeln"
)

// Dienst führt alle Schritte einer Reise aus und prüft die Eingaben.
type Dienst struct {
	regeln   regeln.Regelwerk
	speicher Speicher
}

// NeuerDienst verbindet Regelwerk und Speicher.
func NeuerDienst(r regeln.Regelwerk, s Speicher) *Dienst { return &Dienst{r, s} }

func fehler(text string) error { return regeln.Eingabefehler{Text: text} }

// FindeZiel sucht ein Ziel nach seinem Ort.
func FindeZiel(ort string) (Ziel, bool) {
	i := slices.IndexFunc(Ziele, func(z Ziel) bool { return z.Ort == ort })
	if i < 0 {
		return Ziel{}, false
	}
	return Ziele[i], true
}

// Berechne rechnet einen Antrag durch, ohne ihn zu speichern.
func (d *Dienst) Berechne(a Antrag) (regeln.Ergebnis, error) {
	z, ok := FindeZiel(a.Ziel)
	if !ok {
		return regeln.Ergebnis{}, fehler("Bitte einen Zielort auswählen.")
	}
	if !slices.Contains([]regeln.Fahrt{regeln.Bahn, regeln.Privatauto, regeln.Dienstwagen}, a.Fahrt) {
		return regeln.Ergebnis{}, fehler("Bitte ein Verkehrsmittel auswählen.")
	}
	if !slices.Contains([]regeln.Naechtigung{regeln.Hotel, regeln.Pauschale, regeln.Gestellt}, a.Naechtigung) {
		return regeln.Ergebnis{}, fehler("Bitte die Art der Nächtigung auswählen.")
	}
	return d.regeln.Berechne(regeln.Anfrage{
		Land: z.Land, Von: a.Von, Bis: a.Bis, Essen: a.Essen,
		Naechtigung: a.Naechtigung, Fahrt: a.Fahrt, Kilometer: a.Kilometer,
	})
}

// Beantrage prüft und speichert eine neue Reise. Die Berechnung wird mit
// gespeichert und danach nicht mehr verändert.
func (d *Dienst) Beantrage(ctx context.Context, a Antrag) (string, error) {
	e, err := d.Berechne(a)
	if err != nil {
		return "", err
	}
	a.Zweck, a.Adresse = strings.TrimSpace(a.Zweck), strings.TrimSpace(a.Adresse)
	z, _ := FindeZiel(a.Ziel)
	switch {
	case !slices.Contains(Projekte, a.Projekt):
		return "", fehler("Bitte ein Projekt auswählen.")
	case a.Zweck == "":
		return "", fehler("Bitte den Reisezweck angeben.")
	case zuLang(a.Zweck) || zuLang(a.Adresse):
		return "", fehler("Reisezweck und Adresse dürfen höchstens 200 Zeichen haben.")
	case z.Ausland() && a.Adresse == "":
		return "", fehler("Bitte Name und Adresse am Zielort angeben.")
	}
	if !z.Ausland() {
		a.Adresse = ""
	}
	if a.Fahrt != regeln.Privatauto {
		a.Kilometer = 0
	}
	a.Essen = nil // steht je Reisetag in der Berechnung
	return d.speicher.Anlegen(ctx, Reise{Stand: Beantragt, Antrag: a, Berechnung: e})
}

func zuLang(s string) bool { return utf8.RuneCountInString(s) > 200 }

// Reisen liefert alle Reisen, die neueste zuerst.
func (d *Dienst) Reisen(ctx context.Context) ([]Reise, error) { return d.speicher.Reisen(ctx) }

// Reise liefert eine Reise samt Belegen.
func (d *Dienst) Reise(ctx context.Context, nr string) (Reise, error) {
	return d.speicher.Reise(ctx, nr)
}

// Genehmige gibt einen Antrag frei.
func (d *Dienst) Genehmige(ctx context.Context, nr string) error {
	return d.speicher.SetzeStand(ctx, nr, Beantragt, Genehmigt)
}

// ReicheEin schließt die Abrechnung für die reisende Person ab.
func (d *Dienst) ReicheEin(ctx context.Context, nr string) error {
	return d.speicher.SetzeStand(ctx, nr, Genehmigt, Eingereicht)
}

func pruefeBeleg(b *Beleg) error {
	i := slices.IndexFunc(Arten, func(a struct {
		Art  Art
		Name string
	}) bool {
		return a.Art == b.Art
	})
	if i < 0 {
		return fehler("Bitte die Art des Belegs auswählen.")
	}
	if b.Name = strings.TrimSpace(b.Name); b.Name == "" {
		b.Name = Arten[i].Name
	}
	switch {
	case zuLang(b.Name):
		return fehler("Die Bezeichnung darf höchstens 200 Zeichen haben.")
	case b.Betrag <= 0:
		return fehler("Der Betrag muss größer als null sein.")
	case !slices.Contains(Steuersaetze, b.Steuer):
		return fehler("Bitte einen Umsatzsteuersatz auswählen.")
	}
	return nil
}

// BelegHinzufuegen speichert einen Beleg. Der Dateityp wird am Inhalt
// erkannt, nicht am Dateinamen.
func (d *Dienst) BelegHinzufuegen(ctx context.Context, nr string, b Beleg, datei []byte) (int64, error) {
	if err := pruefeBeleg(&b); err != nil {
		return 0, err
	}
	b.Typ = http.DetectContentType(datei)
	if !slices.Contains([]string{"image/jpeg", "image/png", "application/pdf"}, b.Typ) {
		return 0, fehler("Bitte ein Foto (JPEG oder PNG) oder ein PDF auswählen.")
	}
	return d.speicher.BelegAnlegen(ctx, nr, Genehmigt, b, datei)
}

// BelegAendern ändert die Angaben zu einem Beleg, nicht die Datei.
func (d *Dienst) BelegAendern(ctx context.Context, nr string, b Beleg) error {
	if err := pruefeBeleg(&b); err != nil {
		return err
	}
	return d.speicher.BelegAendern(ctx, nr, Genehmigt, b)
}

// BelegLoeschen entfernt einen Beleg, solange die Reise nicht eingereicht ist.
func (d *Dienst) BelegLoeschen(ctx context.Context, nr string, id int64) error {
	return d.speicher.BelegLoeschen(ctx, nr, Genehmigt, id)
}

// BelegDatei liefert das Belegbild.
func (d *Dienst) BelegDatei(ctx context.Context, nr string, id int64) (string, []byte, error) {
	return d.speicher.BelegDatei(ctx, nr, id)
}
