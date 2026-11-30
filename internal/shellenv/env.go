// Package shellenv loads the environment of a user's login shell.
package shellenv

import (
	"bytes"
	"context"
	"os"
	"slices"
	"time"
)

// Resolve loads the login shell environment within timeout.
// On Windows it returns the process environment.
func Resolve(ctx context.Context, timeout time.Duration) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return resolve(ctx)
}

// ParseEnv0 parses NUL-separated environment entries after the marker.
// The marker may be followed by a newline or a NUL separator.
func ParseEnv0(out []byte, marker string) []string {
	env, _ := parseEnv0(out, marker)
	return env
}

func parseEnv0(out []byte, marker string) ([]string, bool) {
	_, payload, found := bytes.Cut(out, []byte(marker))
	if marker == "" || !found {
		return nil, false
	}
	payload = bytes.TrimPrefix(payload, []byte{'\n'})
	var env []string
	for entry := range bytes.SplitSeq(payload, []byte{0}) {
		key, _, ok := bytes.Cut(entry, []byte{'='})
		if !ok || len(key) == 0 {
			continue
		}
		switch string(key) {
		case "SHLVL", "_", "PWD", "OLDPWD":
		default:
			env = append(env, string(entry))
		}
	}
	return env, true
}

// Resolver loads a shell environment once. Its methods are safe for concurrent use.
type Resolver struct {
	ctx  context.Context
	done chan struct{}
	env  []string
	err  error
}

// Start begins resolving the shell environment in the background.
func Start(ctx context.Context, timeout time.Duration) *Resolver {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	r := &Resolver{ctx: ctx, done: make(chan struct{})}
	go func() {
		defer cancel()
		r.env, r.err = Resolve(ctx, timeout)
		close(r.done)
	}()
	return r
}

// Env waits for the resolution or its deadline and returns an independent slice.
// It uses the current process environment if the resolution fails.
func (r *Resolver) Env() []string {
	select {
	case <-r.done:
	case <-r.ctx.Done():
	}
	if r.Ready() && r.err == nil {
		return slices.Clone(r.env)
	}
	return os.Environ()
}

// Ready reports whether the background resolution has finished, including on failure.
func (r *Resolver) Ready() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// Err returns the resolution error or nil while the resolution is still pending.
func (r *Resolver) Err() error {
	if r.Ready() {
		return r.err
	}
	return nil
}
