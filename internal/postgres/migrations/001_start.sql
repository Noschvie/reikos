-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

CREATE TABLE benutzer (
	id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	anbieter text NOT NULL,
	kennung  text NOT NULL,
	name     text NOT NULL,
	rolle    text NOT NULL,
	UNIQUE (anbieter, kennung)
);

CREATE TABLE sitzungen (
	schluessel bytea PRIMARY KEY, -- SHA-256 des Schlüssels im Cookie
	benutzer   bigint NOT NULL REFERENCES benutzer,
	ablauf     timestamptz NOT NULL
);

CREATE TABLE reisen (
	id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	nummer      text NOT NULL UNIQUE,
	inhaber     bigint NOT NULL REFERENCES benutzer,
	stand       text NOT NULL,
	ziel        text NOT NULL,
	projekt     text NOT NULL,
	zweck       text NOT NULL,
	adresse     text NOT NULL,
	von         timestamp NOT NULL, -- Ortszeit
	bis         timestamp NOT NULL, -- Ortszeit
	fahrt       text NOT NULL,
	kilometer   integer NOT NULL,
	naechtigung text NOT NULL,
	berechnung  jsonb NOT NULL
);
CREATE INDEX reisen_inhaber ON reisen (inhaber);

CREATE TABLE belege (
	id     bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	reise  bigint NOT NULL REFERENCES reisen,
	art    text NOT NULL,
	name   text NOT NULL,
	betrag bigint NOT NULL CHECK (betrag > 0), -- Cent
	steuer integer NOT NULL,                   -- Prozent
	typ    text NOT NULL,
	datei  bytea NOT NULL
);
CREATE INDEX belege_reise ON belege (reise);

CREATE TABLE verlauf (
	id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	reise     bigint NOT NULL REFERENCES reisen,
	zeit      timestamptz NOT NULL DEFAULT now(),
	benutzer  bigint NOT NULL REFERENCES benutzer,
	nach      text NOT NULL,
	bemerkung text NOT NULL
);
CREATE INDEX verlauf_reise ON verlauf (reise);
