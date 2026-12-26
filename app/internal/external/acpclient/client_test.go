package acpclient

import (
	"context"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

func usageNote(session acp.SessionId, used, size int, cost *acp.Cost) acp.SessionNotification {
	return acp.SessionNotification{SessionId: session, Update: acp.SessionUpdate{
		UsageUpdate: &acp.SessionUsageUpdate{Used: used, Size: size, Cost: cost},
	}}
}

// Claude's adapter sends the session's cumulative cost only with the update at
// a turn's result and Codex's never sends one, so later updates without a cost
// must not erase it, and a cost from an earlier prompt is not this prompt's.
func TestUsageUpdatesKeepTheLastReportedCost(t *testing.T) {
	ctx := context.Background()
	client := &desktopACPClient{}

	client.beginPrompt("s1", nil, "")
	_ = client.SessionUpdate(ctx, usageNote("s1", 9000, 1000000, nil))
	_ = client.SessionUpdate(ctx, usageNote("s1", 11570, 1000000, &acp.Cost{Amount: 0.0468597, Currency: "USD"}))
	client.endPrompt()
	_, usage, fresh := client.metadata()
	if usage == nil || usage.Used != 11570 || usage.Cost == nil || usage.Cost.Amount != 0.0468597 || !fresh {
		t.Fatalf("first prompt: usage = %+v, fresh = %v", usage, fresh)
	}

	// The next prompt fails before the result: occupancy moves on, the cost
	// is kept for display but is not this prompt's.
	client.beginPrompt("s1", nil, "")
	_ = client.SessionUpdate(ctx, usageNote("s1", 12000, 1000000, nil))
	client.endPrompt()
	_, usage, fresh = client.metadata()
	if usage == nil || usage.Used != 12000 || usage.Cost == nil || usage.Cost.Amount != 0.0468597 || fresh {
		t.Fatalf("second prompt: usage = %+v, fresh = %v", usage, fresh)
	}
}

func TestUsageUpdatesFromAnotherSessionAreIgnored(t *testing.T) {
	ctx := context.Background()
	client := &desktopACPClient{}
	client.beginPrompt("parent", nil, "")
	_ = client.SessionUpdate(ctx, usageNote("parent", 5000, 200000, nil))
	_ = client.SessionUpdate(ctx, usageNote("child", 90000, 400000, &acp.Cost{Amount: 3, Currency: "USD"}))
	client.endPrompt()
	_, usage, fresh := client.metadata()
	if usage == nil || usage.Used != 5000 || usage.Size != 200000 || usage.Cost != nil || fresh {
		t.Fatalf("usage = %+v, fresh = %v", usage, fresh)
	}
}

func TestMetadataReturnsACopyOfTheUsage(t *testing.T) {
	client := &desktopACPClient{}
	_ = client.SessionUpdate(context.Background(), usageNote("s1", 10, 100, nil))
	_, usage, _ := client.metadata()
	usage.Used = 99
	if _, again, _ := client.metadata(); again.Used != 10 {
		t.Fatalf("metadata shares its usage: %+v", again)
	}
}
