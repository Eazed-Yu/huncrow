package workspace

import (
	"runtime"
	"testing"
)

func TestHasWindowsDeviceName(t *testing.T) {
	for _, prefix := range []string{"cOm", "LpT"} {
		for _, digit := range "0123456789¹²³" {
			path := `C:\workspace/` + prefix + string(digit) + ` .txt\../child`
			if !hasWindowsDeviceName(path) {
				t.Errorf("allowed %q", path)
			}
		}
	}
	for _, path := range []string{"CoN.log", "prn .txt", "AUX  ", "nul... ", `\\.\NUL`, "CONIN$", "CONOUT$"} {
		if !hasWindowsDeviceName(path) {
			t.Errorf("allowed %q", path)
		}
	}
	for _, path := range []string{".", "..", `C:\workspace/../.nul`, "console.txt", "NULled", "COM10", "LPT10", "COM²x", "LPT⁴"} {
		if hasWindowsDeviceName(path) {
			t.Errorf("rejected %q", path)
		}
	}
}

func TestInvalidWindowsPathVolumes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows volume parsing")
	}
	for _, path := range []string{`C:\work`, `\\?\C:\work`, `\\aux\COM0\work`, `\\?\UNC\aux\COM0\work`, `//?/UNC/aux/COM0/work`} {
		if invalidWindowsPath(path) {
			t.Errorf("rejected %q", path)
		}
	}
	for _, path := range []string{`C:\work\COM0.txt`, `\\.\NUL`, `\\?\AUX.log`, `\??\NUL:stream`, `\\aux\COM0\AUX.log`, `\\?\UNC\aux\COM0\file:stream`} {
		if !invalidWindowsPath(path) {
			t.Errorf("allowed %q", path)
		}
	}
}
