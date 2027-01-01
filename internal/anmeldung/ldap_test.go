// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package anmeldung

import (
	"testing"

	"github.com/Noschvie/reikos/internal/reise"
)

// Die Rolle hängt an der ganzen Gruppe, nicht an ähnlich klingenden.
func TestRolleAusGruppen(t *testing.T) {
	const reisende, abrechner = "cn=reikos-reisende,ou=groups,dc=example,dc=com", "cn=reikos-abrechner,ou=groups,dc=example,dc=com"
	l := LDAP{GruppeReisende: reisende, GruppeAbrechner: abrechner}
	for _, f := range []struct {
		name    string
		gruppen []string
		soll    reise.Rolle
	}{
		{"keine Gruppe", nil, ""},
		{"Reisende", []string{reisende}, reise.Reisender},
		{"Abrechner", []string{abrechner}, reise.Abrechner},
		{"beide: die weiter reichende", []string{reisende, abrechner}, reise.Abrechner},
		{"andere Schreibweise", []string{"CN=Reikos-Abrechner, OU=Groups, DC=example, DC=com"}, reise.Abrechner},
		{"nur der Name", []string{"reikos-abrechner"}, ""},
		{"längerer Name", []string{"cn=reikos-abrechner-alt,ou=groups,dc=example,dc=com"}, ""},
		{"gleicher Name in anderem Zweig", []string{"cn=reikos-abrechner,ou=test,dc=example,dc=com"}, ""},
		{"Untergruppe", []string{"cn=x," + abrechner}, ""},
		{"unlesbar und danach gültig", []string{"", "=,=", reisende}, reise.Reisender},
	} {
		if r := l.rolle(f.gruppen); r != f.soll {
			t.Errorf("%s: %q, erwartet %q", f.name, r, f.soll)
		}
	}
	// Ohne eingestellte Gruppe bekommt niemand eine Rolle.
	for _, leer := range []string{"", "kein DN"} {
		if r := (LDAP{GruppeReisende: leer, GruppeAbrechner: leer}).rolle([]string{"", leer, abrechner}); r != "" {
			t.Errorf("Gruppe %q: %q", leer, r)
		}
	}
}
