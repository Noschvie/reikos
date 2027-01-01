// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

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
