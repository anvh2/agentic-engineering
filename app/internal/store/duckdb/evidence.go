package duckdb

import (
	"context"
	"database/sql"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func resolveOptionalSpan(ctx context.Context, transaction *sql.Tx, traceID int64, uid string) (any, error) {
	if uid == "" {
		return nil, nil
	}
	id, _, err := findSpan(ctx, transaction, traceID, uid)
	if err != nil {
		return nil, err
	}
	return id, nil
}

func insertAcceptance(ctx context.Context, transaction *sql.Tx, traceID int64, evidence observability.AcceptanceEvidence) error {
	spanID, err := resolveOptionalSpan(ctx, transaction, traceID, evidence.SpanUID)
	if err != nil {
		return err
	}
	const insertSQL = `INSERT INTO acceptance_evidence (
		uid, payload_sha256, trace_id, span_id, criterion_key, verdict, evidence_ref, observed_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM acceptance_evidence WHERE uid = ?`
	_, err = insertImmutable(ctx, transaction, evidence.UID, evidence, insertSQL, selectSQL,
		traceID, spanID, evidence.CriterionKey, evidence.Verdict, optionalString(evidence.EvidenceRef), utc(evidence.ObservedAt))
	return err
}

func insertDelivery(ctx context.Context, transaction *sql.Tx, traceID int64, artifact observability.DeliveryArtifact) error {
	spanID, err := resolveOptionalSpan(ctx, transaction, traceID, artifact.SpanUID)
	if err != nil {
		return err
	}
	const insertSQL = `INSERT INTO delivery_artifacts (
		uid, payload_sha256, trace_id, span_id, kind, artifact_ref, observed_at
	) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM delivery_artifacts WHERE uid = ?`
	_, err = insertImmutable(ctx, transaction, artifact.UID, artifact, insertSQL, selectSQL,
		traceID, spanID, artifact.Kind, artifact.ArtifactRef, utc(artifact.ObservedAt))
	return err
}
