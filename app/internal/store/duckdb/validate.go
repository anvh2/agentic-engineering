package duckdb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
)

const maxBatchRows = 4096

func fingerprint(input any) (string, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return "", fmt.Errorf("encode telemetry fingerprint: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

var allowedAttributeKeys = map[string]struct{}{
	"model": {}, "provider": {}, "harness": {}, "phase": {}, "status": {}, "operation": {},
	"error_code": {}, "component_key": {}, "version": {}, "load_policy": {},
	"simulated": {}, "granularity": {}, "purpose": {}, "duty": {}, "state": {}, "round": {},
	"verdict": {}, "outcome": {}, "resumed": {}, "role": {}, "repository_count": {},
	"bootstrap_bytes": {}, "phase_prompt_bytes": {}, "role_bytes": {}, "knowledge_bytes": {},
	"index_bytes": {}, "selected_documents": {}, "available_documents": {}, "injected_documents": {},
	"native_requests": {}, "tool_calls": {}, "mcp_request_bytes": {}, "mcp_response_bytes": {},
	"knowledge_reads": {}, "repeated_knowledge_reads": {}, "turn_id": {}, "native_session": {},
	"dropped": {}, "failed": {}, "abandoned": {}, "evidence": {}, "signal": {}, "correlation": {},
	"request_id": {}, "input_tokens": {}, "output_tokens": {}, "cache_read_tokens": {},
	"cache_creation_tokens": {}, "reasoning_tokens": {}, "reason": {},
	"injected_bootstrap_bytes": {}, "prompt_bytes": {}, "context_fingerprint": {},
	"failed_phase": {}, "requirement": {}, "repository": {},
	"cause": {}, "limit": {}, "agent": {}, "turn_key": {},
	"message_id": {}, "ordinal": {}, "prompt_tokens": {}, "prompt_growth_tokens": {}, "cache_state": {},
	"cache_state_evidence": {}, "tool": {}, "tool_use_id": {}, "request_ordinal": {}, "completed": {},
	"is_error": {}, "result_bytes": {}, "result_sha256_8": {}, "large_result": {}, "latency_ms": {},
	"request_granularity": {}, "requests_observed": {}, "max_prompt_tokens": {}, "cache_breaks": {},
	"large_tool_results": {}, "first_request_cache_state": {}, "resume_cache_cold": {}, "native_id_dedup": {}, "reconciled": {},
	"output_evidence": {},
	"requested_model": {}, "effective_model": {}, "check": {}, "binary_version": {},
	"configured_effort": {}, "requested_effort": {}, "effective_effort": {}, "model_check": {}, "effort_check": {},
	"trigger": {}, "pre_tokens": {}, "native_compactions": {},
	"classification": {}, "criteria": {}, "rounds_used": {}, "blocker_classes": {},
	"decision": {}, "enforcement": {}, "coverage": {}, "enforcement_guarantee": {}, "limit_micro_usd": {},
	"spend_micro_usd": {}, "reported_records": {}, "unreported_records": {}, "turns_without_usage": {},
	"assignee_model": {}, "assignee_effort": {}, "reviewer_harness": {}, "reviewer_model": {}, "reviewer_effort": {},
	"app_revision": {}, "app_dirty": {}, "app_vcs_known": {}, "native_profile": {},
}

func safeAttributes(attributes map[string]string) (string, error) {
	if attributes == nil {
		return "{}", nil
	}
	if len(attributes) > 64 {
		return "", errors.New("telemetry attributes exceed 64 keys")
	}
	for key, value := range attributes {
		if _, ok := allowedAttributeKeys[key]; ok {
			if value == "" || len(value) > 128 {
				return "", errors.New("invalid telemetry metadata length")
			}
			for _, char := range value {
				if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:/,-", char) {
					return "", errors.New("telemetry metadata requires an identifier")
				}
			}
		} else {
			return "", errors.New("telemetry metadata key is not allowed")
		}
	}
	value, err := json.Marshal(attributes)
	if err != nil {
		return "", fmt.Errorf("encode telemetry attributes: %w", err)
	}
	if len(value) > 16384 {
		return "", errors.New("telemetry attributes exceed 16 KiB")
	}
	return string(value), nil
}

func validateText(value string) error { return observability.ValidateText(value) }

func validEnumKey(value string) bool {
	if value == "" || len(value) > 80 || value[0] < 'A' || value[0] > 'Z' {
		return false
	}
	for _, char := range value {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_", char) {
			return false
		}
	}
	return true
}

