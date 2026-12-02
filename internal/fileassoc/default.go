package fileassoc

import (
	"context"
	"errors"
	"slices"
)

var errDefaultUnavailable = errors.New("fileassoc: setting default applications is unavailable")

type defaultBackend interface {
	countDefaults(context.Context) (defaultCount, total int, err error)
	makeDefault(context.Context) (Outcome, error)
}

// Defaulter reads and changes which app the system opens the associations
// with. It is safe for concurrent use.
type Defaulter struct {
	cfg   Config
	total int
	open  func(context.Context, Config) (defaultBackend, error)
}

// NewDefaulter uses a snapshot of cfg for future queries and changes.
func NewDefaulter(cfg Config) *Defaulter {
	cfg.Associations = slices.Clone(cfg.Associations)
	total := 0
	for i := range cfg.Associations {
		a := &cfg.Associations[i]
		a.Ext = slices.Clone(a.Ext)
		total += len(a.Ext)
	}
	return &Defaulter{cfg: cfg, total: total, open: openDefaultBackend}
}

// Status reports how many extensions the system opens with this app.
// It returns StateUnavailable and a nil error when the app can't be the
// default here, for example if it isn't installed or platform tools are missing.
func (d *Defaulter) Status(ctx context.Context) (Status, error) {
	status := Status{State: StateUnavailable, Total: d.total}
	backend, err := d.backend(ctx)
	if err != nil || backend == nil {
		return status, err
	}
	count, total, err := backend.countDefaults(ctx)
	if err != nil {
		return status, err
	}
	if err := ctx.Err(); err != nil {
		return status, err
	}
	status.Default = count
	status.Total = total
	switch {
	case count == 0:
		status.State = StateNone
	case count == status.Total:
		status.State = StateAll
	default:
		status.State = StatePartial
	}
	return status, nil
}

// MakeDefault makes this app the default for the associations with the
// given names (all of them when names is empty), skipping file types it
// already opens. progress may be nil.
func (d *Defaulter) MakeDefault(ctx context.Context, names []string, progress Progress) (Outcome, error) {
	_, _ = names, progress // TODO(B31-4)
	backend, err := d.backend(ctx)
	if err != nil {
		return 0, err
	}
	if backend == nil {
		return 0, errDefaultUnavailable
	}
	return backend.makeDefault(ctx)
}

func (d *Defaulter) backend(ctx context.Context) (defaultBackend, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	backend, err := d.open(ctx, d.cfg)
	if err != nil {
		return nil, err
	}
	return backend, ctx.Err()
}
