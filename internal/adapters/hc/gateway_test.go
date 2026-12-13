package hc

import (
	"context"
	"testing"

	"github.com/tino926/herdr-app-telegram/internal/domain"
)

func TestNormalizeKindAndStatus(t *testing.T) {
	if got := normalizeKind("claude-code"); got != "claude" {
		t.Fatalf("claude-code -> %q", got)
	}
	if got := normalizeKind("antigravity"); got != "agy" {
		t.Fatalf("antigravity -> %q", got)
	}
	if got := mapStatus("error"); got != domain.StatusBlocked {
		t.Fatalf("error -> %q", got)
	}
	if got := mapStatus("done"); got != domain.StatusDone {
		t.Fatalf("done -> %q", got)
	}
}

func TestToDomainAgentAndFilters(t *testing.T) {
	parent := "gpu3/t13"
	subWorker := hcTerminal{
		Address: "gpu3/t1q",
		State:   "live",
		Parent:  &parent,
		Status:  &hcStatus{App: "codex", State: "done"},
		Labels:  map[string]string{"where": "QuMinutes / 1"},
	}
	if isTrackedAgent(subWorker) {
		t.Fatal("expected ephemeral sub-agent without herdr.space to be ignored")
	}

	agy := hcTerminal{
		Address: "t13",
		State:   "live",
		Cwd:     `C:\work\cmd`,
		Title:   `C:\Program Files\PowerShell\7\pwsh.exe`,
		Status:  &hcStatus{App: "antigravity", Msg: "pc2_cmd", State: "working"},
		Labels: map[string]string{
			"herdr.space": "spd6d2",
			"herdr.tab":   "tb670f",
			"where":       "cmd / 1",
		},
		Foreground: &hcForeground{
			PID:  39336,
			Name: "agy.exe",
			Argv: []string{"agy.exe", "--conversation=c21d6b8d"},
		},
		Turn: 208,
	}
	if !isTrackedAgent(agy) {
		t.Fatal("expected top-level agy terminal to be tracked")
	}
	a := toDomainAgent(agy)
	if a.Kind != "agy" || a.WorkspaceLabel != "cmd" || a.Name != "pc2_cmd" || a.Title != "pc2_cmd" || a.Status != domain.StatusWorking {
		t.Fatalf("unexpected agent: %+v", a)
	}
	if a.Label() != "cmd · pc2_cmd" {
		t.Fatalf("Label() = %q, want %q", a.Label(), "cmd · pc2_cmd")
	}
	tup := extractSessionTuple(agy)
	if tup.Agent != "agy" || tup.Kind != "id" || tup.Value != "c21d6b8d" {
		t.Fatalf("unexpected session tuple: %+v", tup)
	}
	if a.SessionDigest != tup.Digest() || a.SessionDigest == "" {
		t.Fatalf("SessionDigest = %q, want %q", a.SessionDigest, tup.Digest())
	}
}

func TestSnapshotAndStatusEvents(t *testing.T) {
	g := NewGateway("hc", "herdr-app", nil)
	snap := []byte(`{"seq":1,"terminals":[{"address":"t2","state":"live","title":"center_pc2","cwd":"D:\\center","labels":{"herdr.space":"sp1","herdr.tab":"tb1","where":"center / 1"},"status":{"app":"claude-code","state":"idle"},"turn":10}]}`)
	if err := g.applySnapshot(snap); err != nil {
		t.Fatalf("applySnapshot: %v", err)
	}
	agents, err := g.ListAgents(context.Background())
	if err != nil || len(agents) != 1 || agents[0].PaneID != "t2" || agents[0].Status != domain.StatusIdle {
		t.Fatalf("ListAgents = %+v, %v", agents, err)
	}

	evLine := []byte(`{"jsonrpc":"2.0","method":"event","params":{"seq":2,"terminal":"t2","type":"status","data":{"status":{"app":"claude-code","state":"done"},"status_ms":12345}}}`)
	g.handleEventLine(context.Background(), evLine)

	select {
	case ev := <-g.Events():
		he, ok := ev.(domain.HerdrEvent)
		if !ok || he.Kind != domain.PaneAgentStatusChanged || he.Agent == nil || he.Agent.Status != domain.StatusDone {
			t.Fatalf("unexpected event: %#v", ev)
		}
	default:
		t.Fatal("expected status changed event")
	}
}
