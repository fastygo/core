package panel

import (
	"context"
	"strings"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

func TestScrubHistoryPIIRerunsWhenNewFieldMarkedPII(t *testing.T) {
	ctx := context.Background()
	m, err := meta.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	// Seed a legacy history row containing a name and an email.
	if err := m.AddHistory(ctx, "default", "alice", "sales", "contacts", "c1", "created",
		nil, map[string]any{"name": "Ivan Petrov", "email": "ivan@example.test"}); err != nil {
		t.Fatal(err)
	}

	res := []schema.Resource{{
		Dataset:    "sales",
		Collection: "contacts",
		Fields: []schema.Field{
			{Name: "name", Type: "string", PII: false},
			{Name: "email", Type: "string", PII: true},
		},
	}}
	p := &Panel{meta: m}

	// First scrub redacts email, leaves name intact.
	if err := p.scrubHistoryPIIFor(ctx, res); err != nil {
		t.Fatalf("first scrub: %v", err)
	}
	rows, err := m.AllHistoryRows(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows after first scrub: %v %v", rows, err)
	}
	if strings.Contains(rows[0].After, "example.test") {
		t.Fatalf("expected email scrubbed, got %s", rows[0].After)
	}
	if !strings.Contains(rows[0].After, "Ivan Petrov") {
		t.Fatalf("expected non-PII name preserved, got %s", rows[0].After)
	}

	// Now mark name as PII: the hash key changes, so ScrubHistoryPII re-runs automatically.
	res[0].Fields[0].PII = true
	if err := p.scrubHistoryPIIFor(ctx, res); err != nil {
		t.Fatalf("second scrub: %v", err)
	}
	rows, err = m.AllHistoryRows(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows after second scrub: %v %v", rows, err)
	}
	if strings.Contains(rows[0].After, "Ivan") {
		t.Fatalf("expected newly-PII name scrubbed, got %s", rows[0].After)
	}
}
