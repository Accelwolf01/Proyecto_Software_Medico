-- T5.9 - Acceso de familiares y causahabientes cuando el titular falleció.
--
-- La Ley 1581 (art. 24, parágrafo) permite a los familiares o causahabientes
-- acceder a la historia del titular fallecido cuando lo necesiten para defender
-- sus derechos. Para ejercerlo con prueba, la ficha registra el fallecimiento y
-- la constancia de la copia registra la base legal invocada.

ALTER TABLE patients ADD COLUMN deceased_at TEXT;
ALTER TABLE patients ADD COLUMN deceased_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE patients ADD COLUMN deceased_recorded_by INTEGER REFERENCES users(id);
ALTER TABLE patients ADD COLUMN deceased_recorded_at TEXT;

ALTER TABLE history_deliveries ADD COLUMN legal_basis TEXT NOT NULL DEFAULT '';
