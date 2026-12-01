package colortheme

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

const (
	maxVSIXBytes = 128 << 20
	vsixManifest = "extension/package.json"
)

type vsixManifestData struct {
	Publisher   string
	Contributes struct {
		Themes []vsixThemeContribution
	}
}

type vsixThemeContribution struct {
	Label   string
	Path    string
	UITheme string
}

type vsixFiles map[string]*zip.File

// ParseVSIX reads the color themes declared by a raw ZIP or gzip-wrapped VSIX.
func ParseVSIX(data []byte) ([]Theme, error) {
	files, err := openVSIX(data)
	if err != nil {
		return nil, err
	}
	manifestData, err := files.read(vsixManifest)
	if err != nil {
		return nil, err
	}
	var manifest vsixManifestData
	if err := unmarshalJSONC(manifestData, &manifest); err != nil {
		return nil, fmt.Errorf("parse %s: %w", vsixManifest, err)
	}
	if len(manifest.Contributes.Themes) == 0 {
		return nil, fmt.Errorf("%s declares no color themes", vsixManifest)
	}
	labels, err := files.readLabelTranslations(manifest.Contributes.Themes)
	if err != nil {
		return nil, err
	}
	themes := make([]Theme, 0, len(manifest.Contributes.Themes))
	usedIDs := make(map[string]bool, len(manifest.Contributes.Themes))
	for _, item := range manifest.Contributes.Themes {
		theme, err := files.parseTheme(item, labels, manifest.Publisher)
		if err != nil {
			return nil, err
		}
		slug := safeThemeSlug(theme.Name)
		for suffix := 1; ; suffix++ {
			theme.ID = "user:" + themeSlugCandidate(slug, suffix)
			if !usedIDs[theme.ID] {
				break
			}
		}
		usedIDs[theme.ID] = true
		themes = append(themes, theme)
	}
	return themes, nil
}

func (files vsixFiles) parseTheme(item vsixThemeContribution, labels map[string]string, publisher string) (Theme, error) {
	data, location, err := files.readReference(vsixManifest, item.Path)
	if err != nil {
		return Theme{}, fmt.Errorf("read VSIX theme %q: %w", item.Path, err)
	}
	fallback := strings.TrimSuffix(path.Base(location), path.Ext(location))
	theme, err := parseVSCode(data, location, fallback, item.UITheme, files.readReference)
	if err != nil {
		return Theme{}, err
	}
	label := strings.TrimSpace(item.Label)
	if key := vsixLabelKey(label); key != "" {
		label = strings.TrimSpace(labels[key])
	}
	if label != "" {
		theme.Name = label
	}
	if theme.Author == "" {
		theme.Author = strings.TrimSpace(publisher)
	}
	return theme, nil
}

func (files vsixFiles) readLabelTranslations(themes []vsixThemeContribution) (map[string]string, error) {
	const labelsFile = "extension/package.nls.json"
	if _, present := files[labelsFile]; !present {
		return nil, nil
	}
	for _, theme := range themes {
		if vsixLabelKey(strings.TrimSpace(theme.Label)) == "" {
			continue
		}
		data, err := files.read(labelsFile)
		if err != nil {
			return nil, err
		}
		var labels map[string]string
		if err := unmarshalJSONC(data, &labels); err != nil {
			return nil, fmt.Errorf("parse %s: %w", labelsFile, err)
		}
		return labels, nil
	}
	return nil, nil
}

func vsixLabelKey(label string) string {
	if len(label) > 2 && strings.HasPrefix(label, "%") && strings.HasSuffix(label, "%") {
		return label[1 : len(label)-1]
	}
	return ""
}

func openVSIX(data []byte) (vsixFiles, error) {
	if len(data) > maxVSIXBytes {
		return nil, fmt.Errorf("VSIX exceeds %d bytes", maxVSIXBytes)
	}
	if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		stream, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("open gzip-wrapped VSIX: %w", err)
		}
		data, err = readThemePayload(stream, maxVSIXBytes)
		if err := errors.Join(err, stream.Close()); err != nil {
			return nil, fmt.Errorf("read gzip-wrapped VSIX: %w", err)
		}
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open VSIX ZIP: %w", err)
	}
	files := make(vsixFiles, len(archive.File))
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		if !validVSIXPath(name) {
			return nil, fmt.Errorf("invalid VSIX archive path %q", file.Name)
		}
		if _, exists := files[name]; exists {
			return nil, fmt.Errorf("duplicate VSIX archive path %q", name)
		}
		files[name] = file
	}
	return files, nil
}

func (files vsixFiles) read(location string) (_ []byte, err error) {
	file, ok := files[location]
	if !ok {
		return nil, fmt.Errorf("VSIX file %q: %w", location, fs.ErrNotExist)
	}
	if !file.Mode().IsRegular() {
		return nil, fmt.Errorf("VSIX file %q is not a regular file", location)
	}
	if file.UncompressedSize64 > maxThemeFileBytes {
		return nil, fmt.Errorf("VSIX file %q exceeds %d bytes", location, maxThemeFileBytes)
	}
	reader, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open VSIX file %q: %w", location, err)
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	data, err := readThemePayload(reader, maxThemeFileBytes)
	if err != nil {
		return nil, fmt.Errorf("read VSIX file %q: %w", location, err)
	}
	return data, nil
}

func (files vsixFiles) readReference(location, reference string) ([]byte, string, error) {
	if reference == "" || path.IsAbs(reference) || strings.ContainsAny(reference, "\\:\x00") {
		return nil, "", fmt.Errorf("invalid VSIX theme reference %q", reference)
	}
	relative := strings.TrimPrefix(location, "extension/")
	resolved := path.Join(path.Dir(relative), reference)
	if resolved == "." || !validVSIXPath(resolved) {
		return nil, "", fmt.Errorf("VSIX theme reference %q escapes the extension directory", reference)
	}
	resolved = "extension/" + resolved
	data, err := files.read(resolved)
	return data, resolved, err
}

func validVSIXPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00")
}
