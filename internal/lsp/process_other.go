//go:build !windows

package lsp

import "os/exec"

func hideConsole(*exec.Cmd) {}
