// SPDX-FileCopyrightText: 2027 Noschvie
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package pgtest stellt Tests eine leere Datenbank bereit.
package pgtest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Noschvie/reikos/internal/postgres"
)

// Adresse legt ein eigenes, leeres Schema an, das nach dem Test verschwindet.
// Die Tests brauchen ein echtes PostgreSQL und werden nie still übersprungen.
func Adresse(t *testing.T) string {
	t.Helper()
	server := os.Getenv("TEST_DATENBANK")
	if server == "" {
		t.Fatal("TEST_DATENBANK fehlt, siehe README, Abschnitt Entwickeln")
	}
	schema := "test_" + strings.ToLower(rand.Text())
	tu := func(anweisung string) {
		t.Helper()
		c, err := pgx.Connect(context.Background(), server)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close(context.Background())
		if _, err := c.Exec(context.Background(), anweisung); err != nil {
			t.Fatal(err)
		}
	}
	tu("CREATE SCHEMA " + schema)
	t.Cleanup(func() { tu("DROP SCHEMA " + schema + " CASCADE") })
	u, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// Oeffne verbindet sich mit einer Datenbank, bis der Test endet.
func Oeffne(t *testing.T, adresse string) *postgres.DB {
	t.Helper()
	db, err := postgres.Oeffne(t.Context(), adresse)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
