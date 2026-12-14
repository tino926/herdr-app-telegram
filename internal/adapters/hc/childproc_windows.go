//go:build windows

package hc

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// findChildCommandLine returns the command line of a direct child process of
// parentPID whose executable name matches procName (e.g. "agy.exe"), or "" if
// none is found. Best effort with a short timeout.
func findChildCommandLine(ctx context.Context, parentPID int, procName string) string {
	if parentPID <= 0 || procName == "" {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	filter := fmt.Sprintf("ParentProcessId=%d AND Name='%s'", parentPID, procName)
	script := fmt.Sprintf("(Get-CimInstance Win32_Process -Filter \"%s\" | Select-Object -First 1 -ExpandProperty CommandLine)", filter)
	cmd := exec.CommandContext(cctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	hideConsole(cmd)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(stdout.String())
}
