package workflow

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

func writePatch(path, patch string) (resultErr error) {
	file, err := os.CreateTemp(filepath.Dir(path), "patch-*")
	if err != nil {
		return err
	}
	defer func() {
		if resultErr == nil {
			return
		}
		cleanup := os.Remove(file.Name())
		if !errors.Is(cleanup, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, cleanup)
		}
	}()
	_, err = file.WriteString(patch)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s *service) restorePatchPreview(repository *executionapi.RepositoryState) {
	logger := s.log.WithName("Workflow.restorePatchPreview").WithValues("repository_id", repository.Checkout.RepositoryID)
	path := repository.Checkout.PatchPath
	if path == "" || filepath.Dir(path) != s.evidenceDir {
		return
	}
	content, err := os.ReadFile(path)
	if err != nil {
		logger.Error(err, "os.ReadFile")
		return
	}
	if fmt.Sprintf("%x", sha256.Sum256(content)) != repository.Checkout.PatchChecksum {
		logger.Error(erp.IssueStale, "persisted patch digest mismatch")
		return
	}
	if len(content) > maxPatchPreview {
		content = content[:maxPatchPreview]
		repository.Checkout.PatchTruncated = true
	}
	repository.Patch = strings.ToValidUTF8(string(content), "")
}

func commandTelemetryNote(agentName string, report exemodels.TurnReport) string {
	switch report.CommandTelemetry {
	case agent.CommandTelemetryReconciled:
		return fmt.Sprintf("%s's native stream omitted %d command(s) that ran inside batched calls; they were recovered from the Codex session record", agentName, report.CommandsReconciled)
	case agent.CommandTelemetryPartial:
		return fmt.Sprintf("%s's command evidence is partial: %s", agentName, report.CommandTelemetryReason)
	case agent.CommandTelemetryUnavailable:
		return fmt.Sprintf("%s's command evidence could not be checked against the Codex session record (%s); commands inside batched calls cannot be ruled out", agentName, report.CommandTelemetryReason)
	}
	return ""
}
