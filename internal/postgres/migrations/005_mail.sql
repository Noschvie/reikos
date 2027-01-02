-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

ALTER TABLE benutzer
	ADD COLUMN email      text        NOT NULL DEFAULT '',   -- aus dem Verzeichnis, leer = keine
	ADD COLUMN angemeldet timestamptz NOT NULL DEFAULT now(); -- zuletzt

-- Postausgang: Einträge entstehen zusammen mit dem Schritt, den sie melden,
-- und verschwinden nach dem Versand.
CREATE TABLE emails (
	id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	an        text NOT NULL,
	betreff   text NOT NULL,
	inhalt    text NOT NULL,
	angelegt  timestamptz NOT NULL DEFAULT now(),
	versuche  integer NOT NULL DEFAULT 0,
	naechster timestamptz DEFAULT now(), -- leer = aufgegeben
	fehler    text NOT NULL DEFAULT ''   -- vom letzten Versuch
);
