// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package trip

import (
	"context"
	"log/slog"
	"time"
)

// MinAufbewahrung ist die Frist für Aufzeichnungen und Belege in Jahren
// (§ 132 BAO). Kürzer geht nicht, denn Gelöschtes kommt nicht zurück.
const MinAufbewahrung = 7

// Beendet sind die Stände, in denen nichts mehr offen ist. Nur solche Reisen
// werden nach der Aufbewahrungsfrist gelöscht.
var Beendet = []Stand{Geprueft, Bezahlt, Storniert, Abgelehnt, Zurueckgezogen}

// Geloescht ist das Ergebnis eines Durchgangs.
type Geloescht struct {
	BisJahr int      // bis zu diesem Jahr ist die Frist abgelaufen
	Reisen  int      // gelöscht
	Offen   []string // Frist abgelaufen, aber nicht beendet: bleibt
}

// Archiv löscht, was länger als vorgeschrieben aufbewahrt ist.
type Archiv interface {
	// LoescheAbgelaufene löscht beendete Reisen samt Belegen, Fotos, Verlauf
	// und liegen gebliebenen E-Mails: alles oder nichts. Die Frist läuft ab dem
	// Ende des Kalenderjahres, in dem die Reise endete oder, falls später, der
	// letzte Eintrag im Verlauf entstand.
	LoescheAbgelaufene(ctx context.Context, jahre int, jetzt time.Time) (Geloescht, error)
}

// Raeume löscht beim Start und danach im Abstand takt, bis ctx endet.
func Raeume(ctx context.Context, a Archiv, jahre int, takt time.Duration) {
	for ctx.Err() == nil {
		g, err := a.LoescheAbgelaufene(ctx, jahre, time.Now())
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			slog.Error("Löschen nach der Aufbewahrungsfrist", "fehler", err)
		default:
			slog.Info("Aufbewahrungsfrist geprüft", "abgelaufen_bis", g.BisJahr, "geloescht", g.Reisen)
			if len(g.Offen) > 0 {
				slog.Warn("Aufbewahrungsfrist abgelaufen, aber noch nicht abgeschlossen", "reisen", g.Offen)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(takt):
		}
	}
}
