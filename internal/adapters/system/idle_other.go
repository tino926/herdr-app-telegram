//go:build !darwin && !windows && !linux

package system

import (
	"context"
	"time"

	"github.com/tino926/herdr-app-telegram/internal/domain"
)

// idleFor has no source on this platform; presence stays "away".
func idleFor(context.Context) (time.Duration, string, error) {
	return 0, "", domain.ErrIdleUnsupported
}
