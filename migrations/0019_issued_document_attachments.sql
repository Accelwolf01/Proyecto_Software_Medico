-- 0019_issued_document_attachments.sql
--
-- Consentimientos informados dentro de la historia clínica: un documento
-- emitido puede registrarse como adjunto de una atención.
--
-- El PDF vive una sola vez en el almacén de documentos emitidos. El adjunto
-- conserva su propia copia content-addressed, porque la historia clínica debe
-- seguir completa aunque el módulo de documentos cambie. La columna
-- issued_document_id deja el vínculo explícito, para no confundir un archivo
-- subido a mano con uno emitido por el sistema.
--
-- Reglas:
--   * Un documento emitido se adjunta como mucho a una atención.
--   * Los adjuntos siguen siendo inmutables (disparadores de 0013).

ALTER TABLE record_attachments
    ADD COLUMN issued_document_id INTEGER REFERENCES issued_documents (id);

CREATE UNIQUE INDEX idx_record_attachments_document
    ON record_attachments (issued_document_id)
    WHERE issued_document_id IS NOT NULL;
