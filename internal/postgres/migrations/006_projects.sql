-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

CREATE TABLE projekte (
	id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	nummer   text    NOT NULL, -- ohne Leerzeichen, ändert sich nie
	name     text    NOT NULL,
	gesperrt boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX projekte_nummer ON projekte (lower(nummer));

-- Was auf bestehenden Reisen steht, bleibt wählbar.
INSERT INTO projekte (nummer, name)
SELECT DISTINCT split_part(projekt, ' ', 1), coalesce(nullif(substr(projekt, strpos(projekt || ' ', ' ') + 1), ''), projekt)
FROM reisen
ON CONFLICT DO NOTHING;

-- reisen.projekt hält weiter die Bezeichnung zum Zeitpunkt des Antrags fest.
-- Der Verweis verhindert, dass ein Projekt mit Reisen gelöscht wird.
ALTER TABLE reisen ADD COLUMN projekt_id bigint REFERENCES projekte;
UPDATE reisen r SET projekt_id = p.id FROM projekte p WHERE lower(p.nummer) = lower(split_part(r.projekt, ' ', 1));
ALTER TABLE reisen ALTER COLUMN projekt_id SET NOT NULL;
CREATE INDEX reisen_projekt ON reisen (projekt_id);
