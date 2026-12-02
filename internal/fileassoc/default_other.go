//go:build (!darwin || ios) && (!linux || android) && !windows

package fileassoc

import "context"

const defaultConfirm = ConfirmNone

func openDefaultBackend(context.Context, Config) (defaultBackend, error) {
	return nil, nil
}
