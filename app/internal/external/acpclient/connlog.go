package acpclient

import (
	"context"
	"log/slog"
	"strings"
)

// connectionLogger is the logger given to every ACP connection. Adapters
// send notifications this client does not implement (for example
// auth/status_update from newer Claude adapters). The SDK reports each one as
// an error even though ignoring an unknown notification is correct, so those
// records are demoted to debug; every other record keeps its level.
func connectionLogger() *slog.Logger {
	return slog.New(unknownNotificationFilter{slog.Default().Handler()})
}

type unknownNotificationFilter struct{ slog.Handler }

func (f unknownNotificationFilter) Handle(ctx context.Context, record slog.Record) error {
	if record.Level >= slog.LevelError && record.Message == "failed to handle notification" && unknownMethod(record) {
		record.Level = slog.LevelDebug
		if !f.Handler.Enabled(ctx, record.Level) {
			return nil
		}
	}
	return f.Handler.Handle(ctx, record)
}

func (f unknownNotificationFilter) WithAttrs(attrs []slog.Attr) slog.Handler {
	return unknownNotificationFilter{f.Handler.WithAttrs(attrs)}
}

func (f unknownNotificationFilter) WithGroup(name string) slog.Handler {
	return unknownNotificationFilter{f.Handler.WithGroup(name)}
}

func unknownMethod(record slog.Record) bool {
	found := false
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "err" && strings.Contains(strings.ToLower(attr.Value.String()), "method not found") {
			found = true
			return false
		}
		return true
	})
	return found
}
