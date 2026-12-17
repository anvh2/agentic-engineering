package cli

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAMissingSocketMeansAntraIsNotRunning(t *testing.T) {
	socket := filepath.Join(shortDir(t), "absent.sock")
	if _, err := NewClient(socket, "token").ListIssues(context.Background(), ListRequest{}); code(err) != CodeNotRunning {
		t.Fatalf("missing socket = %v", err)
	}
	exit, stdout, _ := runWith(map[string]string{envSocket: socket, envToken: "t"}, "issue", "list", "--json")
	if exit != ExitUnavailable || !strings.Contains(stdout, `"code": "not_running"`) {
		t.Fatalf("exit = %d, stdout = %s", exit, stdout)
	}
}

func TestTheClientReportsCancellationTimeoutAndUnreadableAnswers(t *testing.T) {
	socket := filepath.Join(shortDir(t), "raw.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/issues/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		case "/v1/issues/broken":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>"))
		default:
			_, _ = w.Write([]byte("not json"))
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	client := NewClient(socket, "t")
	timeout, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.GetIssue(timeout, "slow"); code(err) != CodeTimeout {
		t.Fatalf("timeout = %v", err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := client.GetIssue(canceled, "slow"); code(err) != CodeCanceled {
		t.Fatalf("canceled = %v", err)
	}
	if _, err := client.GetIssue(context.Background(), "broken"); code(err) != CodeInternal {
		t.Fatalf("non-JSON error = %v", err)
	}
	if _, err := client.GetIssue(context.Background(), "garbled"); code(err) != CodeInternal {
		t.Fatalf("garbled answer = %v", err)
	}
}
