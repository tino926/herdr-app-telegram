//go:build !windows

package hc

import "os/exec"

func hideConsole(_ *exec.Cmd) {}
