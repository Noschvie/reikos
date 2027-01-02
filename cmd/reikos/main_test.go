// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package main

import (
	"strings"
	"testing"
)

func TestLDAPAusUmgebung(t *testing.T) {
	pflicht := []string{"LDAP_URL", "LDAP_DN", "LDAP_PASSWORT", "LDAP_BASIS", "LDAP_GRUPPE_REISENDE", "LDAP_GRUPPE_ABRECHNER"}
	for _, n := range append([]string{"LDAP_FILTER", "LDAP_KENNUNG"}, pflicht...) {
		t.Setenv(n, "")
	}
	_, err := ldapAusUmgebung()
	for _, n := range pflicht {
		if err == nil || !strings.Contains(err.Error(), n) {
			t.Errorf("%s wird nicht genannt: %v", n, err)
		}
		t.Setenv(n, "wert-"+n)
	}
	l, err := ldapAusUmgebung()
	if err != nil || l.Filter != "(uid=%s)" || l.Kennung != "entryUUID" || l.GruppeReisende != "wert-LDAP_GRUPPE_REISENDE" || l.GruppeAbrechner != "wert-LDAP_GRUPPE_ABRECHNER" {
		t.Errorf("%+v %v", l, err)
	}
	t.Setenv("LDAP_PASSWORT", "")
	if _, err := ldapAusUmgebung(); err == nil || !strings.HasSuffix(err.Error(), ": LDAP_PASSWORT") {
		t.Errorf("nur das Passwort fehlt: %v", err)
	}
	t.Setenv("LDAP_PASSWORT", "x")
	// Ohne Platzhalter fände jeder Name dieselbe Person.
	t.Setenv("LDAP_FILTER", "(uid=admin)")
	if _, err := ldapAusUmgebung(); err == nil {
		t.Error("Filter ohne Platzhalter angenommen")
	}
}

func TestMailAusUmgebung(t *testing.T) {
	for _, f := range []struct {
		name   string
		werte  map[string]string
		fehler string // genannte Einstellung, leer = angenommen
		port   int
	}{
		{"ohne Server", nil, "", 0},
		{"Vorgaben", map[string]string{"SMTP_HOST": "mail", "SMTP_ABSENDER": "reikos <reikos@example.com>", "BASIS_URL": "https://r.example.com/"}, "", 587},
		{"ohne Verschlüsselung", map[string]string{"SMTP_HOST": "mail", "SMTP_ABSENDER": "r@example.com", "SMTP_TLS": "nein", "SMTP_PORT": "1025"}, "", 1025},
		{"ohne Absender", map[string]string{"SMTP_HOST": "mail"}, "SMTP_ABSENDER", 0},
		{"A1 falsch", map[string]string{"SMTP_HOST": "mail", "SMTP_ABSENDER": "r@example.com", "EMAIL_A1": "personal"}, "EMAIL_A1", 0},
		{"TLS falsch", map[string]string{"SMTP_HOST": "mail", "SMTP_ABSENDER": "r@example.com", "SMTP_TLS": "ja"}, "SMTP_TLS", 0},
		{"Port falsch", map[string]string{"SMTP_HOST": "mail", "SMTP_ABSENDER": "r@example.com", "SMTP_PORT": "70000"}, "SMTP_PORT", 0},
		{"URL falsch", map[string]string{"SMTP_HOST": "mail", "SMTP_ABSENDER": "r@example.com", "BASIS_URL": "r.example.com"}, "BASIS_URL", 0},
		{"Passwort im Klartext", map[string]string{"SMTP_HOST": "mail", "SMTP_ABSENDER": "r@example.com", "SMTP_TLS": "nein", "SMTP_BENUTZER": "r"}, "SMTP_BENUTZER", 0},
	} {
		for _, n := range []string{"SMTP_HOST", "SMTP_PORT", "SMTP_TLS", "SMTP_BENUTZER", "SMTP_PASSWORT", "SMTP_ABSENDER", "EMAIL_ABRECHNUNG", "EMAIL_A1", "BASIS_URL"} {
			t.Setenv(n, f.werte[n])
		}
		s, m, an, err := mailAusUmgebung()
		if f.fehler != "" {
			if err == nil || !strings.HasPrefix(err.Error(), f.fehler) {
				t.Errorf("%s: %v", f.name, err)
			}
			continue
		}
		if err != nil || an != (f.werte != nil) || s.Port != f.port || strings.HasSuffix(m.Adresse, "/") {
			t.Errorf("%s: %+v %+v %v %v", f.name, s, m, an, err)
		}
	}
}

func TestKurseAusUmgebung(t *testing.T) {
	for w, soll := range map[string]string{"": "", "http://kurse:8080": "http://kurse:8080"} {
		t.Setenv("KURSE_URL", w)
		if u, err := kurseAusUmgebung(); err != nil || u != soll {
			t.Errorf("%q: %q %v", w, u, err)
		}
	}
	for _, w := range []string{"nein", "api.frankfurter.dev", "ftp://x"} {
		t.Setenv("KURSE_URL", w)
		if _, err := kurseAusUmgebung(); err == nil {
			t.Errorf("%q angenommen", w)
		}
	}
}

func TestAufbewahrungAusUmgebung(t *testing.T) {
	for w, soll := range map[string]int{"": 0, "7": 7, "10": 10} {
		t.Setenv("AUFBEWAHRUNG_JAHRE", w)
		if n, err := aufbewahrungAusUmgebung(); err != nil || n != soll {
			t.Errorf("%q: %d %v", w, n, err)
		}
	}
	// Ein Tippfehler darf nichts löschen.
	for _, w := range []string{"0", "1", "6", "-7", "101", "7 Jahre", "sieben"} {
		t.Setenv("AUFBEWAHRUNG_JAHRE", w)
		if _, err := aufbewahrungAusUmgebung(); err == nil {
			t.Errorf("%q angenommen", w)
		}
	}
}
