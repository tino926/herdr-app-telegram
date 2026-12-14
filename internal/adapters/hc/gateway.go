// Package hc implements compose.HerdrGateway against herdr-core (`hc`) and
// optionally herdr-app for desktop window actions (focus, spaces, tabs).
package hc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tino926/herdr-app-telegram/internal/domain"
)

const (
	eventBuffer      = 64
	cmdTimeout       = 15 * time.Second
	reconnectInitial = 1 * time.Second
	reconnectMax     = 15 * time.Second
)

// Gateway bridges domain.HerdrGateway to herdr-core (`hc`) + `herdr-app`.
type Gateway struct {
	hcBin  string
	appBin string
	log    *slog.Logger

	events chan domain.Event

	mu            sync.RWMutex
	cache         map[string]hcTerminal
	lockedTitle   map[string]string
	lockedSession map[string]domain.SessionTuple
	cacheWarm     bool

	runMu  sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

var (
	_ domain.HerdrGateway = (*Gateway)(nil)
	_ domain.HerdrProber  = (*Gateway)(nil)
)

// NewGateway creates an hc-backed gateway. Empty binary names default to
// "hc" and "herdr-app" resolved via PATH.
func NewGateway(hcBin, appBin string, log *slog.Logger) *Gateway {
	if hcBin == "" {
		hcBin = "hc"
	}
	if appBin == "" {
		appBin = "herdr-app"
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Gateway{
		hcBin:  hcBin,
		appBin: appBin,
		log:    log,
		events:        make(chan domain.Event, eventBuffer),
		cache:         make(map[string]hcTerminal),
		lockedTitle:   make(map[string]string),
		lockedSession: make(map[string]domain.SessionTuple),
	}
}

// Ping verifies that the local herdr-core server is reachable and reports its
// version.
func (g *Gateway) Ping(ctx context.Context) (domain.HerdrInfo, error) {
	out, err := g.runHC(ctx, "server", "status", "--json")
	if err != nil {
		return domain.HerdrInfo{}, fmt.Errorf("%w: %v", domain.ErrDisconnected, err)
	}
	var st hcServerStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return domain.HerdrInfo{}, fmt.Errorf("parse hc server status: %w", err)
	}
	return domain.HerdrInfo{Version: st.Version, Protocol: 1}, nil
}

// Start pings hc and launches the `hc events --json` stream goroutine.
func (g *Gateway) Start(ctx context.Context) error {
	g.runMu.Lock()
	defer g.runMu.Unlock()
	if g.cancel != nil {
		return errors.New("hc gateway already started")
	}
	info, err := g.Ping(ctx)
	if err != nil {
		return err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	ready := make(chan struct{})
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		g.streamLoop(runCtx, ready)
	}()

	// Wait briefly for the initial snapshot so ListAgents is warm immediately.
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
	}

	g.log.Info("hc gateway started", slog.String("hc_version", info.Version))
	return nil
}

// Close stops the event stream and closes the events channel.
func (g *Gateway) Close() error {
	g.runMu.Lock()
	defer g.runMu.Unlock()
	if g.cancel == nil {
		return nil
	}
	g.cancel()
	g.cancel = nil
	g.wg.Wait()
	close(g.events)
	return nil
}

// Events returns the translated domain event stream.
func (g *Gateway) Events() <-chan domain.Event { return g.events }

// WatchPanes is a no-op because `hc events --json` streams all terminals.
func (g *Gateway) WatchPanes(_ context.Context, _ []string) error { return nil }