func validateBatch(batch observability.Batch) error {
	if batch.Trace.EndedAt != nil && batch.Trace.EndedAt.Before(batch.Trace.StartedAt) {
		return errors.New("invalid trace interval")
	}
	if err := validateText(batch.Trace.Name); err != nil {
		return err
	}
	for _, span := range batch.Spans {
		if err := validateText(span.Name); err != nil {
			return err
		}
	}
	for _, event := range batch.Events {
		if err := validateText(event.Name); err != nil {
			return err
		}
	}
	for _, component := range batch.Context {
		if err := validateText(component.SelectionReason); err != nil {
			return err
		}
	}
	for _, usage := range batch.Usage {
		if err := validateText(usage.ProviderRequestID); err != nil {
			return err
		}
	}
	if batch.Trace.UID == "" || batch.Trace.TraceID == "" || batch.Trace.ProjectID < 1 ||
		batch.Trace.IssueID < 1 || batch.Trace.AttemptID < 1 || batch.Trace.Name == "" ||
		batch.Trace.AttemptNumber < 1 || batch.Trace.StartedAt.IsZero() {
		return errors.New("trace requires uid, trace_id, project, issue, attempt, name and start")
	}
	if len(batch.Trace.TraceID) != 32 || batch.Trace.TraceID == strings.Repeat("0", 32) {
		return errors.New("W3C trace_id must be 32 hexadecimal characters")
	}
	for _, char := range batch.Trace.TraceID {
		if !strings.ContainsRune("0123456789abcdef", char) {
			return errors.New("W3C trace_id must use lowercase hex")
		}
	}
	if len(batch.Spans)+len(batch.Events)+len(batch.Usage)+len(batch.Context)+len(batch.Configurations)+len(batch.Budgets)+len(batch.SpanOutcomes) > maxBatchRows {
		return errors.New("telemetry batch exceeds row limit")
	}
	for _, outcome := range batch.SpanOutcomes {
		if outcome.SpanUID == "" || outcome.EndedAt.IsZero() || outcome.Status == "" || outcome.Status == observability.SpanStatusRunning {
			return fmt.Errorf("invalid span outcome %q", outcome.SpanUID)
		}
		if _, err := safeAttributes(outcome.Attributes); err != nil {
			return err
		}
	}
	if o := batch.TraceOutcome; o != nil && (o.EndedAt.IsZero() || o.Status == "" || o.Status == observability.TraceStatusRunning) {
		return errors.New("invalid trace outcome")
	}
	for _, span := range batch.Spans {
		if span.UID == "" || span.Name == "" || !validEnumKey(span.Kind) || span.Status == "" ||
			span.Source == "" || span.StartedAt.IsZero() || span.UID == span.ParentUID {
			return fmt.Errorf("invalid span %q", span.UID)
		}
		if span.EndedAt != nil && span.EndedAt.Before(span.StartedAt) {
			return errors.New("invalid span interval")
		}
		if _, err := safeAttributes(span.Attributes); err != nil {
			return err
		}
	}
	for _, item := range batch.Events {
		if item.UID == "" || item.SpanUID == "" || item.Name == "" || item.OccurredAt.IsZero() || item.Source == "" {
			return fmt.Errorf("invalid span event %q", item.UID)
		}
		if _, err := safeAttributes(item.Attributes); err != nil {
			return err
		}
	}
	for _, item := range batch.Usage {
		if item.UID == "" || item.SpanUID == "" || item.Harness == "" || item.Model == "" || item.ObservedAt.IsZero() {
			return fmt.Errorf("invalid usage %q", item.UID)
		}
		if item.CostKind == observability.CostKindUnknown && item.CostMicroUSD != nil ||
			item.CostKind != observability.CostKindUnknown && item.CostMicroUSD == nil {
			return fmt.Errorf("usage %q: cost coverage disagrees with amount", item.UID)
		}
	}
	for _, item := range batch.Context {
		if item.LoadPolicy != "" && !validEnumKey(item.LoadPolicy) {
			return errors.New("invalid context load policy")
		}
		validAction := false
		switch item.Action {
		case "AVAILABLE", "SELECTED", "INJECTED", "REUSED", "READ", "SKIPPED", "RETRIEVED":
			validAction = true
		}
		if item.UID == "" || item.ComponentKey == "" || !validEnumKey(item.Kind) || !validAction ||
			item.Source == "" || item.OccurredAt.IsZero() {
			return fmt.Errorf("invalid context component %q", item.UID)
		}
	}
	for _, item := range batch.Configurations {
		if item.UID == "" || item.Fingerprint == "" || item.CapturedAt.IsZero() {
			return fmt.Errorf("invalid configuration snapshot %q", item.UID)
		}
		if _, err := safeAttributes(item.Metadata); err != nil {
			return err
		}
	}
	for _, item := range batch.Budgets {
		if item.UID == "" || item.Currency != "USD" || item.CoverageStatus == "" || item.RecordedAt.IsZero() {
			return fmt.Errorf("invalid budget snapshot %q", item.UID)
		}
	}
	return nil
}

