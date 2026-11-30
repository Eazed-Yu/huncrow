// Package fonts embeds JetBrains Mono 2.304 (SIL Open Font License 1.1, see
// resources/licenses/jetbrains-mono-LICENSE), the font of code and
// terminals. The interface keeps the system's font.
package fonts

import (
	_ "embed"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Family is the family the fonts are registered under.
const Family = "JetBrains Mono"

var (
	//go:embed JetBrainsMono-Regular.ttf
	regular []byte
	//go:embed JetBrainsMono-Bold.ttf
	bold []byte
	//go:embed JetBrainsMono-Italic.ttf
	italic []byte
)

// Register registers the embedded faces with MyGo under Family. Call it
// once, before the first window opens.
func Register() error {
	for _, face := range []struct {
		name string
		data []byte
	}{{"Regular", regular}, {"Bold", bold}, {"Italic", italic}} {
		if err := ui.RegisterFont(face.data, Family); err != nil {
			return fmt.Errorf("fonts: register %s %s: %w", Family, face.name, err)
		}
	}
	return nil
}
