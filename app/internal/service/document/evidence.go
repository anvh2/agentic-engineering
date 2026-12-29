package document

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// maxCIChecks bounds the check list kept in a CI record.
const maxCIChecks = 500

// AddEvidence checks a record against its bounds and the project, then
// appends it to the plan. The service never runs the command of a check: the
// agent ran it, and the record says so through its provenance.
func (s *service) AddEvidence(ctx context.Context, add api.AddEvidence) (api.Evidence, error) {
	logger := s.log.WithName("Service.AddEvidence").WithValues("document_id", add.PlanID)
	plan, err := s.Get(ctx, add.PlanID, 0)
	if err != nil {
		return api.Evidence{}, err
	}
	if plan.Type != models.DocumentTypePlan {
		return api.Evidence{}, erp.Invalidf("%s is not a plan; evidence belongs to a plan", plan.Key)
	}
	record := api.EvidenceRecord{AddEvidence: add, ProjectID: plan.ProjectID}
	if err := validEvidence(&record); err != nil {
		return api.Evidence{}, err
	}
	if record.Repository != "" || record.Kind != models.EvidenceNote {
		repository, err := s.repository(ctx, plan.ProjectID, record.Repository)
		if err != nil {
			return api.Evidence{}, err
		}
		if err := s.commitExists(ctx, repository, record.CommitSHA); err != nil {
			return api.Evidence{}, err
		}
		record.Repository, record.RepositoryID = repository.Name, repository.ID
	}
	if len(record.Image) > 0 {
		digest := sha256.Sum256(record.Image)
		record.ImageSHA256 = hex.EncodeToString(digest[:])
	}
	item, err := s.cfg.Store.AddEvidence(ctx, record, uuid.NewString())
	if err != nil {
		logger.Error(err, "Store.AddEvidence")
		return api.Evidence{}, erp.Internal
	}
	s.changed(plan.ID)
	return item, nil
}

// validEvidence checks what needs no lookup and normalises the text: the
// output keeps its last bytes, and every text is valid UTF-8.
func validEvidence(record *api.EvidenceRecord) error {
	if record.RecordedBy == "" || record.Role == "" {
		return erp.Invalidf("evidence records who recorded it and in which role")
	}
	if want := provenanceOf(record.Kind); want == "" {
		return erp.Invalidf("evidence kind is one of %s", kindNames())
	} else if record.Provenance != want {
		return erp.Invalidf("%s evidence has provenance %s", record.Kind, want)
	}
	record.Summary = strings.TrimSpace(record.Summary)
	if record.Summary == "" {
		return erp.Invalidf("evidence needs its %s", summaryName(record.Kind))
	}
	if !utf8.ValidString(record.Summary + record.Detail.Scenario + record.RecordedBy + record.Role) {
		return erp.Invalidf("evidence is UTF-8 text")
	}
	if limit := summaryLimit(record.Kind); len(record.Summary) > limit {
		return erp.Invalidf("the %s is longer than %d bytes", summaryName(record.Kind), limit)
	}
	if len(record.Detail.Scenario) > api.MaxScenarioBytes {
		return erp.Invalidf("the scenario is longer than %d bytes", api.MaxScenarioBytes)
	}
	record.Output = tail(record.Output, api.MaxOutputBytes)
	if record.CommitSHA != "" && !workspace.ValidCommitHash(record.CommitSHA) {
		return erp.Invalidf("%q is not a full lower-case commit hash", record.CommitSHA)
	}
	switch record.Kind {
	case models.EvidenceNote:
		if (record.Repository == "") != (record.CommitSHA == "") {
			return erp.Invalidf("a note names both a repository and a commit, or neither")
		}
	case models.EvidenceCheck:
		if record.Detail.ExitCode == nil {
			return erp.Invalidf("a check records the exit code of its command")
		}
		fallthrough
	case models.EvidenceCI:
		if record.CommitSHA == "" {
			return erp.Invalidf("%s evidence is bound to a commit", record.Kind)
		}
	case models.EvidenceScreenshot:
		if record.CommitSHA == "" {
			return erp.Invalidf("%s evidence is bound to a commit", record.Kind)
		}
		return validImage(record)
	}
	if len(record.Image) > 0 {
		return erp.Invalidf("only a screenshot carries an image")
	}
	if len(record.Detail.Checks) > maxCIChecks {
		record.Detail.Checks = record.Detail.Checks[:maxCIChecks]
	}
	return nil
}

func validImage(record *api.EvidenceRecord) error {
	switch {
	case len(record.Image) == 0:
		return erp.Invalidf("a screenshot carries an image")
	case len(record.Image) > api.MaxImageBytes:
		return erp.Invalidf("the image is larger than %d MB", api.MaxImageBytes>>20)
	}
	if record.ImageMime = api.ImageMime(record.Image); record.ImageMime == "" {
		return erp.Invalidf("the image is not a PNG or a JPEG")
	}
	return nil
}

