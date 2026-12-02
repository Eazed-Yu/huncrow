// Package fileassoc describes the file types Huncrow opens from the file
// manager, as listed in mygo.json, and whether the system opens them with
// Huncrow by default.
package fileassoc

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Association is a kind of file Huncrow opens: its extensions (lower case,
// without dots), its name, and its MIME type.
type Association struct {
	Ext      []string `json:"ext"`
	Name     string   `json:"name"`
	MimeType string   `json:"mimeType"`
}

// Config is what mygo.json says about the app and the files it opens.
type Config struct {
	Name         string        `json:"name"`
	Identifier   string        `json:"identifier"`
	Associations []Association `json:"fileAssociations"`
}

// Parse reads a mygo.json.
func Parse(config []byte) (Config, error) {
	var c Config
	if err := json.Unmarshal(config, &c); err != nil {
		return Config{}, fmt.Errorf("fileassoc: %w", err)
	}
	for i, a := range c.Associations {
		if len(a.Ext) == 0 {
			return Config{}, fmt.Errorf("fileassoc: fileAssociations[%d] has no ext", i)
		}
		for j, ext := range a.Ext {
			c.Associations[i].Ext[j] = strings.ToLower(ext)
		}
	}
	return c, nil
}

// Extensions lists the extensions of all associations, in order.
func (c Config) Extensions() []string {
	var exts []string
	for _, a := range c.Associations {
		exts = append(exts, a.Ext...)
	}
	return exts
}

// ProgID is the Windows ProgID the mygo installer registers for ext: the
// identifier's ASCII letters, digits and dots, a dot, then ext, e.g.
// "com.huncrow.app.go".
func (c Config) ProgID(ext string) string {
	prefix := strings.Map(func(r rune) rune {
		if r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, c.Identifier)
	return prefix + "." + strings.ToLower(ext)
}

// State is how many of the associations the system opens with Huncrow by
// default.
type State int

const (
	// StateUnavailable: the defaults can't be read or changed, e.g. a
	// development build, or an app the installer did not register.
	StateUnavailable State = iota
	StateNone
	StatePartial
	StateAll
)

// Status is the State, with the number of extensions Huncrow is the
// default for out of Total.
type Status struct {
	State          State
	Default, Total int
	// Groups has one entry per association, in mygo.json order, leaving out
	// those with nothing to count here (on macOS, the TypeScript .ts and
	// .mts the system takes for video). It is nil when State is
	// StateUnavailable.
	Groups []GroupStatus
	// Confirm is how the system asks the user to confirm MakeDefault.
	Confirm Confirm
}

// GroupStatus is the Status of one association.
type GroupStatus struct {
	// Name is the Association's Name, which MakeDefault takes.
	Name string
	// Ext are the extensions counted in Default and Total.
	Ext            []string
	State          State // StateNone, StatePartial or StateAll
	Default, Total int
	// Pending is how many changes MakeDefault makes for this association:
	// on macOS the system file types not yet opened with Huncrow, each
	// asking the user once; on Linux the MIME types; 0 on Windows.
	Pending int
}

// Confirm is how the system asks the user to confirm MakeDefault.
type Confirm int

const (
	// ConfirmNone: MakeDefault applies without asking (Linux).
	ConfirmNone Confirm = iota
	// ConfirmEachType: the system asks the user once per file type, one
	// at a time; when they keep the current app MakeDefault stops with
	// ErrDeclined (macOS).
	ConfirmEachType
	// ConfirmSystemSettings: MakeDefault opens the system's default apps
	// settings (Windows).
	ConfirmSystemSettings
)

// ErrDeclined is returned by MakeDefault when the user chose to keep the
// current app in a system confirmation. The types confirmed before it stay
// changed; the rest are left alone.
var ErrDeclined = errors.New("fileassoc: the user kept the current default app")

// Progress reports that MakeDefault finished done of total changes. It is
// called on MakeDefault's goroutine.
type Progress func(done, total int)

// Outcome is what MakeDefault did.
type Outcome int

const (
	// OutcomeApplied: the system now opens the associations with Huncrow
	// (macOS, Linux).
	OutcomeApplied Outcome = iota
	// OutcomeSystemSettings: the system's default apps settings opened for
	// the user to choose Huncrow there (Windows, which lets no app make
	// itself the default).
	OutcomeSystemSettings
)
