//go:build !windows

package hc

import "context"

func findChildCommandLine(_ context.Context, _ int, _ string) string {
	return ""
}