func provenanceOf(kind models.EvidenceKind) models.EvidenceProvenance {
	switch kind {
	case models.EvidenceCI:
		return models.ProvenanceAntra
	case models.EvidenceCheck, models.EvidenceScreenshot, models.EvidenceNote:
		return models.ProvenanceAgent
	}
	return ""
}

func kindNames() string {
	names := make([]string, len(models.EvidenceKinds))
	for i, kind := range models.EvidenceKinds {
		names[i] = string(kind)
	}
	return strings.Join(names, ", ")
}

func summaryName(kind models.EvidenceKind) string {
	switch kind {
	case models.EvidenceCheck:
		return "command"
	case models.EvidenceScreenshot:
		return "caption"
	case models.EvidenceNote:
		return "note"
	}
	return "summary"
}

func summaryLimit(kind models.EvidenceKind) int {
	switch kind {
	case models.EvidenceCheck:
		return api.MaxCommandBytes
	case models.EvidenceScreenshot:
		return api.MaxCaptionBytes
	}
	return api.MaxNoteBodyBytes
}

// tail keeps the last limit bytes of text, from a character boundary, and
// replaces invalid UTF-8.
func tail(text string, limit int) string {
	if len(text) > limit {
		text = text[len(text)-limit:]
		for len(text) > 0 && !utf8.RuneStart(text[0]) {
			text = text[1:]
		}
	}
	return strings.ToValidUTF8(text, "�")
}

// repository finds a repository the project links, by name and ignoring case.
// An empty name is the project's only repository.
func (s *service) repository(ctx context.Context, projectID int64, name string) (models.Repository, error) {
	logger := s.log.WithName("Service.repository").WithValues("project_id", projectID)
	project, err := s.cfg.Store.Project(ctx, projectID)
	if errors.Is(err, store.ErrMissing) {
		return models.Repository{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Project")
		return models.Repository{}, erp.Internal
	}
	name = strings.TrimSpace(name)
	names := make([]string, len(project.Repositories))
	for i, repository := range project.Repositories {
		names[i] = repository.Name
		if name != "" && strings.EqualFold(repository.Name, name) {
			return repository, nil
		}
	}
	switch {
	case name == "" && len(names) == 1:
		return project.Repositories[0], nil
	case name == "" && len(names) > 1:
		return models.Repository{}, erp.Invalidf("name the repository: %s", strings.Join(names, ", "))
	case name == "":
		return models.Repository{}, erp.Invalidf("the project links no repository")
	}
	return models.Repository{}, erp.Invalidf("repository %q is not linked to the project; it links %s", name, strings.Join(names, ", "))
}

// commitExists checks, with git in the repository's own directory, that the
// commit is one of that repository.
func (s *service) commitExists(ctx context.Context, repository models.Repository, sha string) error {
	logger := s.log.WithName("Service.commitExists").WithValues("repository", repository.Name)
	if s.cfg.CommitExists == nil {
		return erp.Invalidf("commits cannot be verified yet")
	}
	found, err := s.cfg.CommitExists(ctx, repository.LocalPath, sha)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if err != nil {
		logger.Error(err, "CommitExists")
		return erp.Invalidf("commit %s could not be verified in repository %s", sha, repository.Name)
	}
	if !found {
		return erp.Invalidf("commit %s is not in repository %s", sha, repository.Name)
	}
	return nil
}

func (s *service) Evidence(ctx context.Context, plan int64, filter api.EvidenceFilter) ([]api.Evidence, error) {
	logger := s.log.WithName("Service.Evidence").WithValues("document_id", plan)
	if filter.Kind != "" && !slices.Contains(models.EvidenceKinds, filter.Kind) {
		return nil, erp.Invalidf("evidence kind is one of %s", kindNames())
	}
	if _, err := s.Get(ctx, plan, 0); err != nil {
		return nil, err
	}
	found, err := s.cfg.Store.Evidence(ctx, plan, filter)
	if err != nil {
		logger.Error(err, "Store.Evidence")
		return nil, erp.Internal
	}
	return found, nil
}

func (s *service) EvidenceItem(ctx context.Context, plan int64, key string) (api.Evidence, error) {
	logger := s.log.WithName("Service.EvidenceItem").WithValues("document_id", plan)
	text := strings.TrimSpace(key)
	if len(text) > 3 && strings.EqualFold(text[:3], "EV-") {
		text = text[3:]
	}
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number <= 0 {
		return api.Evidence{}, erp.Invalidf("%q is not an evidence key such as EV-3", key)
	}
	item, err := s.cfg.Store.EvidenceItem(ctx, plan, number)
	if errors.Is(err, store.ErrMissing) {
		return api.Evidence{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.EvidenceItem")
		return api.Evidence{}, erp.Internal
	}
	return item, nil
}
