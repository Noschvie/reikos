// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package auth

import (
	"testing"

	"github.com/Noschvie/reikos/internal/trip"
)

// Die Rolle hängt an der ganzen Gruppe, nicht an ähnlich klingenden.
func TestRolleAusGruppen(t *testing.T) {
	const reisende, abrechner = "cn=reikos-reisende,ou=groups,dc=example,dc=com", "cn=reikos-abrechner,ou=groups,dc=example,dc=com"
	l := LDAP{GruppeReisende: reisende, GruppeAbrechner: abrechner}
	for _, f := range []struct {
		name    string
		gruppen []string
		soll    trip.Rolle
	}{
		{"keine Gruppe", nil, ""},
		{"Reisende", []string{reisende}, trip.Reisender},
		{"Abrechner", []string{abrechner}, trip.Abrechner},
		{"beide: die weiter reichende", []string{reisende, abrechner}, trip.Abrechner},
		{"andere Schreibweise", []string{"CN=Reikos-Abrechner, OU=Groups, DC=example, DC=com"}, trip.Abrechner},
		{"nur der Name", []string{"reikos-abrechner"}, ""},
		{"längerer Name", []string{"cn=reikos-abrechner-alt,ou=groups,dc=example,dc=com"}, ""},
		{"gleicher Name in anderem Zweig", []string{"cn=reikos-abrechner,ou=test,dc=example,dc=com"}, ""},
		{"Untergruppe", []string{"cn=x," + abrechner}, ""},
		{"unlesbar und danach gültig", []string{"", "=,=", reisende}, trip.Reisender},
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
