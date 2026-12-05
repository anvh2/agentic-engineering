package duckdb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const maxBatchRows = 4096

func fingerprint(input any) (string, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return "", fmt.Errorf("encode telemetry fingerprint: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// allowedAttributeKeys lists identifier-valued metadata. Prompts, paths, tool
// output and source code never belong here; sizes and counts are numerals.
var allowedAttributeKeys = map[string]struct{}{
	"model": {}, "provider": {}, "harness": {}, "phase": {}, "status": {}, "operation": {},
	"error_code": {}, "component_key": {}, "version": {}, "load_policy": {},
	"simulated": {}, "granularity": {}, "purpose": {}, "duty": {}, "state": {}, "round": {},
	"verdict": {}, "outcome": {}, "resumed": {}, "role": {}, "repository_count": {},
	"bootstrap_bytes": {}, "phase_prompt_bytes": {}, "role_bytes": {}, "knowledge_bytes": {},
	"index_bytes": {}, "selected_documents": {}, "available_documents": {}, "injected_documents": {},
	"native_requests": {}, "tool_calls": {}, "mcp_request_bytes": {}, "mcp_response_bytes": {},
	"knowledge_reads": {}, "repeated_knowledge_reads": {}, "turn_id": {}, "native_session": {},
	// Loss markers and provider-telemetry evidence: identifiers and counts only.
	"dropped": {}, "failed": {}, "abandoned": {}, "evidence": {}, "signal": {}, "correlation": {},
	"request_id": {}, "input_tokens": {}, "output_tokens": {}, "cache_read_tokens": {},
	"cache_creation_tokens": {}, "reasoning_tokens": {}, "reason": {},
	"injected_bootstrap_bytes": {}, "prompt_bytes": {}, "context_fingerprint": {},
	// Failure location: identifiers only.
	"failed_phase": {}, "requirement": {}, "repository": {},
	// Per-request and per-tool native evidence: provider IDs, counts, sizes,
	// digests and derived states. Never prompts, tool input or tool output.
	"message_id": {}, "ordinal": {}, "prompt_tokens": {}, "prompt_growth_tokens": {}, "cache_state": {},
	"cache_state_evidence": {}, "tool": {}, "tool_use_id": {}, "request_ordinal": {}, "completed": {},
	"is_error": {}, "result_bytes": {}, "result_sha256_8": {}, "large_result": {}, "latency_ms": {},
	"request_granularity": {}, "requests_observed": {}, "max_prompt_tokens": {}, "cache_breaks": {},
	"large_tool_results": {}, "first_request_cache_state": {}, "resume_cache_cold": {}, "native_id_dedup": {}, "reconciled": {},
	// Configured, requested and effective model and reasoning effort.
	"requested_model": {}, "effective_model": {}, "check": {}, "binary_version": {},
	"configured_effort": {}, "requested_effort": {}, "effective_effort": {}, "model_check": {}, "effort_check": {},
	// Native context compaction reports.
	"trigger": {}, "pre_tokens": {}, "native_compactions": {},
	// Review blocker classification: kinds and criterion IDs.
	"classification": {}, "criteria": {}, "rounds_used": {}, "blocker_classes": {},
	// Budget decisions: modes, coverage and integer micro-USD amounts.
	"decision": {}, "enforcement": {}, "coverage": {}, "enforcement_guarantee": {}, "limit_micro_usd": {},
	"spend_micro_usd": {}, "reported_records": {}, "unreported_records": {}, "turns_without_usage": {},
	// Execution configuration snapshot.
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
				// ',' joins identifier lists such as criterion IDs; there is
				// still no whitespace, so prose cannot be stored.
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

func validateText(value string) error {
	if len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
		return errors.New("invalid telemetry text length or control character")
	}
	lower := strings.ToLower(value)
	for _, marker := range []string{"bearer ", "-----begin ", "api_key=", "password=", "access_token=", "sk-ant-", "ghp_", "github_pat_"} {
		if strings.Contains(lower, marker) {
			return errors.New("telemetry text contains prohibited content")
		}
	}
	return nil
}

// validEnumKey permits extensible enum values without accepting display labels.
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

func validateBatch(batch Batch) error {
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
	for _, evidence := range batch.Acceptance {
		if err := validateText(evidence.EvidenceRef); err != nil {
			return err
		}
	}
	for _, artifact := range batch.Delivery {
		if err := validateText(artifact.ArtifactRef); err != nil {
			return err
		}
	}
	for _, usage := range batch.Usage {
		if err := validateText(usage.ProviderRequestID); err != nil {
			return err
		}
	}
	if batch.Trace.UID == "" || batch.Trace.TraceID == "" || batch.Trace.ProjectUID == "" ||
		batch.Trace.IssueUID == "" || batch.Trace.ExecutionUID == "" || batch.Trace.Name == "" ||
		batch.Trace.Attempt < 1 || batch.Trace.StartedAt.IsZero() {
		return errors.New("trace requires uid, trace_id, project, issue, execution, name, attempt and start")
	}
	if len(batch.Trace.TraceID) != 32 || batch.Trace.TraceID == strings.Repeat("0", 32) {
		return errors.New("W3C trace_id must be 32 hexadecimal characters")
	}
	for _, char := range batch.Trace.TraceID {
		if !strings.ContainsRune("0123456789abcdef", char) {
			return errors.New("W3C trace_id must use lowercase hex")
		}
	}
	if len(batch.Spans)+len(batch.Events)+len(batch.Usage)+len(batch.Context)+len(batch.Configurations)+len(batch.Budgets)+len(batch.Agents)+len(batch.Turns)+len(batch.Knowledge)+len(batch.Acceptance)+len(batch.Delivery) > maxBatchRows {
		return errors.New("telemetry batch exceeds row limit")
	}
	for _, evidence := range batch.Acceptance {
		if evidence.UID == "" || evidence.CriterionKey == "" || evidence.ObservedAt.IsZero() ||
			(evidence.Verdict != "PASSED" && evidence.Verdict != "FAILED" && evidence.Verdict != "UNVERIFIED") {
			return fmt.Errorf("invalid acceptance evidence %q", evidence.UID)
		}
	}
	for _, artifact := range batch.Delivery {
		if artifact.UID == "" || artifact.ArtifactRef == "" || artifact.ObservedAt.IsZero() ||
			(artifact.Kind != "COMMIT" && artifact.Kind != "PULL_REQUEST" && artifact.Kind != "CHECK" && artifact.Kind != "PATCH") {
			return fmt.Errorf("invalid delivery artifact %q", artifact.UID)
		}
	}
	for _, access := range batch.Knowledge {
		if access.UID == "" || access.AgentTurnUID == "" || access.ContextComponentUID == "" || access.OccurredAt.IsZero() {
			return fmt.Errorf("invalid knowledge access %q", access.UID)
		}
	}
	for _, agent := range batch.Agents {
		if agent.UID == "" || agent.AgentUID == "" || agent.Role == "" || agent.Harness == "" || agent.CapturedAt.IsZero() {
			return fmt.Errorf("invalid trace agent %q", agent.UID)
		}
	}
	for _, turn := range batch.Turns {
		if turn.UID == "" || turn.TraceAgentUID == "" || turn.SpanUID == "" || turn.Ordinal < 1 || !validEnumKey(turn.Phase) || turn.Status == "" || turn.StartedAt.IsZero() {
			return fmt.Errorf("invalid agent turn %q", turn.UID)
		}
		if turn.EndedAt != nil && turn.EndedAt.Before(turn.StartedAt) {
			return fmt.Errorf("invalid agent turn interval %q", turn.UID)
		}
	}
	for _, outcome := range batch.SpanOutcomes {
		if outcome.UID == "" || outcome.SpanUID == "" || outcome.EndedAt.IsZero() || outcome.Status == "" || outcome.Status == SpanStatusRunning {
			return fmt.Errorf("invalid span outcome %q", outcome.UID)
		}
		if _, err := safeAttributes(outcome.Attributes); err != nil {
			return err
		}
	}
	if o := batch.TraceOutcome; o != nil && (o.UID == "" || o.EndedAt.IsZero() || o.Status == "" || o.Status == TraceStatusRunning) {
		return fmt.Errorf("invalid trace outcome %q", o.UID)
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
		if item.UID == "" || item.SpanUID == "" || item.Provider == "" || item.Model == "" || item.ObservedAt.IsZero() {
			return fmt.Errorf("invalid usage %q", item.UID)
		}
		if item.CostKind == "UNAVAILABLE" && item.CostMicroUSD != nil ||
			item.CostKind != "UNAVAILABLE" && item.CostMicroUSD == nil {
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

func insertImmutable(ctx context.Context, transaction *sql.Tx, uid string, payload any, insertSQL string, selectSQL string, args ...any) (int64, error) {
	// Include resolved foreign keys in the fingerprint so a UID cannot be
	// silently replayed into another trace or parent.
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
		legacy, err := fingerprint(struct {
			Payload    any
			Parameters []any
		}{Payload: payload, Parameters: args})
		if err != nil {
			return 0, err
		}
		if storedChecksum != legacy {
			matched, err := matchesLegacyUsage(storedChecksum, payload, args)
			if err != nil {
				return 0, err
			}
			if !matched {
				return 0, fmt.Errorf("%w: %q", ErrConflictingReplay, uid)
			}
		}
	}
	return id, nil
}

// matchesLegacyUsage preserves exact replay of usage written before migration 003.
func matchesLegacyUsage(checksum string, payload any, args []any) (bool, error) {
	usage, ok := payload.(Usage)
	if !ok || usage.ProviderRequestID != "" || len(args) != 13 {
		return false, nil
	}
	data, err := json.Marshal(usage)
	if err != nil {
		return false, err
	}
	// Preserve the original struct field order used by the legacy hash.
	data = []byte(strings.Replace(string(data), `"ProviderRequestID":"",`, "", 1))
	legacy, err := fingerprint(struct {
		Payload    json.RawMessage
		Parameters []any
	}{Payload: data, Parameters: args[:len(args)-1]})
	return checksum == legacy, err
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
