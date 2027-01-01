# Firmenauftritt für die PDF

Was hier liegt, erscheint auf jeder Abrechnung als PDF. Git ignoriert alles außer dieser Datei, Logo und Firmendaten bleiben also auf dem Server. Ist der Ordner sonst leer, gilt das neutrale Layout.

| Datei | Inhalt |
|---|---|
| `company.txt` | Firmendaten, siehe unten. Nötig, sobald es eine der anderen Dateien gibt |
| `logo.svg`, `logo.png` oder `logo.jpg` | Nur eines davon. Im SVG müssen Texte in Pfade umgewandelt sein. PNG und JPEG mit mindestens 1000 Pixeln Breite. Gedruckt höchstens 55 × 15 mm, auf weißem Grund. Ohne Logo steht dort der Name der Firma |
| `font-regular.ttf`, `font-bold.ttf` | Hausschrift, wenn ihre Lizenz das Einbetten in PDF erlaubt. Nur TrueType, kein OpenType mit CFF (`.otf`). Ohne sie wird Geist verwendet |

`company.txt`, gespeichert als UTF-8. Nur `Firma` ist nötig:

```
Firma = Musterfirma GmbH
Anschrift = Beispielgasse 1, 1010 Wien
Firmenbuchnummer = 123456a
UID = ATU12345678
Farbe = #0F766E
Fußzeile = Handelsgericht Wien · www.example.com
```

Zum Ausprobieren: `cp branding.example/* branding/`. Nach jeder Änderung `docker compose restart reikos`. Passt eine Datei nicht, startet reikos nicht, und `docker compose logs reikos` nennt den Grund.
