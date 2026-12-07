package audit

import (
	"context"
	"testing"
	"time"
)

func TestReaderReturnsEventsNewestFirst(t *testing.T) {
	db := newAuditDB(t)
	w, when := fixedWriter(t, db)
	ctx := context.Background()

	for _, action := range []string{"user.create", "user.update", "role.create"} {
		if err := w.Record(ctx, Entry{Action: action, EntityType: "user", EntityID: "1"}); err != nil {
			t.Fatalf("Record(%q) devolvió error: %v", action, err)
		}
	}

	events, err := NewReader(db).List(ctx, Filter{})
	if err != nil {
		t.Fatalf("List() devolvió error: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("List() devolvió %d eventos, se esperaban 3", len(events))
	}
	if events[0].Action != "role.create" || events[2].Action != "user.create" {
		t.Errorf("orden inesperado: %q ... %q", events[0].Action, events[2].Action)
	}
	if !events[0].OccurredAt.Equal(when) {
		t.Errorf("occurred_at = %v, se esperaba %v", events[0].OccurredAt, when)
	}
}

func TestReaderFiltersByEntityAndAction(t *testing.T) {
	db := newAuditDB(t)
	w, _ := fixedWriter(t, db)
	ctx := context.Background()

	if err := w.Record(ctx, Entry{Action: "patient.read", EntityType: "patient", EntityID: "42"}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}
	if err := w.Record(ctx, Entry{Action: "patient.update", EntityType: "patient", EntityID: "42"}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}
	if err := w.Record(ctx, Entry{Action: "patient.read", EntityType: "patient", EntityID: "99"}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}

	reader := NewReader(db)
	byEntity, err := reader.ByEntity(ctx, "patient", "42", 10)
	if err != nil {
		t.Fatalf("ByEntity() devolvió error: %v", err)
	}
	if len(byEntity) != 2 {
		t.Errorf("ByEntity() devolvió %d eventos, se esperaban 2", len(byEntity))
	}

	byAction, err := reader.List(ctx, Filter{Action: "patient.read"})
	if err != nil {
		t.Fatalf("List() devolvió error: %v", err)
	}
	if len(byAction) != 2 {
		t.Errorf("List(Action=patient.read) devolvió %d eventos, se esperaban 2", len(byAction))
	}
}

func TestReaderResolvesActorName(t *testing.T) {
	db := newAuditDB(t)
	w, when := fixedWriter(t, db)
	ctx := context.Background()

	res, err := db.ExecContext(ctx,
		"INSERT INTO users (username, full_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
		"ana", "Ana Pérez", "hash", when.Format(time.RFC3339Nano), when.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("no se pudo preparar el usuario: %v", err)
	}
	actorID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("no se pudo obtener el id del usuario: %v", err)
	}

	if err := w.Record(ctx, Entry{ActorID: actorID, Action: "user.update", EntityType: "user", EntityID: "1"}); err != nil {
		t.Fatalf("Record() devolvió error: %v", err)
	}

	events, err := NewReader(db).List(ctx, Filter{ActorID: actorID})
	if err != nil {
		t.Fatalf("List() devolvió error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("List() devolvió %d eventos, se esperaba 1", len(events))
	}
	if events[0].ActorName != "Ana Pérez" {
		t.Errorf("ActorName = %q, se esperaba %q", events[0].ActorName, "Ana Pérez")
	}
}

func TestReaderRespectsLimitAndDefault(t *testing.T) {
	db := newAuditDB(t)
	w, _ := fixedWriter(t, db)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if err := w.Record(ctx, Entry{Action: "user.update", EntityType: "user", EntityID: "1"}); err != nil {
			t.Fatalf("Record() devolvió error: %v", err)
		}
	}

	events, err := NewReader(db).List(ctx, Filter{Limit: 2})
	if err != nil {
		t.Fatalf("List() devolvió error: %v", err)
	}
	if len(events) != 2 {
		t.Errorf("List(Limit=2) devolvió %d eventos, se esperaban 2", len(events))
	}

	events, err = NewReader(db).List(ctx, Filter{})
	if err != nil {
		t.Fatalf("List() devolvió error: %v", err)
	}
	if len(events) != 5 {
		t.Errorf("List() sin límite devolvió %d eventos, se esperaban 5", len(events))
	}
}

// TestRecordReadUsesAPredictableAction fija el nombre de la acción de lectura:
// el historial de accesos a una historia clínica se consulta por entidad y acción.
func TestRecordReadUsesAPredictableAction(t *testing.T) {
	db := newAuditDB(t)
	w, _ := fixedWriter(t, db)
	ctx := context.Background()

	if err := w.RecordRead(ctx, 0, "patient", "42", `{"reason":"consulta"}`); err != nil {
		t.Fatalf("RecordRead() devolvió error: %v", err)
	}

	events, err := NewReader(db).List(ctx, Filter{Action: "patient.read", EntityType: "patient", EntityID: "42"})
	if err != nil {
		t.Fatalf("List() devolvió error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("la lectura no quedó registrada: %+v", events)
	}
	if events[0].Details != `{"reason":"consulta"}` {
		t.Errorf("Details = %q", events[0].Details)
	}
}
