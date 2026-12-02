package fileassoc

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

var errDefaultUnavailable = errors.New("fileassoc: setting default applications is unavailable")

type defaultBackend interface {
	groupStatuses(context.Context) ([]GroupStatus, error)
	makeDefault(context.Context, Progress) (Outcome, error)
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
	status := Status{State: StateUnavailable, Total: d.total, Confirm: defaultConfirm}
	backend, err := d.backend(ctx, d.cfg)
	if err != nil || backend == nil {
		return status, err
	}
	groups, err := backend.groupStatuses(ctx)
	if err != nil {
		return status, err
	}
	if err := ctx.Err(); err != nil {
		return status, err
	}
	status.Total = 0
	for _, group := range groups {
		if group.Total == 0 {
			continue
		}
		group.State = defaultState(group.Default, group.Total)
		group.Ext = slices.Clone(group.Ext)
		status.Groups = append(status.Groups, group)
		status.Default += group.Default
		status.Total += group.Total
	}
	status.State = defaultState(status.Default, status.Total)
	return status, nil
}

func defaultState(count, total int) State {
	switch {
	case count == 0:
		return StateNone
	case count == total:
		return StateAll
	default:
		return StatePartial
	}
}

// MakeDefault makes this app the default for the associations with the
// given names (all of them when names is empty), skipping file types it
// already opens. progress may be nil.
func (d *Defaulter) MakeDefault(ctx context.Context, names []string, progress Progress) (Outcome, error) {
	cfg, err := d.configForNames(names)
	if err != nil {
		return 0, err
	}
	backend, err := d.backend(ctx, cfg)
	if err != nil {
		return 0, err
	}
	if backend == nil {
		return 0, errDefaultUnavailable
	}
	return backend.makeDefault(ctx, progress)
}

func (d *Defaulter) configForNames(names []string) (Config, error) {
	cfg := d.cfg
	if len(names) == 0 {
		return cfg, nil
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		selected[name] = false
	}
	cfg.Associations = nil
	for _, association := range d.cfg.Associations {
		if _, ok := selected[association.Name]; ok {
			cfg.Associations = append(cfg.Associations, association)
			selected[association.Name] = true
		}
	}
	for _, name := range names {
		if !selected[name] {
			return Config{}, fmt.Errorf("fileassoc: unknown association %q", name)
		}
	}
	return cfg, nil
}

func (d *Defaulter) backend(ctx context.Context, cfg Config) (defaultBackend, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	backend, err := d.open(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return backend, ctx.Err()
}
