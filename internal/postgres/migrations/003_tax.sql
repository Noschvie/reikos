-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

-- Mehrere Umsatzsteuersätze je Beleg, in Promille. Bestehende Belege bekommen
-- eine Position mit ihrem bisherigen Satz und demselben Steuerbetrag.
ALTER TABLE belege
	ADD COLUMN datum      date, -- leer bei Belegen aus älteren Versionen
	ADD COLUMN ausland    boolean NOT NULL DEFAULT false,
	ADD COLUMN positionen jsonb,
	ADD COLUMN abzug      boolean; -- Entscheidung des Abrechners, leer = Vorgabe der Art
UPDATE belege SET positionen = jsonb_build_array(jsonb_build_object(
	'satz', steuer * 10, 'brutto', betrag, 'steuer', round(betrag * steuer / (100 + steuer)::numeric)));
ALTER TABLE belege ALTER COLUMN positionen SET NOT NULL, DROP COLUMN steuer;

-- Entscheidung des Abrechners, ab wann das Taggeld voll steuerpflichtig ist.
ALTER TABLE reisen
	ADD COLUMN pflichtig_ab    date,
	ADD COLUMN pflichtig_nacht boolean NOT NULL DEFAULT false;
