package issues

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

type CriterionResult struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
	Command  string `json:"command"`
}

var verificationInvoker = regexp.MustCompile(`^(?:go (?:build|vet)|(?:npm|pnpm|yarn|bun) (?:run )?(?:build|typecheck|lint)|(?:sh|bash) [\w./-]*test[\w./-]*\.sh)\b`)

var commandCriterion = regexp.MustCompile(`\b(test|tests|build|typecheck|lint|vet|race)\b`)

// implicitCriterion is reviewed when an issue lists no acceptance criteria, so
// an approval still has to record what was verified.
const implicitCriterion = "The change implements the issue as described."

func criteriaOf(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return []string{implicitCriterion}
	}
	return out
}

func verificationInstructions(text string) string {
	var criteria strings.Builder
	for i, line := range criteriaOf(text) {
		fmt.Fprintf(&criteria, "\nAC-%d %s", i+1, line)
	}
	return "\n\nRecord verification as a JSON array in submit_review.verification. " +
		`Example: [{"id":"AC-1","status":"PASSED","evidence":"path/to/file describes the reviewed change","command":"go test ./..."}]. ` +
		"Use PASSED, FAILED, BLOCKED or UNVERIFIED for each listed criterion. " +
		"For build and test criteria, run the command yourself, report the exact command and use one command per tool call. " +
		"Approve only when each criterion passed. Criteria:" + criteria.String()
}

func verifyCriteria(view Execution, text string, review core.Review) ([]CriterionResult, bool) {
	criteria := criteriaOf(text)
	out := make([]CriterionResult, len(criteria))
	for i := range out {
		out[i] = CriterionResult{ID: fmt.Sprintf("AC-%d", i+1), Status: "UNVERIFIED"}
	}
	var reported []CriterionResult
	if err := json.Unmarshal([]byte(review.Verification), &reported); err != nil {
		return out, false
	}
	byID := make(map[string]CriterionResult, len(reported))
	for _, item := range reported {
		if _, ok := byID[item.ID]; ok {
			return out, false
		}
		byID[item.ID] = item
	}
	passed := len(out) == len(reported)
	for i, expected := range out {
		item, exists := byID[expected.ID]
		if !exists {
			passed = false
			continue
		}
		switch item.Status {
		case "PASSED", "FAILED", "BLOCKED", "UNVERIFIED":
		default:
			item.Status = "UNVERIFIED"
		}
		if item.Status == "PASSED" && (strings.TrimSpace(item.Evidence) == "" ||
			commandCriterion.MatchString(strings.ToLower(criteria[i])) && !reviewCommandPassed(view.Commands, review.TurnID, item.Command)) {
			item.Status = "UNVERIFIED"
		}
		passed = passed && item.Status == "PASSED"
		out[i] = item
	}
	return out, passed
}

func reviewCommandPassed(commands []Command, turnID, command string) bool {
	if command == "" || strings.ContainsAny(command, ";|&\n") || (!isTestCommand(command) && !verificationInvoker.MatchString(command)) {
		return false
	}
	for _, observed := range commands {
		if observed.TurnID != turnID || !observed.Succeeded {
			continue
		}
		normalized := strings.Trim(shellWrapper.ReplaceAllString(observed.Command, ""), "`'\"")
		if normalized == command {
			return true
		}
	}
	return false
}