// ListAgents returns every tracked live agent terminal.
func (g *Gateway) ListAgents(ctx context.Context) ([]domain.Agent, error) {
	g.mu.RLock()
	warm := g.cacheWarm
	if warm {
		agents := make([]domain.Agent, 0, len(g.cache))
		for _, t := range g.cache {
			if isTrackedAgent(t) {
				agents = append(agents, g.domainAgentLocked(t))
			}
		}
		g.mu.RUnlock()
		sort.Slice(agents, func(i, j int) bool { return agents[i].PaneID < agents[j].PaneID })
		return agents, nil
	}
	g.mu.RUnlock()

	// Fallback when called before Start (e.g. doctor or one-shot tools).
	out, err := g.runHC(ctx, "ls", "--json")
	if err != nil {
		return nil, err
	}
	var ls hcListSummary
	if err := json.Unmarshal(out, &ls); err != nil {
		return nil, fmt.Errorf("parse hc ls: %w", err)
	}
	agents := make([]domain.Agent, 0, len(ls.Terminals))
	for _, row := range ls.Terminals {
		if row.State != "live" || row.Agent == "" {
			continue
		}
		t, err := g.fetchTerminal(ctx, row.Address)
		if err != nil {
			continue
		}
		if isTrackedAgent(t) {
			agents = append(agents, toDomainAgent(t))
		}
	}
	sort.Slice(agents, func(i, j int) bool { return agents[i].PaneID < agents[j].PaneID })
	return agents, nil
}

// ReadStatusLine returns the bottom context/quota status bar of the visible
// terminal (e.g. "Ctx: 23% | 5h: 5% | 7d: 39%" or Claude Code's status bar),
// or "" if unavailable. Uses a short timeout so slow remotes never stall replies.
func (g *Gateway) ReadStatusLine(ctx context.Context, paneID string) string {
	sctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := g.runHC(sctx, "read", paneID, "--json", "--lines", "0")
	if err != nil {
		return ""
	}
	var res hcReadResult
	if err := json.Unmarshal(out, &res); err != nil || res.Text == "" {
		return ""
	}
	rawLines := strings.Split(res.Text, "\n")
	checked := 0
	for i := len(rawLines) - 1; i >= 0 && checked < 8; i-- {
		line := strings.TrimSpace(rawLines[i])
		if line == "" {
			continue
		}
		checked++
		if !strings.Contains(line, "%") {
			continue
		}
		if strings.Contains(line, "Ctx:") || strings.Contains(line, "5h:") || strings.Contains(line, "7d:") {
			return line
		}
	}
	return ""
}

// ReadScreen returns up to lines of terminal text for target.
func (g *Gateway) ReadScreen(ctx context.Context, target string, source domain.ScreenSource, lines int) (domain.Screen, error) {
	n := lines
	if source == domain.ScreenVisible || n < 0 {
		n = 0
	}
	out, err := g.runHC(ctx, "read", target, "--json", "--lines", strconv.Itoa(n))
	if err != nil {
		return domain.Screen{}, classifyHCError(err)
	}
	var res hcReadResult
	if err := json.Unmarshal(out, &res); err != nil {
		return domain.Screen{}, fmt.Errorf("parse hc read: %w", err)
	}
	var rev int64
	g.mu.RLock()
	if t, ok := g.cache[target]; ok {
		rev = t.Turn
	}
	g.mu.RUnlock()
	return domain.Screen{
		Text:      res.Text,
		Revision:  rev,
		Truncated: !res.Complete,
	}, nil
}

// Prompt sends text into target and submits it with Enter.
func (g *Gateway) Prompt(ctx context.Context, target, text string) (bool, error) {
	_, err := g.runHC(ctx, "send", "--", target, text)
	if err != nil {
		return false, classifyHCError(err)
	}
	return false, nil
}

// SendKeys sends raw key names to target.
func (g *Gateway) SendKeys(ctx context.Context, target string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	args := make([]string, 0, len(keys)+2)
	args = append(args, "keys", target)
	for _, k := range keys {
		args = append(args, mapKeyName(k))
	}
	_, err := g.runHC(ctx, args...)
	return classifyHCError(err)
}

// SendText force-types literal text into a blocked terminal.
func (g *Gateway) SendText(ctx context.Context, paneID, text string) error {
	_, err := g.runHC(ctx, "send", "--force", "--", paneID, text)
	return classifyHCError(err)
}

