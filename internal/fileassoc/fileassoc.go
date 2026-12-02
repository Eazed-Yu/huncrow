// Package fileassoc describes the file types Huncrow opens from the file
// manager, as listed in mygo.json, and whether the system opens them with
// Huncrow by default.
package fileassoc

import (
	"encoding/json"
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
}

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
