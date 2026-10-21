package historycopy

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/clinical"
	"github.com/Accelwolf01/Proyecto_Software_Medico/internal/patients"
)

func TestDeliverWithLegalBasisRequiresDeceasedTitular(t *testing.T) {
	h := newHarness(t)
	actor := h.seedUser(t, "ana", "Dra. Ana Ríos")
	patient := h.seedPatient(t, "Juana Pérez", "10203040")
	encounter, err := h.clinical.CreateEncounter(h.ctx, actor, clinical.EncounterInput{
		PatientID: patient.ID, Content: "Atención.",
	})
	if err != nil {
		t.Fatalf("crear la atención: %v", err)
	}
	if _, err := h.clinical.Sign(h.ctx, actor, encounter.ID); err != nil {
		t.Fatalf("firmar la atención: %v", err)
	}

	request := Input{
		PatientID:             patient.ID,
		Scope:                 ScopeTotal,
		RecipientName:         "Carlos Pérez",
		RecipientDocument:     "99887766",
		RecipientRelationship: RecipientRepresentative,
		LegalBasis:            LegalSpouse,
		Medium:                MediumElectronic,
	}
	if _, err := h.service.Deliver(h.ctx, actor, request); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("un titular vivo no habilita el acceso del causahabiente: %v", err)
	}

	if _, err := h.patients.MarkDeceased(h.ctx, actor, patient.ID, patients.DeceasedInput{
		Date: "2026-03-01", Reason: "Certificado de defunción 1234",
	}); err != nil {
		t.Fatalf("marcar el fallecimiento: %v", err)
	}

	delivery, err := h.service.Deliver(h.ctx, actor, request)
	if err != nil {
		t.Fatalf("entregar la copia al causahabiente: %v", err)
	}
	if delivery.LegalBasis != LegalSpouse {
		t.Fatalf("la base legal no quedó en la constancia: %+v", delivery)
	}
	stored, _, _, err := h.service.OpenFile(h.ctx, delivery.ID)
	if err != nil {
		t.Fatalf("abrir la constancia: %v", err)
	}
	if stored.LegalBasis != LegalSpouse {
		t.Fatalf("la base legal no se conservó al releer: %+v", stored)
	}

	data, err := os.ReadFile(h.service.archivePath(delivery.ContentSHA256))
	if err != nil {
		t.Fatalf("leer el ZIP entregado: %v", err)
	}
	// zip.NewReader sobre un io.ReaderAt mantiene todo en memoria y no abre ningún
	// descriptor del sistema, así que Windows no retiene handles al final del test.
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("abrir el ZIP en memoria: %v", err)
	}
	pdf, err := archive.File[0].Open()
	if err != nil {
		t.Fatalf("abrir el PDF: %v", err)
	}
	content, err := io.ReadAll(pdf)
	_ = pdf.Close()
	if err != nil {
		t.Fatalf("leer el PDF: %v", err)
	}
	if !bytes.Contains(pdfText(t, content), []byte("Base legal")) ||
		!bytes.Contains(pdfText(t, content), []byte("c\xf3nyuge")) {
		t.Fatal("el PDF de la copia no declara la base legal del causahabiente")
	}

	request.LegalBasis = "sobrino"
	if _, err := h.service.Deliver(h.ctx, actor, request); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("una base legal desconocida debe rechazarse: %v", err)
	}
	request.LegalBasis = LegalHeir
	request.RecipientRelationship = RecipientTitular
	if _, err := h.service.Deliver(h.ctx, actor, request); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("el causahabiente no puede entregarse como titular: %v", err)
	}
}

// pdfText devuelve el texto de un PDF descomprimiendo sus flujos, porque fpdf
// comprime el contenido de la página y buscar en el archivo crudo no alcanza.
func pdfText(t *testing.T, content []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	rest := content
	for {
		idx := bytes.Index(rest, []byte("stream"))
		if idx < 0 {
			break
		}
		rest = rest[idx+len("stream"):]
		rest = bytes.TrimLeft(rest, "\r\n")
		end := bytes.Index(rest, []byte("endstream"))
		if end < 0 {
			break
		}
		raw := rest[:end]
		rest = rest[end+len("endstream"):]
		if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
			decompressed, err := io.ReadAll(zr)
			_ = zr.Close()
			if err == nil {
				out.Write(decompressed)
				continue
			}
		}
		out.Write(raw)
	}
	return out.Bytes()
}
