package acpclient

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestUnknownNotificationsAreDemotedAndOtherErrorsKept(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(unknownNotificationFilter{slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelInfo})})
	log.Error("failed to handle notification", "method", "auth/status_update", "err", errors.New("Method not found"))
	if out.Len() != 0 {
		t.Fatalf("unknown notification was logged at error: %s", out.String())
	}
	log.Error("failed to handle notification", "method", "session/update", "err", errors.New("decode failed"))
	log.Error("failed to parse incoming message", "err", errors.New("Method not found"))
	if got := out.String(); strings.Count(got, "level=ERROR") != 2 {
		t.Fatalf("other errors must keep their level: %s", got)
	}
	out.Reset()
	debug := slog.New(unknownNotificationFilter{slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})})
	debug.With("adapter", "claude").Error("failed to handle notification", "err", errors.New("Method not found"))
	if got := out.String(); !strings.Contains(got, "level=DEBUG") || !strings.Contains(got, "adapter=claude") {
		t.Fatalf("demoted record: %s", got)
	}
	if connectionLogger().Handler().Enabled(context.Background(), slog.LevelError) == false {
		t.Fatal("connection logger must keep error records")
	}
}
