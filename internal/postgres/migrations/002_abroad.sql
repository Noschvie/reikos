-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

-- Bisher gab es vier feste Ziele, nur München lag im Ausland.
ALTER TABLE reisen
	ADD COLUMN land     text,      -- Schlüssel in saetze.json
	ADD COLUMN ausreise timestamp, -- Ortszeit in Österreich, wie einreise
	ADD COLUMN einreise timestamp,
	ADD COLUMN weitere  jsonb NOT NULL DEFAULT '[]';
UPDATE reisen SET land = CASE ziel WHEN 'München' THEN 'DE' ELSE 'AT' END;
ALTER TABLE reisen ALTER COLUMN land SET NOT NULL;