// Rename sets or clears a custom name label on the terminal.
func (g *Gateway) Rename(ctx context.Context, target string, name *string) error {
	val := ""
	if name != nil {
		val = *name
	}
	_, err := g.runHC(ctx, "label", target, "herdr.name="+val)
	return classifyHCError(err)
}

// RenameTab renames a tab in herdr-app (best effort).
func (g *Gateway) RenameTab(ctx context.Context, tabID, label string) error {
	if tabID == "" {
		return nil
	}
	_, err := g.runApp(ctx, "do", "tab.rename", "--tab", tabID, "--name", label)
	return err
}

// Focus focuses the terminal in herdr-app.
func (g *Gateway) Focus(ctx context.Context, target string) error {
	_, err := g.runApp(ctx, "do", "agent.focus", "--terminal", target)
	return err
}

// Notify is a best-effort no-op on herdr-app (desktop notifications are handled
// by Telegram private chat).
func (g *Gateway) Notify(_ context.Context, _, _ string, _ domain.NotifySound) error {
	return nil
}

// ListWorkspaces lists Herdr App spaces, falling back to distinct workspace
// labels seen in hc if herdr-app is not open.
func (g *Gateway) ListWorkspaces(ctx context.Context) ([]domain.Workspace, error) {
	if out, err := g.runApp(ctx, "ls"); err == nil {
		var ls herdrAppLS
		if json.Unmarshal(out, &ls) == nil && len(ls.Spaces) > 0 {
			ws := make([]domain.Workspace, 0, len(ls.Spaces))
			for _, s := range ls.Spaces {
				label := s.Name
				if s.Machine != "" && label != "" {
					label = label + " (" + s.Machine + ")"
				}
				ws = append(ws, domain.Workspace{ID: s.ID, Label: label})
			}
			return ws, nil
		}
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	seen := make(map[string]string)
	for _, t := range g.cache {
		if !isTrackedAgent(t) {
			continue
		}
		a := toDomainAgent(t)
		if a.WorkspaceID != "" {
			seen[a.WorkspaceID] = a.WorkspaceLabel
		}
	}
	ws := make([]domain.Workspace, 0, len(seen))
	for id, label := range seen {
		ws = append(ws, domain.Workspace{ID: id, Label: label})
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i].Label < ws[j].Label })
	return ws, nil
}

