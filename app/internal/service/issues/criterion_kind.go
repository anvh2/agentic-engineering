package issues

import (
	"regexp"
	"strings"
)

// CriterionKind says how an acceptance criterion is established. It is read
// from what the Director wrote, never guessed from the words of the criterion:
// AEP-12 turned the words "test", "vet" and "race" in a docs-only criterion into
// a demand for a passing test run, and a criterion with no such word could be
// passed with a test run that never happened.
type CriterionKind string

const (
	// KindEvidenceReview is the default: the reviewer inspects the change or its
	// evidence and cites what was inspected. A command is optional.
	KindEvidenceReview CriterionKind = "EVIDENCE_REVIEW"
	// KindAutomated is established by running a check: the reviewer must cite a
	// command and the runtime must have observed that command succeed.
	KindAutomated CriterionKind = "AUTOMATED"
	// KindManual is established only by the Director. A review can never pass it.
	KindManual CriterionKind = "MANUAL"
	// KindConditional applies only when its condition holds. The reviewer reports
	// NOT_APPLICABLE, with the reason, when it does not; when it does, it is
	// established like an evidence review, or an automated check when it names one.
	KindConditional CriterionKind = "CONDITIONAL"
)

// StatusNotApplicable is a reviewer's status for a conditional criterion whose
// condition does not hold. It satisfies the criterion and is never accepted for
// any other kind.
const StatusNotApplicable = "NOT_APPLICABLE"

// criterionSpec is how one criterion is to be established.
type criterionSpec struct {
	Kind CriterionKind
	// Commands are the verification commands the criterion itself names in
	// inline code. They make an untagged criterion automated: the Director said
	// which check establishes it.
	Commands []string
	// Declared is true when the Director tagged the criterion explicitly.
	Declared bool
}

// kindTag is an optional explicit declaration at the start of a criterion,
// after an optional "AC-n:" label: [automated], [evidence], [manual] or
// [conditional].
var kindTag = regexp.MustCompile("(?i)^(?:AC-\\d+\\s*[:.)-]?\\s*)?\\[(automated|evidence|manual|conditional)\\]")

var inlineCode = regexp.MustCompile("`([^`\\n]+)`")

// criterionSpecOf reads how a criterion is to be established.
func criterionSpecOf(text string) criterionSpec {
	text = strings.TrimSpace(text)
	spec := criterionSpec{Kind: KindEvidenceReview}
	for _, m := range inlineCode.FindAllStringSubmatch(text, -1) {
		if isVerificationCommand(m[1]) {
			spec.Commands = append(spec.Commands, strings.TrimSpace(m[1]))
		}
	}
	if m := kindTag.FindStringSubmatch(text); m != nil {
		spec.Declared = true
		switch strings.ToLower(m[1]) {
		case "automated":
			spec.Kind = KindAutomated
		case "manual":
			spec.Kind = KindManual
		case "conditional":
			spec.Kind = KindConditional
		}
		return spec
	}
	if len(spec.Commands) > 0 {
		spec.Kind = KindAutomated
	}
	return spec
}

// needsObservedCommand reports whether passing the criterion requires a cited
// command the runtime saw succeed. A conditional criterion that names a check
// needs it once the condition holds.
func (s criterionSpec) needsObservedCommand() bool {
	return s.Kind == KindAutomated || s.Kind == KindConditional && len(s.Commands) > 0
}

// isVerificationCommand reports whether a command runs a test, build, vet,
// lint or typecheck. Such a command claims a check ran, so a review that cites
// one must have been observed running it.
func isVerificationCommand(command string) bool {
	command = canonicalCommand(command)
	return command != "" && (isTestCommand(command) || verificationInvoker.MatchString(command))
}

// satisfied reports whether a criterion status establishes the criterion.
func satisfied(status string) bool {
	return status == "PASSED" || status == StatusNotApplicable
}
