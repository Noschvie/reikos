// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package auth

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/Noschvie/reikos/internal/trip"
)

const ldapFrist = 5 * time.Second

// LDAP prüft Passwörter gegen ein Verzeichnis und leitet die Rolle aus den
// Gruppen ab.
type LDAP struct {
	URL      string // ldap://... oder ldaps://...
	DN       string // Dienstkonto für die Suche
	Passwort string
	Basis    string // Suchbasis der Benutzer
	Filter   string // mit %s für den Benutzernamen
	Email    string // Attribut mit der E-Mail-Adresse
	Kennung  string // Attribut mit der unveränderlichen Kennung

	GruppeReisende  string // DN
	GruppeAbrechner string // DN
}

// Pruefe sucht die Person mit dem Dienstkonto und meldet sich dann mit dem
// eingegebenen Passwort als sie an.
func (l LDAP) Pruefe(ctx context.Context, benutzername, passwort string) (Person, error) {
	if passwort == "" {
		return Person{}, ErrFalsch
	}
	v, err := ldap.DialURL(l.URL, ldap.DialWithDialer(&net.Dialer{Timeout: ldapFrist}))
	if err != nil {
		return Person{}, fmt.Errorf("LDAP: %w", err)
	}
	defer v.Close()
	v.SetTimeout(ldapFrist)
	defer context.AfterFunc(ctx, func() { v.Close() })()

	if err := v.Bind(l.DN, l.Passwort); err != nil {
		return Person{}, fmt.Errorf("LDAP, Dienstkonto: %w", err)
	}
	// Zwei Treffer genügen, um Mehrdeutigkeit zu erkennen.
	r, err := v.Search(ldap.NewSearchRequest(l.Basis, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, int(ldapFrist.Seconds()), false,
		strings.ReplaceAll(l.Filter, "%s", ldap.EscapeFilter(benutzername)),
		[]string{l.Kennung, l.Email, "memberOf", "givenName", "sn", "cn"}, nil))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		return Person{}, ErrFalsch
	}
	if err != nil {
		return Person{}, fmt.Errorf("LDAP, Suche: %w", err)
	}
	switch len(r.Entries) {
	case 0:
		return Person{}, ErrFalsch
	case 1:
	default:
		return Person{}, errors.New("LDAP: Benutzername ist nicht eindeutig")
	}
	e := r.Entries[0]
	if err := v.Bind(e.DN, passwort); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return Person{}, ErrFalsch
		}
		return Person{}, fmt.Errorf("LDAP, Anmeldung: %w", err)
	}

	p := Person{
		Anbieter: "ldap",
		Kennung:  e.GetEqualFoldAttributeValue(l.Kennung),
		Name:     cmp.Or(strings.TrimSpace(e.GetEqualFoldAttributeValue("givenName")+" "+e.GetEqualFoldAttributeValue("sn")), e.GetEqualFoldAttributeValue("cn"), benutzername),
		Email:    strings.TrimSpace(e.GetEqualFoldAttributeValue(l.Email)),
		Rolle:    l.rolle(e.GetEqualFoldAttributeValues("memberOf")),
	}
	if p.Kennung == "" {
		return Person{}, fmt.Errorf("LDAP: Attribut %s fehlt oder ist nicht lesbar", l.Kennung)
	}
	if p.Rolle == "" {
		return Person{}, ErrKeinZugang
	}
	return p, nil
}

// rolle liefert "", wenn die Person in keiner der beiden Gruppen ist.
func (l LDAP) rolle(gruppen []string) trip.Rolle {
	in := func(gesucht string) bool {
		g, err := ldap.ParseDN(gesucht)
		if err != nil || len(g.RDNs) == 0 {
			return false
		}
		for _, name := range gruppen {
			if dn, err := ldap.ParseDN(name); err == nil && dn.EqualFold(g) {
				return true
			}
		}
		return false
	}
	switch {
	case in(l.GruppeAbrechner):
		return trip.Abrechner
	case in(l.GruppeReisende):
		return trip.Reisender
	}
	return ""
}
