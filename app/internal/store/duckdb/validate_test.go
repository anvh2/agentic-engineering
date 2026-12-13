package duckdb

import (
	"strings"
	"testing"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"

	fixtures "github.com/anvh2/agentic-engineering/app/tests/fixtures/observability"
)

func TestValidateBatch(t *testing.T) {
	cases := []struct {
		name      string
		change    func(*observabilityapi.Batch)
		wantError bool
	}{
		{name: "valid"},
		{name: "missing trace id", change: func(b *observabilityapi.Batch) { b.Trace.TraceID = "" }, wantError: true},
		{
			name:      "all-zero trace id",
			change:    func(b *observabilityapi.Batch) { b.Trace.TraceID = strings.Repeat("0", 32) },
			wantError: true,
		},
		{
			name:      "bad span parent",
			change:    func(b *observabilityapi.Batch) { b.Spans[0].ParentUID = "span-1" },
			wantError: true,
		},
		{
			name:      "raw prompt in attributes",
			change:    func(b *observabilityapi.Batch) { b.Spans[0].Attributes["raw_prompt"] = "credential" },
			wantError: true,
		},
		{
			name: "cost without coverage",
			change: func(b *observabilityapi.Batch) {
				amount := int64(100)
				b.Usage = []observability.SpanUsage{{
					UID:          "usage-1",
					SpanUID:      "span-1",
					Provider:     "CLAUDE",
					Model:        "test",
					ObservedAt:   b.Trace.StartedAt,
					CostKind:     "UNAVAILABLE",
					CostMicroUSD: &amount,
				}}
			},
			wantError: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := fixtures.Batch()
			if tc.change != nil {
				tc.change(&value)
			}
			err := validateBatch(value)
			if (err != nil) != tc.wantError {
				t.Fatalf("validateBatch() error %v, wantError %t", err, tc.wantError)
			}
		})
	}
}

func TestFingerprintIsStableAndDetectsChangedIntent(t *testing.T) {
	first, err := fingerprint(map[string]string{"a": "1", "b": "2"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fingerprint(map[string]string{"b": "2", "a": "1"})
	if err != nil {
		t.Fatal(err)
	}
	changed, err := fingerprint(map[string]string{"b": "2", "a": "3"})
	if err != nil {
		t.Fatal(err)
	}
	if first != second || first == changed {
		t.Fatalf("fingerprints incorrect: %s, %s, %s", first, second, changed)
	}
}

func TestSafeAttributes(t *testing.T) {
	value, err := safeAttributes(nil)
	if err != nil || value != "{}" {
		t.Fatalf("empty attributes: %q %v", value, err)
	}
	for _, key := range []string{"access_token", "password", "raw_output", "prompt", "private_key"} {
		if _, err := safeAttributes(map[string]string{key: "sensitive"}); err == nil {
			t.Errorf("key %s should be rejected", key)
		}
	}
	if _, err := safeAttributes(map[string]string{"safe": strings.Repeat("a", 513)}); err == nil {
		t.Fatal("oversized attribute accepted")
	}
}

func TestMetadataAllowlist(t *testing.T) {
	if _, err := safeAttributes(map[string]string{"model": "claude-sonnet-4-6"}); err != nil {
		t.Fatal(err)
	}
	for _, attributes := range []map[string]string{
		{"unknown": "value"},
		{"model": "raw prompt text"},
		{"model": "line\nbreak"},
		{"model": strings.Repeat("a", 129)},
	} {
		if _, err := safeAttributes(attributes); err == nil {
			t.Fatal("unsafe metadata accepted")
		}
	}
}

func TestSensitiveTextRejected(t *testing.T) {
	for _, value := range []string{"Bearer synthetic", "password=synthetic", "line\nbreak", strings.Repeat("a", 513)} {
		batch := fixtures.Batch()
		batch.Trace.Name = value
		if err := validateBatch(batch); err == nil {
			t.Fatal("unsafe trace name accepted")
		}
	}
}
