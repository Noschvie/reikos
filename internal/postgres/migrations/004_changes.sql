-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

-- Was bei einem Eintrag geändert wurde: Feld, alter und neuer Wert.
ALTER TABLE verlauf ADD COLUMN aenderungen jsonb NOT NULL DEFAULT '[]';
