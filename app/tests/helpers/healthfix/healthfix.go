// Package healthfix holds the Health Service sample used by the acceptance
// scenarios: a Go endpoint and a JavaScript status view, each with real tests.
package healthfix

import "fmt"

// Commands the Developer and Reviewer run in their worktrees.
const (
	GoTest   = "go test ./..."
	NodeTest = "node --test"
)

// Criteria are the acceptance criteria of the Health Service issue.
const Criteria = "Backend GET /health returns 200 with {\"status\":\"ok\"}.\n" +
	"Frontend shows the healthy state.\n" +
	"Frontend shows the unavailable state.\n" +
	"Backend tests pass.\n" +
	"Frontend tests pass."

// BaselineBackend and BaselineFrontend are the committed starting files.
const (
	BaselineGoMod    = "module example.com/m1-test-backend\n\ngo 1.22\n"
	BaselineServer   = "package backend\n\nimport \"net/http\"\n\n// NewMux serves the service endpoints.\nfunc NewMux() *http.ServeMux { return http.NewServeMux() }\n"
	BaselineFrontend = "export function render() { return \"\"; }\n"
)

func BackendServer(status string) string {
	return fmt.Sprintf(`package backend

import (
	"encoding/json"
	"net/http"
)

// NewMux serves the service endpoints.
func NewMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": %q}); err != nil {
			http.Error(w, "encode health", http.StatusInternalServerError)
		}
	})
	return mux
}
`, status)
}

func BackendTest(status string) string {
	return fmt.Sprintf(`package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	rec := httptest.NewRecorder()
	NewMux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %%d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["status"] != %q {
		t.Fatalf("body = %%q, %%v", rec.Body.String(), err)
	}
}

func TestHealthRejectsOtherMethods(t *testing.T) {
	rec := httptest.NewRecorder()
	NewMux().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/health", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status code = %%d", rec.Code)
	}
}
`, status)
}

const FrontendStatus = `export function render(state) {
  if (state === "healthy") return "Service healthy";
  if (state === "unavailable") return "Service unavailable";
  return "Checking service";
}

export async function check(fetchFn) {
  try {
    const response = await fetchFn("/health");
    if (!response.ok) return "unavailable";
    const body = await response.json();
    return body.status === "ok" ? "healthy" : "unavailable";
  } catch {
    return "unavailable";
  }
}
`

const FrontendTest = `import test from "node:test";
import assert from "node:assert/strict";
import { check, render } from "./status.mjs";

test("healthy state", async () => {
  const state = await check(async () => ({ ok: true, json: async () => ({ status: "ok" }) }));
  assert.equal(render(state), "Service healthy");
});

test("unavailable when the request fails", async () => {
  const state = await check(async () => { throw new Error("offline"); });
  assert.equal(render(state), "Service unavailable");
});

test("unavailable on a non-200 response", async () => {
  const state = await check(async () => ({ ok: false, json: async () => ({}) }));
  assert.equal(render(state), "Service unavailable");
});
`