func insertImmutable(ctx context.Context, transaction *sql.Tx, uid, insertSQL, selectSQL string, args ...any) (int64, error) {
	checksum, err := fingerprint(args)
	if err != nil {
		return 0, err
	}
	parameters := make([]any, 0, len(args)+2)
	parameters = append(parameters, uid, checksum)
	parameters = append(parameters, args...)
	if _, err := transaction.ExecContext(ctx, insertSQL, parameters...); err != nil {
		return 0, err
	}
	var (
		id             int64
		storedChecksum string
	)
	if err := transaction.QueryRowContext(ctx, selectSQL, uid).Scan(&id, &storedChecksum); err != nil {
		return 0, err
	}
	if storedChecksum != checksum {
		return 0, fmt.Errorf("%w: %q", observability.ErrConflictingReplay, uid)
	}
	return id, nil
}

func mergeAttributes(stored, completion string) (string, error) {
	var base, extra map[string]string
	if err := json.Unmarshal([]byte(stored), &base); err != nil {
		return "", fmt.Errorf("decode stored span attributes: %w", err)
	}
	if err := json.Unmarshal([]byte(completion), &extra); err != nil {
		return "", fmt.Errorf("decode completion attributes: %w", err)
	}
	maps.Copy(base, extra)
	merged, err := json.Marshal(base)
	if err != nil {
		return "", fmt.Errorf("encode span attributes: %w", err)
	}
	return string(merged), nil
}

func findSpan(ctx context.Context, transaction *sql.Tx, traceID int64, uid string) (int64, string, error) {
	if uid == "" {
		return 0, "", errors.New("span uid is required")
	}
	var (
		id   int64
		kind string
	)
	err := transaction.QueryRowContext(ctx,
		`SELECT id, kind FROM spans WHERE trace_id = ? AND uid = ?`, traceID, uid).Scan(&id, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", fmt.Errorf("span %q does not exist in this trace", uid)
	}
	return id, kind, err
}

func optionalString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func utc(value time.Time) time.Time {
	return value.UTC()
}

func optionalUTC(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC()
}
