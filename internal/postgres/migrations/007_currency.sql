-- SPDX-FileCopyrightText: 2027 Noschvie
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Belege in fremder Währung: Währung, Betrag, Kurs und sein Datum. Leer bei
-- Belegen in Euro. betrag und positionen sind immer in Euro.
ALTER TABLE belege ADD COLUMN fremd jsonb;
