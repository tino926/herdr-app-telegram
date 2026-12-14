package hc

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/tino926/herdr-app-telegram/internal/domain"
)

// hcStatus mirrors the Status object emitted by herdr-core (hc).
type hcStatus struct {
	App      string `json:"app"`
	Kind     string `json:"kind"`
	Msg      string `json:"msg"`
	Progress *int   `json:"progress"`
	State    string `json:"state"`
	Title    string `json:"title"`
}

// hcForeground mirrors the Foreground process object in hc Terminal JSON.
type hcForeground struct {
	PID  int      `json:"pid"`
	Name string   `json:"name"`
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd"`
}

// hcTerminal mirrors the Terminal object in `hc events --json` and `hc get --json`.
type hcTerminal struct {
	Address    string            `json:"address"`
	Argv       []string          `json:"argv"`
	Cwd        string            `json:"cwd"`
	Foreground *hcForeground     `json:"foreground"`
	Labels     map[string]string `json:"labels"`
	Name       *string           `json:"name"`
	Parent     *string           `json:"parent"`
	PID        int               `json:"pid"`
	State      string            `json:"state"`
	Status     *hcStatus         `json:"status"`
	StatusMs   int64             `json:"status_ms"`
	Template   *string           `json:"template"`
	Title      string            `json:"title"`
	Turn       int64             `json:"turn"`
}

// hcSnapshot is the first JSON line emitted by `hc events --json`.
type hcSnapshot struct {
	Seq       int64        `json:"seq"`
	Terminals []hcTerminal `json:"terminals"`
}

// hcEventEnvelope is a JSON-RPC 2.0 notification line from `hc events --json`.
type hcEventEnvelope struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// hcEventParams is the `params` object of a `method == "event"` notification.
type hcEventParams struct {
	Seq      int64           `json:"seq"`
	Terminal string          `json:"terminal"`
	Type     string          `json:"type"`
	Data     json.RawMessage `json:"data"`
}

type hcReadResult struct {
	Complete bool   `json:"complete"`
	How      string `json:"how"`
	Text     string `json:"text"`
}

type hcServerStatus struct {
	Version string `json:"version"`
}

type hcListSummary struct {
	Terminals []struct {
		Address string `json:"address"`
		Agent   string `json:"agent"`
		Cwd     string `json:"cwd"`
		Name    string `json:"name"`
		Parent  string `json:"parent"`
		State   string `json:"state"`
		Status  string `json:"status"`
		Turn    int64  `json:"turn"`
		Where   string `json:"where"`
	} `json:"terminals"`
}

type herdrAppLS struct {
	Spaces []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Machine string `json:"machine"`
		Tabs    []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Terminals []struct {
				Terminal string `json:"terminal"`
				Pane     string `json:"pane"`
			} `json:"terminals"`
		} `json:"tabs"`
	} `json:"spaces"`
}

var pathPrefixRe = regexp.MustCompile(`^[~/]|^[A-Za-z]:\\`)
var digitsOnlyRe = regexp.MustCompile(`^\d+$`)

// normalizeKind maps hc's status.app strings to the kind names expected by
// domain and transcript readers.
func normalizeKind(app string) string {
	switch strings.ToLower(strings.TrimSpace(app)) {
	case "claude-code", "claude":
		return "claude"
	case "antigravity", "agy":
		return "agy"
	case "opencode":
		return "opencode"
	case "codex":
		return "codex"
	case "pi":
		return "pi"
	case "muse":
		return "muse"
	case "command-code":
		return "command-code"
	default:
		return strings.ToLower(strings.TrimSpace(app))
	}
}

// mapStatus maps hc's status.state string to domain.Status.
func mapStatus(state string) domain.Status {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "working":
		return domain.StatusWorking
	case "idle":
		return domain.StatusIdle
	case "done":
		return domain.StatusDone
	case "blocked", "error":
		return domain.StatusBlocked
	default:
		return domain.StatusUnknown
	}
}

// parseWhere splits hc's `labels.where` value (e.g. "center / 1") into
// workspace and tab labels.
func parseWhere(where string) (space, tab string) {
	where = strings.TrimSpace(where)
	if where == "" {
		return "", ""
	}
	if i := strings.LastIndex(where, " / "); i >= 0 {
		return strings.TrimSpace(where[:i]), strings.TrimSpace(where[i+3:])
	}
	return where, ""
}

// isTrackedAgent reports whether an hc terminal should be bridged as a
// Telegram agent topic: it must be live, running an agent, and either a
// top-level terminal or explicitly attached to a Herdr space (filtering out
// short-lived background sub-agent workers).
func isTrackedAgent(t hcTerminal) bool {
	if t.State != "live" || t.Status == nil || strings.TrimSpace(t.Status.App) == "" {
		return false
	}
	if t.Parent != nil && *t.Parent != "" {
		if t.Labels == nil || t.Labels["herdr.space"] == "" {
			return false
		}
	}
	return true
}

func cleanTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || pathPrefixRe.MatchString(s) {
		return ""
	}
	return s
}

func toDomainAgent(t hcTerminal) domain.Agent {
	kind := ""
	st := domain.StatusUnknown
	statusMsg := ""
	if t.Status != nil {
		kind = normalizeKind(t.Status.App)
		st = mapStatus(t.Status.State)
		statusMsg = strings.TrimSpace(t.Status.Msg)
	}

	wsID := ""
	tabID := ""
	where := ""
	if t.Labels != nil {
		wsID = t.Labels["herdr.space"]
		tabID = t.Labels["herdr.tab"]
		where = t.Labels["where"]
	}
	wsLabel, tabLabel := parseWhere(where)
	if wsID == "" {
		wsID = wsLabel
	}
	if digitsOnlyRe.MatchString(tabLabel) {
		tabLabel = ""
	}

	name := ""
	if t.Name != nil {
		name = strings.TrimSpace(*t.Name)
	}
	title := cleanTitle(t.Title)
	// Antigravity CLI reports its conversation name in status.msg while its
	// terminal title is often the shell binary path.
	if name == "" && title == "" && kind == "agy" && statusMsg != "" {
		title = statusMsg
	}
	// Promote stable session title into Name so Telegram topics show distinct
	// session names (e.g. "center · center_pc2", "QuMinutes · QuMinutes_gpu3")
	// rather than generic "<workspace> · claude".
	if name == "" && title != "" {
		name = title
	}

	// Always produce a v2 session digest so remote addresses containing "/"
	// (e.g. "gpu3/t5", "anna-ms-7e54/t2") are base64-encoded in mapping.json
	// and never split on "/" across daemon restarts.
	tuple := extractSessionTuple(t)
	digest := tuple.Digest()
	if digest == "" && t.Address != "" {
		digest = domain.SessionTuple{
			Source: "hc",
			Agent:  kind,
			Kind:   "terminal",
			Value:  t.Address,
		}.Digest()
	}

	return domain.Agent{
		Key: domain.Key{
			PaneID:        t.Address,
			TerminalID:    t.Address,
			SessionDigest: digest,
		},
		WorkspaceID:    wsID,
		WorkspaceLabel: wsLabel,
		TabID:          tabID,
		TabLabel:       tabLabel,
		Kind:           kind,
		Name:           name,
		Title:          title,
		Status:         st,
		Revision:       t.Turn,
		StateChangeSeq: t.StatusMs,
		Cwd:            t.Cwd,
	}
}

// extractSessionTuple recovers a transient SessionTuple from the foreground
// process argv when available (e.g. Antigravity --conversation=<id>, OpenCode -s <id>).
func extractSessionTuple(t hcTerminal) domain.SessionTuple {
	if t.Status == nil || t.Foreground == nil {
		return domain.SessionTuple{}
	}
	return extractSessionFromArgv(normalizeKind(t.Status.App), t.Foreground.Argv)
}

func extractSessionFromArgv(kind string, argv []string) domain.SessionTuple {
	switch kind {
	case "agy":
		for i, arg := range argv {
			if strings.HasPrefix(arg, "--conversation=") {
				if val := strings.TrimPrefix(arg, "--conversation="); val != "" {
					return domain.SessionTuple{Source: "hc", Agent: "agy", Kind: "id", Value: val}
				}
			}
			if arg == "--conversation" && i+1 < len(argv) && argv[i+1] != "" {
				return domain.SessionTuple{Source: "hc", Agent: "agy", Kind: "id", Value: argv[i+1]}
			}
		}
	case "opencode":
		for i, arg := range argv {
			if strings.HasPrefix(arg, "--session=") {
				if val := strings.TrimPrefix(arg, "--session="); val != "" {
					return domain.SessionTuple{Source: "hc", Agent: "opencode", Kind: "id", Value: val}
				}
			}
			if (arg == "-s" || arg == "--session") && i+1 < len(argv) && argv[i+1] != "" {
				return domain.SessionTuple{Source: "hc", Agent: "opencode", Kind: "id", Value: argv[i+1]}
			}
		}
	}
	return domain.SessionTuple{}
}

func extractSessionFromCommandLine(kind, cmdline string) domain.SessionTuple {
	if cmdline == "" {
		return domain.SessionTuple{}
	}
	// Trim surrounding quotes on whitespace-split tokens (sufficient for flags
	// like --conversation=<uuid> or -s <id>).
	raw := strings.Fields(cmdline)
	tokens := make([]string, 0, len(raw))
	for _, tok := range raw {
		tokens = append(tokens, strings.Trim(tok, `"'`))
	}
	return extractSessionFromArgv(kind, tokens)
}
