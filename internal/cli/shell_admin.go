package cli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// Elevator runs a shell script with administrator privileges.
type Elevator interface {
	RunAdmin(ctx context.Context, script string) error
}

// OSAScriptElevator requests administrator authorization on macOS.
type OSAScriptElevator struct{}

// RunAdmin runs script through macOS's administrator authorization dialog.
func (OSAScriptElevator) RunAdmin(ctx context.Context, script string) error {
	output, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", administratorAppleScript(script)).CombinedOutput()
	if err == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return osascriptError(output, err)
}

func osascriptError(output []byte, err error) error {
	diagnostic := strings.TrimSpace(string(output))
	if strings.HasSuffix(diagnostic, " (-128)") {
		return ErrCanceled
	}
	if diagnostic == "" {
		return fmt.Errorf("osascript: %w", err)
	}
	return fmt.Errorf("osascript: %s: %w", diagnostic, err)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

var appleScriptEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)

func administratorAppleScript(script string) string {
	return `do shell script "` + appleScriptEscapes.Replace(script) + `" with administrator privileges`
}

const (
	installConflictDiagnostic = "huncrow: shell command path is already in use"
	notOursDiagnostic         = "huncrow: shell command does not point to this executable"
)

func shellScriptError(err error, diagnostic string, sentinel error) error {
	if err != nil && strings.Contains(err.Error(), diagnostic+" (1)") {
		return errors.Join(sentinel, err)
	}
	return err
}

func installShellScript(link, exe string) string {
	// macOS ln treats a directory at the destination as a new installation
	// directory. The exact-path symlink syscall rejects any existing entry;
	// only a symlink is replaced.
	const symlink = `use Errno qw(EEXIST);
exit 0 if symlink $ARGV[0], $ARGV[1];
if ($! == EEXIST && -l $ARGV[1]) {
  unlink $ARGV[1] or die "remove symbolic link: $!\n";
  exit 0 if symlink $ARGV[0], $ARGV[1];
}
if ($! == EEXIST) { print STDERR "` + installConflictDiagnostic + `\n"; exit 1; }
die "create symbolic link: $!\n";`
	return "if " + ownsShellLink(link, exe) + "; then exit 0; fi; /bin/mkdir -p " + shellQuote(filepath.Dir(link)) +
		" && /usr/bin/env -i /usr/bin/perl -e " + shellQuote(symlink) + " -- " + shellQuote(exe) + " " + shellQuote(link)
}

func uninstallShellScript(link, exe string) string {
	return "if " + ownsShellLink(link, exe) + "; then /bin/unlink " + shellQuote(link) +
		"; else printf '%s\\n' " + shellQuote(notOursDiagnostic) + " >&2; exit 1; fi"
}

func ownsShellLink(link, exe string) string {
	// The suffix preserves a trailing newline in readlink's output.
	return "[ -L " + shellQuote(link) + " ] && { [ \"$(/usr/bin/readlink -n " + shellQuote(link) + " && printf .)\" = " +
		shellQuote(exe+".") + " ] || { target=$(/usr/bin/readlink -fn " + shellQuote(link) + " && printf .)" +
		" && executable=$(/usr/bin/readlink -fn " + shellQuote(exe) + " && printf .)" +
		" && [ \"$target\" = \"$executable\" ]; }; }"
}
