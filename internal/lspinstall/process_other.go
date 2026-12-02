//go:build !darwin && !linux && !windows

package lspinstall

import "os/exec"

func configureProcess(*exec.Cmd) {}
