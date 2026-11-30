//go:build windows

package gitx

import (
	"os/exec"
	"testing"
)

func TestGitRunnerHidesWindowsConsole(t *testing.T) {
	const createNoWindow = 0x08000000
	cmd := new(exec.Cmd)
	configureProcess(cmd)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("process attributes = %+v", cmd.SysProcAttr)
	}
}
