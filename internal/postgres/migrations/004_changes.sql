-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Was bei einem Eintrag geändert wurde: Feld, alter und neuer Wert.
ALTER TABLE verlauf ADD COLUMN aenderungen jsonb NOT NULL DEFAULT '[]';
