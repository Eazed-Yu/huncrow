package locales

import "io/fs"

// Files returns the embedded JSON catalogs used to validate external translations.
func Files() fs.FS { return files }
