package desktop

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"
)

// nativeDiscoverer is shared by every binding that lists MCP servers or
// plugins, so a Refresh clicked twice reuses one native CLI run.
var nativeDiscoverer = doctor.NewDiscoverer()

// discoveryContext is the desktop's application context, so quitting the app
// cancels a running listing. Wails bindings carry no per-call context.
func discoveryContext(session *Session) context.Context {
	if session != nil {
		if ctx, err := session.get(); err == nil {
			return ctx
		}
	}
	return context.Background()
}
