-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

-- Zugang zum Hochladen ohne Anmeldung, über einen QR-Code. Je Reise gilt nur
-- der zuletzt erzeugte.
CREATE TABLE handyzugaenge (
	reise      bigint PRIMARY KEY REFERENCES reisen,
	schluessel bytea NOT NULL UNIQUE, -- SHA-256 des Schlüssels im QR-Code
	ablauf     timestamptz NOT NULL
);

-- Hochgeladene Dateien, zu denen Betrag und Datum noch fehlen. Mit diesen
-- Angaben wird daraus ein Beleg.
CREATE TABLE fotos (
	id    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	reise bigint NOT NULL REFERENCES reisen,
	zeit  timestamptz NOT NULL DEFAULT now(),
	typ   text NOT NULL,
	datei bytea NOT NULL
);
CREATE INDEX fotos_reise ON fotos (reise);
