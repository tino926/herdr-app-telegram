package app

import (
	"context"
	"strings"
)

// statusLineReader is an optional capability implemented by backends (such as
// the hc gateway) that can supply the terminal's bottom context/quota line
// without invoking ReadScreen during formatted reply delivery.
type statusLineReader interface {
	ReadStatusLine(ctx context.Context, paneID string) string
}

func (o *outbound) readStatusLine(ctx context.Context, paneID string) string {
	sr, ok := o.herdr.(statusLineReader)
	if !ok {
		return ""
	}
	return strings.TrimSpace(sr.ReadStatusLine(ctx, paneID))
}

// ExtractTerminalStatusLine scans the last 8 non-empty lines of a terminal
// screen for a compact context/quota status bar (e.g. Antigravity's
// "Ctx: 23% | 5h: 5% | 7d: 39%" or Claude Code's "[Opus 5.5] ██░░░░ 36% | 7d: 87%").
func ExtractTerminalStatusLine(screenText string) string {
	rawLines := strings.Split(screenText, "\n")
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
