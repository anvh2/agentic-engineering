//go:build qarepro

package qa_test

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"
)

// QA-008: repositories whose checks need the network (a private Go module,
// remote Buf plugins) get no preflight warning. Execution turns run in the
// native sandbox without network approval, so these steps fail inside the
// turn and the Owner learns it only from the reviewer's report.
func TestQA008NetworkDependentChecksAreReportedBeforeDispatch(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{
		"go.mod": "module example.com/api\n\ngo 1.22\n\nrequire github.com/acme-internal/auth v1.4.0\n",
		"go.sum": "",
		"buf.gen.yaml": "version: v2\nplugins:\n  - remote: buf.build/protocolbuffers/go\n    out: gen\n" +
			"  - remote: buf.build/grpc/go\n    out: gen\n",
	})
	tools := toolDir(t, map[string]string{"go": `echo "go version go1.26.0 linux/amd64"`})
	warnings := strings.ToLower(strings.Join(environment.Warnings(repo, tools), "\n"))
	for _, want := range []string{"buf", "acme-internal"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("no preflight warning mentions %q (network needed for remote Buf plugins / a private module); warnings:\n%s", want, warnings)
		}
	}
}
