package cli

import (
	"errors"

	"github.com/tino926/herdr-app-telegram/internal/domain"
)

func isNotConfigured(err error) bool  { return errors.Is(err, domain.ErrNotConfigured) }
func isAlreadyRunning(err error) bool { return errors.Is(err, domain.ErrAlreadyRunning) }
