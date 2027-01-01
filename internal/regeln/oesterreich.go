package regeln

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

const (
	tagFormat    = "2006-01-02"
	maxReisetage = 30   // ab dem 31. Tag gelten Regeln, die hier fehlen
	maxKilometer = 5000 // fängt Tippfehler ab
)

//go:embed saetze.json
var saetzeDatei []byte

type satz struct {
	Ab    string `json:"ab"`
	Tag   Cent   `json:"tag"`
	Nacht Cent   `json:"nacht"`
	Cent  Cent   `json:"cent"`
}

// Oesterreich rechnet nach Kalendertagen: je angefangener Stunde ein
// Zwölftel, höchstens zwölf pro Tag, sofern die Reise länger als drei
// Stunden dauert.
//
// Vereinfacht: Bei Auslandsreisen gilt der Auslandssatz für die ganze Reise,
// der Inlandsanteil bis zum Grenzübertritt wird nicht abgetrennt.
type Oesterreich struct {
	Laender map[string][]satz `json:"laender"`
	KMPkw   []satz            `json:"km_pkw"`
}

// NeuOesterreich lädt die mitgelieferten Sätze.
func NeuOesterreich() (*Oesterreich, error) { return ausJSON(saetzeDatei) }

func ausJSON(b []byte) (*Oesterreich, error) {
	o := new(Oesterreich)
	if err := json.Unmarshal(b, o); err != nil {
		return nil, fmt.Errorf("saetze.json: %w", err)
	}
	return o, nil
}

// gueltig sucht den Satz mit dem spätesten Beginn, der am Tag schon gilt.
func gueltig(liste []satz, tag string) (satz, bool) {
	var treffer satz
	ok := false
	for _, s := range liste {
		if s.Ab <= tag && (!ok || s.Ab > treffer.Ab) {
			treffer, ok = s, true
		}
	}
	return treffer, ok
}

// runde teilt kaufmännisch gerundet.
func runde(zaehler, nenner int64) Cent { return Cent((2*zaehler + nenner) / (2 * nenner)) }

// Berechne erfüllt Regelwerk.
func (o *Oesterreich) Berechne(a Anfrage) (Ergebnis, error) {
	var e Ergebnis
	if a.Von.IsZero() || a.Bis.IsZero() {
		return e, Eingabefehler{"Bitte Datum und Uhrzeit für Abfahrt und Rückkehr angeben."}
	}
	if !a.Bis.After(a.Von) {
		return e, Eingabefehler{"Die Rückkehr muss nach der Abfahrt liegen."}
	}
	start := a.Von.Truncate(24 * time.Hour)
	if a.Bis.After(start.AddDate(0, 0, maxReisetage)) {
		return e, Eingabefehler{fmt.Sprintf("Diese Version rechnet höchstens %d Reisetage.", maxReisetage)}
	}
	saetze, ok := o.Laender[a.Land]
	if !ok {
		return e, Eingabefehler{"Für dieses Land sind keine Sätze hinterlegt."}
	}

	lang := a.Bis.Sub(a.Von) > 3*time.Hour
	for d := start; d.Before(a.Bis); d = d.AddDate(0, 0, 1) {
		datum := d.Format(tagFormat)
		s, ok := gueltig(saetze, datum)
		if !ok {
			return Ergebnis{}, Eingabefehler{"Für diesen Zeitraum sind keine Sätze hinterlegt."}
		}
		if len(e.Tage) == 0 {
			e.TagSatz, e.NachtSatz = s.Tag, s.Nacht
		} else {
			// Die Nacht zählt zum Satz des Tages, an dem sie endet.
			e.Naechte++
			if a.Naechtigung == Pauschale {
				e.Naechtigung += s.Nacht
			}
		}
		t := Tag{Datum: datum, BisMin: 1440, Essen: a.Essen[datum]}
		if a.Von.After(d) {
			t.VonMin = int(a.Von.Sub(d).Minutes())
		}
		if a.Bis.Before(d.AddDate(0, 0, 1)) {
			t.BisMin = int(a.Bis.Sub(d).Minutes())
		}
		if lang {
			t.Zwoelftel = min(12, (t.BisMin-t.VonMin+59)/60)
		}
		t.Betrag = taggeld(a.Land, s.Tag, t)
		e.Taggeld += t.Betrag
		e.Tage = append(e.Tage, t)
	}

	if a.Fahrt == Privatauto {
		if a.Kilometer < 1 || a.Kilometer > maxKilometer {
			return Ergebnis{}, Eingabefehler{fmt.Sprintf("Bitte die Kilometer angeben (1 bis %d).", maxKilometer)}
		}
		s, ok := gueltig(o.KMPkw, e.Tage[0].Datum)
		if !ok {
			return Ergebnis{}, Eingabefehler{"Für diesen Zeitraum ist kein Kilometergeld hinterlegt."}
		}
		e.KMSatz = s.Cent
		e.Fahrt = s.Cent * Cent(a.Kilometer)
	}
	return e, nil
}

// taggeld wendet Zwölftel und Mahlzeitenkürzung auf einen Tag an.
func taggeld(land string, voll Cent, t Tag) Cent {
	z := int64(voll) * int64(t.Zwoelftel)
	if land != "AT" {
		// Ausland: Ein gestelltes Essen kürzt nicht, bei zweien bleibt ein Drittel.
		if t.Essen.Mittag && t.Essen.Abend {
			return runde(z, 36)
		}
		return runde(z, 12)
	}
	// Inland: je gestelltem Mittag- oder Abendessen die Hälfte des vollen
	// Tagessatzes, auch an angebrochenen Tagen, nie unter null.
	b := runde(z, 12)
	for _, gestellt := range []bool{t.Essen.Mittag, t.Essen.Abend} {
		if gestellt {
			b -= runde(int64(voll), 2)
		}
	}
	return max(0, b)
}
