package fileassoc

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fakeDefaultBackend struct {
	status func(context.Context) ([]GroupStatus, error)
	make   func(context.Context, Progress) (Outcome, error)
}

func (b fakeDefaultBackend) groupStatuses(ctx context.Context) ([]GroupStatus, error) {
	return b.status(ctx)
}

func (b fakeDefaultBackend) makeDefault(ctx context.Context, progress Progress) (Outcome, error) {
	return b.make(ctx, progress)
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
				return fakeDefaultBackend{status: func(context.Context) ([]GroupStatus, error) {
					if tc.err != nil {
						return nil, tc.err
					}
					return []GroupStatus{{Default: tc.count, Total: tc.total}}, nil
				}}, nil
			}
			want := Status{State: tc.state, Default: tc.count, Total: tc.total, Confirm: defaultConfirm}
			if tc.state != StateUnavailable && tc.total > 0 {
				want.Groups = []GroupStatus{{State: tc.state, Default: tc.count, Total: tc.total}}
			}
			if got, err := d.Status(t.Context()); !reflect.DeepEqual(got, want) || !errors.Is(err, tc.err) {
				t.Fatalf("Status() = %+v, %v, want %+v, %v", got, err, want, tc.err)
			}
		})
	}
}

func TestDefaulterStatusGroups(t *testing.T) {
	d := NewDefaulter(Config{Associations: []Association{
		{Name: "Go", Ext: []string{"go"}},
		{Name: "Shell", Ext: []string{"sh", "bash"}},
		{Name: "TypeScript", Ext: []string{"ts", "mts"}},
		{Name: "JSON", Ext: []string{"json"}},
	}})
	d.open = func(_ context.Context, cfg Config) (defaultBackend, error) {
		return fakeDefaultBackend{status: func(context.Context) ([]GroupStatus, error) {
			goSource, shell, typeScript, jsonGroup := cfg.Associations[0], cfg.Associations[1], cfg.Associations[2], cfg.Associations[3]
			return []GroupStatus{
				{Name: goSource.Name, Ext: goSource.Ext, Default: 1, Total: 1},
				{Name: shell.Name, Ext: shell.Ext, Default: 1, Total: 2, Pending: 1},
				{Name: typeScript.Name},
				{Name: jsonGroup.Name, Ext: jsonGroup.Ext, Total: 1, Pending: 1},
			}, nil
		}}, nil
	}
	want := Status{
		State: StatePartial, Default: 2, Total: 4, Confirm: defaultConfirm,
		Groups: []GroupStatus{
			{Name: "Go", Ext: []string{"go"}, State: StateAll, Default: 1, Total: 1},
			{Name: "Shell", Ext: []string{"sh", "bash"}, State: StatePartial, Default: 1, Total: 2, Pending: 1},
			{Name: "JSON", Ext: []string{"json"}, State: StateNone, Total: 1, Pending: 1},
		},
	}
	got, err := d.Status(t.Context())
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Status() = %+v, %v, want %+v", got, err, want)
	}
	got.Groups[0].Ext[0] = "mutated"
	got.Groups[1] = GroupStatus{}
	if got, err := d.Status(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Status() after mutating the previously returned groups = %+v, %v, want %+v", got, err, want)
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
				return fakeDefaultBackend{make: func(ctx context.Context, progress Progress) (Outcome, error) {
					if ctx != t.Context() {
						t.Error("backend did not receive caller's context")
					}
					if progress != nil {
						t.Error("backend did not receive nil progress")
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

func TestDefaulterMakeDefaultSelection(t *testing.T) {
	associations := []Association{
		{Name: "Go", Ext: []string{"go"}},
		{Name: "JSON", Ext: []string{"json"}},
		{Name: "Markdown", Ext: []string{"md", "markdown"}},
	}
	for _, tc := range []struct {
		name  string
		names []string
		want  []Association
	}{
		{name: "all", want: associations},
		{name: "subset in config order", names: []string{"Markdown", "Go", "Markdown"}, want: []Association{associations[0], associations[2]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDefaulter(Config{Name: "Huncrow", Identifier: "com.huncrow.app", Associations: associations})
			d.open = func(_ context.Context, cfg Config) (defaultBackend, error) {
				want := Config{Name: "Huncrow", Identifier: "com.huncrow.app", Associations: tc.want}
				if !reflect.DeepEqual(cfg, want) {
					t.Fatalf("backend config = %+v, want %+v", cfg, want)
				}
				return fakeDefaultBackend{make: func(_ context.Context, progress Progress) (Outcome, error) {
					progress(1, 2)
					progress(2, 2)
					return OutcomeApplied, nil
				}}, nil
			}
			var updates [][2]int
			progress := func(done, total int) { updates = append(updates, [2]int{done, total}) }
			if got, err := d.MakeDefault(t.Context(), tc.names, progress); got != OutcomeApplied || err != nil {
				t.Fatalf("MakeDefault() = %v, %v, want OutcomeApplied, nil", got, err)
			}
			if want := [][2]int{{1, 2}, {2, 2}}; !reflect.DeepEqual(updates, want) {
				t.Fatalf("progress = %v, want %v", updates, want)
			}
		})
	}
}

func TestDefaulterMakeDefaultUnknownName(t *testing.T) {
	d := NewDefaulter(Config{Associations: []Association{{Name: "Go", Ext: []string{"go"}}}})
	d.open = func(context.Context, Config) (defaultBackend, error) {
		t.Fatal("unknown association opened platform backend")
		return nil, nil
	}
	if _, err := d.MakeDefault(t.Context(), []string{"Go", "go"}, nil); err == nil || !strings.Contains(err.Error(), `unknown association "go"`) {
		t.Fatalf("MakeDefault() error = %v, want unknown association error", err)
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
	if got, err := d.Status(ctx); !reflect.DeepEqual(got, Status{State: StateUnavailable, Total: 1, Confirm: defaultConfirm}) || !errors.Is(err, context.Canceled) {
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
		return fakeDefaultBackend{status: func(context.Context) ([]GroupStatus, error) {
			cancel()
			return []GroupStatus{{Default: 1, Total: 1}}, nil
		}}, nil
	}
	if got, err := d.Status(ctx); !reflect.DeepEqual(got, Status{State: StateUnavailable, Total: 2, Confirm: defaultConfirm}) || !errors.Is(err, context.Canceled) {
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
