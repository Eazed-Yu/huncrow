package fileassoc

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeDefaultBackend struct {
	count func(context.Context) (int, int, error)
	make  func(context.Context) (Outcome, error)
}

func (b fakeDefaultBackend) countDefaults(ctx context.Context) (int, int, error) {
	return b.count(ctx)
}

func (b fakeDefaultBackend) makeDefault(ctx context.Context) (Outcome, error) {
	return b.make(ctx)
}

func TestDefaulterStatus(t *testing.T) {
	queryErr := errors.New("query failed")
	openErr := errors.New("open failed")
	associations := []Association{{Ext: []string{"md", "markdown"}}, {Ext: []string{"go"}}}
	for _, tc := range []struct {
		name         string
		associations []Association
		state        State
		count        int
		total        int
		err          error
	}{
		{name: "all", associations: associations, state: StateAll, count: 3, total: 3},
		{name: "partial", associations: associations, state: StatePartial, count: 2, total: 3},
		{name: "none", associations: associations, state: StateNone, total: 3},
		{name: "no associations", state: StateNone},
		{name: "backend excluded one extension", associations: associations, state: StateAll, count: 2, total: 2},
		{name: "backend excluded all extensions", associations: associations, state: StateNone},
		{name: "unavailable", associations: associations, state: StateUnavailable, total: 3},
		{name: "query error", associations: associations, state: StateUnavailable, total: 3, err: queryErr},
		{name: "open error", associations: associations, state: StateUnavailable, total: 3, err: openErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDefaulter(Config{Associations: tc.associations})
			d.open = func(context.Context, Config) (defaultBackend, error) {
				if tc.state == StateUnavailable && tc.err != queryErr {
					return nil, tc.err
				}
				return fakeDefaultBackend{count: func(context.Context) (int, int, error) {
					if tc.err != nil {
						return 0, 0, tc.err
					}
					return tc.count, tc.total, nil
				}}, nil
			}
			want := Status{State: tc.state, Default: tc.count, Total: tc.total}
			if got, err := d.Status(t.Context()); !reflect.DeepEqual(got, want) || !errors.Is(err, tc.err) {
				t.Fatalf("Status() = %+v, %v, want %+v, %v", got, err, want, tc.err)
			}
		})
	}
}

func TestDefaulterMakeDefault(t *testing.T) {
	setErr := errors.New("setting failed")
	openErr := errors.New("open failed")
	for _, tc := range []struct {
		name    string
		outcome Outcome
		err     error
	}{
		{name: "applied", outcome: OutcomeApplied},
		{name: "system settings", outcome: OutcomeSystemSettings},
		{name: "set error", err: setErr},
		{name: "open error", err: openErr},
		{name: "unavailable", err: errDefaultUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDefaulter(Config{})
			d.open = func(context.Context, Config) (defaultBackend, error) {
				switch tc.err {
				case errDefaultUnavailable:
					return nil, nil
				case openErr:
					return nil, openErr
				}
				return fakeDefaultBackend{make: func(ctx context.Context) (Outcome, error) {
					if ctx != t.Context() {
						t.Error("backend did not receive caller's context")
					}
					return tc.outcome, tc.err
				}}, nil
			}
			if got, err := d.MakeDefault(t.Context(), nil, nil); got != tc.outcome || !errors.Is(err, tc.err) {
				t.Fatalf("MakeDefault() = %v, %v, want %v, %v", got, err, tc.outcome, tc.err)
			}
		})
	}
}

func TestDefaulterCanceled(t *testing.T) {
	d := NewDefaulter(Config{Associations: []Association{{Ext: []string{"go"}}}})
	d.open = func(context.Context, Config) (defaultBackend, error) {
		t.Fatal("canceled operation opened platform backend")
		return nil, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := d.Status(ctx); !reflect.DeepEqual(got, Status{State: StateUnavailable, Total: 1}) || !errors.Is(err, context.Canceled) {
		t.Fatalf("Status() = %+v, %v, want unavailable and context.Canceled", got, err)
	}
	if _, err := d.MakeDefault(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("MakeDefault() error = %v, want context.Canceled", err)
	}
}

func TestDefaulterCanceledDuringQuery(t *testing.T) {
	d := NewDefaulter(Config{Associations: []Association{{Ext: []string{"go", "md"}}}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d.open = func(context.Context, Config) (defaultBackend, error) {
		return fakeDefaultBackend{count: func(context.Context) (int, int, error) {
			cancel()
			return 1, 1, nil
		}}, nil
	}
	if got, err := d.Status(ctx); !reflect.DeepEqual(got, Status{State: StateUnavailable, Total: 2}) || !errors.Is(err, context.Canceled) {
		t.Fatalf("Status() = %+v, %v, want unavailable and context.Canceled", got, err)
	}
}

func TestDefaulterSnapshotsConfig(t *testing.T) {
	cfg := Config{Name: "Huncrow", Associations: []Association{
		{Ext: []string{"md", "markdown"}, MimeType: "text/markdown"},
		{Ext: []string{"go"}, MimeType: "text/x-go"},
	}}
	d := NewDefaulter(cfg)
	cfg.Name = "Other App"
	cfg.Associations[0].Ext[0] = "txt"
	cfg.Associations[0].MimeType = "text/plain"
	cfg.Associations[1] = Association{}
	d.open = func(_ context.Context, got Config) (defaultBackend, error) {
		md, goSource := got.Associations[0], got.Associations[1]
		if got.Name != "Huncrow" || md.Ext[0] != "md" || md.MimeType != "text/markdown" || len(goSource.Ext) != 1 {
			t.Errorf("backend received mutated config %+v", got)
		}
		return nil, nil
	}
	if got, err := d.Status(t.Context()); got.Total != 3 || err != nil {
		t.Fatalf("Status() = %+v, %v, want 3 extensions", got, err)
	}
}