// CreateTab creates a new tab in the given Herdr App space.
func (g *Gateway) CreateTab(ctx context.Context, workspaceID string) (domain.Tab, error) {
	out, err := g.runApp(ctx, "do", "tab.new", "--space", workspaceID)
	if err != nil {
		return domain.Tab{}, err
	}
	var res struct {
		Tab      string `json:"tab"`
		Pane     string `json:"pane"`
		Terminal string `json:"terminal"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return domain.Tab{}, fmt.Errorf("parse tab.new: %w", err)
	}
	paneID := res.Terminal
	if paneID == "" {
		paneID = res.Pane
	}
	return domain.Tab{
		ID:          res.Tab,
		WorkspaceID: workspaceID,
		RootPaneID:  paneID,
	}, nil
}

// StartAgent launches an agent inside the newly created terminal pane.
func (g *Gateway) StartAgent(ctx context.Context, name, kind, paneID string, _ time.Duration) (domain.Agent, error) {
	if _, err := g.runHC(ctx, "send", "--", paneID, kind); err != nil {
		return domain.Agent{}, classifyHCError(err)
	}
	t, err := g.fetchTerminal(ctx, paneID)
	if err != nil {
		return domain.Agent{
			Key:  domain.Key{PaneID: paneID, TerminalID: paneID},
			Kind: kind,
			Name: name,
		}, nil
	}
	a := toDomainAgent(t)
	if name != "" && a.Name == "" {
		a.Name = name
	}
	return a, nil
}

// ClosePane terminates the terminal in herdr-core.
func (g *Gateway) ClosePane(ctx context.Context, paneID string) error {
	_, err := g.runHC(ctx, "kill", paneID)
	return classifyHCError(err)
}

// AgentSession returns the transient session tuple for paneID when known.
func (g *Gateway) AgentSession(ctx context.Context, paneID string) (domain.SessionTuple, error) {
	g.mu.RLock()
	t, ok := g.cache[paneID]
	cached := g.lockedSession[paneID]
	g.mu.RUnlock()
	if !ok {
		return cached, nil
	}
	if tup := extractSessionTuple(t); tup.Digest() != "" {
		g.mu.Lock()
		g.lockedSession[paneID] = tup
		g.mu.Unlock()
		return tup, nil
	}
	if cached.Digest() != "" {
		return cached, nil
	}
	if tup := g.probeChildSession(ctx, t); tup.Digest() != "" {
		g.mu.Lock()
		g.lockedSession[paneID] = tup
		g.mu.Unlock()
		return tup, nil
	}
	return domain.SessionTuple{}, nil
}

// AgentSessions returns known session tuples for all cached terminals.
func (g *Gateway) AgentSessions(_ context.Context) (map[string]domain.SessionTuple, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make(map[string]domain.SessionTuple)
	for addr, t := range g.cache {
		tup := extractSessionTuple(t)
		if tup.Digest() == "" {
			tup = g.lockedSession[addr]
		}
		if tup.Digest() != "" {
			out[addr] = tup
		}
	}
	return out, nil
}

// probeChildSession inspects the direct child process on local Windows shells
// when hc reports the parent shell (e.g. pwsh.exe) as foreground instead of
// agy.exe or opencode.exe.
func (g *Gateway) probeChildSession(ctx context.Context, t hcTerminal) domain.SessionTuple {
	if t.Status == nil || t.PID <= 0 || strings.Contains(t.Address, "/") {
		return domain.SessionTuple{}
	}
	kind := normalizeKind(t.Status.App)
	var procName string
	switch kind {
	case "agy":
		procName = "agy.exe"
	case "opencode":
		procName = "opencode.exe"
	default:
		return domain.SessionTuple{}
	}
	cmdline := findChildCommandLine(ctx, t.PID, procName)
	return extractSessionFromCommandLine(kind, cmdline)
}

// PaneProcesses returns the foreground PID of the terminal when known.
func (g *Gateway) PaneProcesses(_ context.Context, paneID string) ([]int, error) {
	g.mu.RLock()
	t, ok := g.cache[paneID]
	g.mu.RUnlock()
	if !ok {
		return nil, nil
	}
	if t.Foreground != nil && t.Foreground.PID > 0 {
		return []int{t.Foreground.PID}, nil
	}
	if t.PID > 0 {
		return []int{t.PID}, nil
	}
	return nil, nil
}

func (g *Gateway) streamLoop(ctx context.Context, ready chan struct{}) {
	var once sync.Once
	markReady := func() { once.Do(func() { close(ready) }) }
	backoff := reconnectInitial
	reconnecting := false

	for ctx.Err() == nil {
		hadSnapshot, err := g.runOneStream(ctx, markReady, reconnecting)
		markReady()
		if ctx.Err() != nil {
			return
		}
		if hadSnapshot {
			backoff = reconnectInitial
		}
		reconnecting = true
		g.log.Warn("hc events stream ended, reconnecting", slog.Any("err", err), slog.Duration("wait", backoff))
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		backoff *= 2
		if backoff > reconnectMax {
			backoff = reconnectMax
		}
	}
}

func (g *Gateway) runOneStream(ctx context.Context, markReady func(), emitReset bool) (bool, error) {
	cmd := exec.CommandContext(ctx, g.hcBin, "events", "--json")
	cmd.WaitDelay = 2 * time.Second
	hideConsole(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return false, err
	}
	defer func() {
		_ = cmd.Wait()
	}()

	reader := bufio.NewReaderSize(stdout, 256*1024)
	firstLine := true
	hadSnapshot := false
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimSpace(line)
		}
		if len(line) > 0 {
			if firstLine {
				firstLine = false
				if snapErr := g.applySnapshot(line); snapErr != nil {
					g.log.Warn("hc snapshot parse error", slog.Any("err", snapErr))
				} else {
					hadSnapshot = true
					markReady()
					if emitReset {
						g.emit(ctx, domain.HerdrEvent{Kind: domain.StreamReset})
					}
				}
			} else {
				g.handleEventLine(ctx, line)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				msg := strings.TrimSpace(stderr.String())
				if msg != "" {
					return hadSnapshot, fmt.Errorf("hc events eof: %s", msg)
				}
				return hadSnapshot, io.EOF
			}
			return hadSnapshot, err
		}
	}
}

func (g *Gateway) applySnapshot(line []byte) error {
	var snap hcSnapshot
	if err := json.Unmarshal(line, &snap); err != nil {
		return err
	}
	next := make(map[string]hcTerminal, len(snap.Terminals))
	for _, t := range snap.Terminals {
		if t.Address != "" {
			next[t.Address] = t
		}
	}
	g.mu.Lock()
	g.cache = next
	var needProbe []hcTerminal
	for addr, t := range next {
		if g.lockedTitle[addr] == "" {
			if a := toDomainAgent(t); a.Name != "" {
				g.lockedTitle[addr] = a.Name
			}
		}
		if tup := extractSessionTuple(t); tup.Digest() != "" {
			g.lockedSession[addr] = tup
		} else if g.lockedSession[addr].Digest() == "" && isTrackedAgent(t) && !strings.Contains(addr, "/") {
			needProbe = append(needProbe, t)
		}
	}
	g.cacheWarm = true
	g.mu.Unlock()
	for _, t := range needProbe {
		if tup := g.probeChildSession(context.Background(), t); tup.Digest() != "" {
			g.mu.Lock()
			g.lockedSession[t.Address] = tup
			g.mu.Unlock()
		}
	}
	return nil
}

func (g *Gateway) handleEventLine(ctx context.Context, line []byte) {
	var env hcEventEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return
	}
	switch env.Method {
	case "heartbeat":
		return
	case "missed":
		g.emit(ctx, domain.HerdrEvent{Kind: domain.StreamReset})
		return
	case "event":
		var p hcEventParams
		if err := json.Unmarshal(env.Params, &p); err != nil || p.Terminal == "" {
			return
		}
		g.applyTerminalEvent(ctx, p)
	}
}

func (g *Gateway) applyTerminalEvent(ctx context.Context, p hcEventParams) {
	switch p.Type {
	case "created", "restarted":
		var t hcTerminal
		if err := json.Unmarshal(p.Data, &t); err != nil || t.Address == "" {
			if fetched, ferr := g.fetchTerminal(ctx, p.Terminal); ferr == nil {
				t = fetched
			} else {
				return
			}
		}
		g.mu.Lock()
		g.cache[t.Address] = t
		if g.lockedTitle[t.Address] == "" {
			if raw := toDomainAgent(t); raw.Name != "" {
				g.lockedTitle[t.Address] = raw.Name
			}
		}
		tracked := isTrackedAgent(t)
		var a domain.Agent
		if tracked {
			a = g.domainAgentLocked(t)
		}
		g.mu.Unlock()
		if tracked {
			g.emit(ctx, domain.HerdrEvent{
				Kind:        domain.PaneAgentDetected,
				PaneID:      a.PaneID,
				WorkspaceID: a.WorkspaceID,
				TabID:       a.TabID,
				Agent:       &a,
			})
		}

	case "status":
		var payload struct {
			Status   *hcStatus `json:"status"`
			StatusMs int64     `json:"status_ms"`
		}
		_ = json.Unmarshal(p.Data, &payload)

		g.mu.Lock()
		prev, existed := g.cache[p.Terminal]
		wasTracked := existed && isTrackedAgent(prev)
		prevStatus := domain.StatusUnknown
		if prev.Status != nil {
			prevStatus = mapStatus(prev.Status.State)
		}
		if existed {
			prev.Status = payload.Status
			if payload.StatusMs > 0 {
				prev.StatusMs = payload.StatusMs
			}
			g.cache[p.Terminal] = prev
		}
		g.mu.Unlock()

		if !existed {
			if fetched, err := g.fetchTerminal(ctx, p.Terminal); err == nil {
				g.mu.Lock()
				g.cache[fetched.Address] = fetched
				prev = fetched
				g.mu.Unlock()
			} else {
				return
			}
		}

		g.mu.Lock()
		if g.lockedTitle[prev.Address] == "" {
			if raw := toDomainAgent(prev); raw.Name != "" {
				g.lockedTitle[prev.Address] = raw.Name
			}
		}
		nowTracked := isTrackedAgent(prev)
		a := g.domainAgentLocked(prev)
		g.mu.Unlock()

		if !wasTracked && nowTracked {
			g.emit(ctx, domain.HerdrEvent{
				Kind:        domain.PaneAgentDetected,
				PaneID:      a.PaneID,
				WorkspaceID: a.WorkspaceID,
				TabID:       a.TabID,
				Agent:       &a,
			})
			return
		}
		if wasTracked && !nowTracked {
			final := prevStatus
			g.emit(ctx, domain.HerdrEvent{
				Kind:        domain.PaneAgentDetected,
				PaneID:      a.PaneID,
				WorkspaceID: a.WorkspaceID,
				TabID:       a.TabID,
				Released:    true,
				FinalStatus: &final,
			})
			return
		}
		if nowTracked {
			g.emit(ctx, domain.HerdrEvent{
				Kind:        domain.PaneAgentStatusChanged,
				PaneID:      a.PaneID,
				WorkspaceID: a.WorkspaceID,
				TabID:       a.TabID,
				Agent:       &a,
			})
		}

	case "title":
		var payload struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(p.Data, &payload); err != nil {
			return
		}
		g.mu.Lock()
		t, ok := g.cache[p.Terminal]
		shouldEmit := false
		if ok {
			t.Title = payload.Title
			g.cache[p.Terminal] = t
			// Only emit a rename if we haven't locked a stable session title yet.
			if g.lockedTitle[p.Terminal] == "" && cleanTitle(payload.Title) != "" {
				g.lockedTitle[p.Terminal] = cleanTitle(payload.Title)
				shouldEmit = true
			}
		}
		var agentCopy domain.Agent
		if shouldEmit && isTrackedAgent(t) {
			agentCopy = g.domainAgentLocked(t)
		} else {
			shouldEmit = false
		}
		g.mu.Unlock()
		if shouldEmit {
			g.emit(ctx, domain.HerdrEvent{
				Kind:        domain.PaneUpdated,
				PaneID:      agentCopy.PaneID,
				WorkspaceID: agentCopy.WorkspaceID,
				TabID:       agentCopy.TabID,
				Agent:       &agentCopy,
			})
		}

	case "labels":
		var payload struct {
			Labels map[string]string `json:"labels"`
		}
		if err := json.Unmarshal(p.Data, &payload); err != nil {
			return
		}
		g.mu.Lock()
		t, ok := g.cache[p.Terminal]
		var a domain.Agent
		emit := false
		if ok && payload.Labels != nil {
			t.Labels = payload.Labels
			g.cache[p.Terminal] = t
			if isTrackedAgent(t) {
				a = g.domainAgentLocked(t)
				emit = true
			}
		}
		g.mu.Unlock()
		if emit {
			g.emit(ctx, domain.HerdrEvent{
				Kind:        domain.PaneUpdated,
				PaneID:      a.PaneID,
				WorkspaceID: a.WorkspaceID,
				TabID:       a.TabID,
				Agent:       &a,
			})
		}

	case "turn":
		var payload struct {
			Turn int64 `json:"turn"`
		}
		if err := json.Unmarshal(p.Data, &payload); err != nil {
			return
		}
		g.mu.Lock()
		if t, ok := g.cache[p.Terminal]; ok {
			t.Turn = payload.Turn
			g.cache[p.Terminal] = t
		}
		g.mu.Unlock()

	case "finished", "removed", "lost":
		g.mu.Lock()
		prev, existed := g.cache[p.Terminal]
		wasTracked := existed && isTrackedAgent(prev)
		if p.Type == "removed" {
			delete(g.cache, p.Terminal)
			delete(g.lockedTitle, p.Terminal)
			delete(g.lockedSession, p.Terminal)
		} else if existed {
			prev.State = "finished"
			g.cache[p.Terminal] = prev
		}
		g.mu.Unlock()
		if wasTracked {
			a := toDomainAgent(prev)
			kind := domain.PaneExited
			if p.Type == "removed" {
				kind = domain.PaneClosed
			}
			g.emit(ctx, domain.HerdrEvent{
				Kind:        kind,
				PaneID:      a.PaneID,
				WorkspaceID: a.WorkspaceID,
				TabID:       a.TabID,
			})
		}
	}
}

func (g *Gateway) domainAgentLocked(t hcTerminal) domain.Agent {
	a := toDomainAgent(t)
	// Preserve the first stable session name unless the terminal has an
	// explicit hc name override, preventing topic title churn during tool runs.
	if (t.Name == nil || strings.TrimSpace(*t.Name) == "") && g.lockedTitle[t.Address] != "" {
		a.Name = g.lockedTitle[t.Address]
	}
	// Preserve a known session digest even if Windows hc temporarily reports
	// the parent shell (pwsh.exe) as foreground instead of agy.exe/opencode.exe.
	if cached := g.lockedSession[t.Address]; cached.Digest() != "" {
		a.SessionDigest = cached.Digest()
	}
	return a
}

func (g *Gateway) emit(ctx context.Context, ev domain.Event) {
	select {
	case g.events <- ev:
	case <-ctx.Done():
	}
}

func (g *Gateway) fetchTerminal(ctx context.Context, addr string) (hcTerminal, error) {
	out, err := g.runHC(ctx, "get", addr, "--json")
	if err != nil {
		return hcTerminal{}, err
	}
	var t hcTerminal
	if err := json.Unmarshal(out, &t); err != nil {
		return hcTerminal{}, err
	}
	return t, nil
}

func (g *Gateway) runHC(ctx context.Context, args ...string) ([]byte, error) {
	return runBinary(ctx, g.hcBin, args...)
}

func (g *Gateway) runApp(ctx context.Context, args ...string) ([]byte, error) {
	return runBinary(ctx, g.appBin, args...)
}

func runBinary(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, args...)
	hideConsole(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return nil, fmt.Errorf("%s %s: %s", bin, strings.Join(args, " "), msg)
		}
		return nil, fmt.Errorf("%s %s: %w", bin, strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

func classifyHCError(err error) error {
	if err == nil {
		return nil
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "not found"), strings.Contains(lower, "not_found"), strings.Contains(lower, "finished"):
		return fmt.Errorf("%w: %v", domain.ErrAgentGone, err)
	case strings.Contains(lower, "blocked"):
		return fmt.Errorf("%w: %v", domain.ErrAgentBlocked, err)
	case strings.Contains(lower, "connect"), strings.Contains(lower, "pipe"), strings.Contains(lower, "socket"):
		return fmt.Errorf("%w: %v", domain.ErrDisconnected, err)
	default:
		return err
	}
}

func mapKeyName(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "escape":
		return "esc"
	case "return":
		return "enter"
	default:
		return k
	}
}
