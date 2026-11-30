//go:build !windows

package gitx

import "os/exec"

func configureProcess(*exec.Cmd) {}
