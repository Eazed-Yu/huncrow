//go:build (!darwin || ios) && (!linux || android) && !windows

package fileassoc

import "context"

func openDefaultBackend(context.Context, Config) (defaultBackend, error) {
	return nil, nil
}
