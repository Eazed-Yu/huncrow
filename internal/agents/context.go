package agents

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Licoy/huncrow/internal/acp"
)

// RefKind identifies the source of a prompt reference.
type RefKind int

const (
	RefFile RefKind = iota
	RefDir
	RefSelection
	RefDiff
	RefProject
)

const maxEmbeddedFileBytes = 256 * 1024

// Ref describes a file, directory, editor selection, diff, or project reference.
type Ref struct {
	Kind      RefKind
	Path      string // Absolute file or directory path, or workspace root for RefProject.
	StartLine int    // RefSelection lines are 1-based and inclusive.
	EndLine   int
	Text      string // Selected text for RefSelection, unified diff for RefDiff.
}

// Label returns a short name for the reference. An empty project path uses root.
func (r Ref) Label(root string) string {
	filePath := r.Path
	if r.Kind == RefProject && filePath == "" {
		filePath = root
	}
	name := acp.ResourceLinkBlock(filePath).Name
	switch r.Kind {
	case RefDir:
		return strings.TrimSuffix(name, "/") + "/"
	case RefSelection:
		return fmt.Sprintf("%s:%d-%d", name, r.StartLine, r.EndLine)
	default:
		return name
	}
}

// Blocks converts references to ACP prompt blocks in input order. When
// embedding is enabled and there are file references, read must provide file
// text, preferring an open buffer. Known non-regular files and files larger than
// the size limit on disk are linked without calling read. A read failure
// produces a file link, so Blocks returns a nil error. The first nonempty
// project reference supplies the root for relative diff paths, if present.
func Blocks(refs []Ref, caps acp.PromptCapabilities, read func(path string) (string, error)) ([]acp.ContentBlock, error) {
	var root string
	for _, ref := range refs {
		if ref.Kind == RefProject && ref.Path != "" {
			root = ref.Path
			break
		}
	}

	files := make(map[string]struct{})
	blocks := make([]acp.ContentBlock, 0, len(refs))
	for _, ref := range refs {
		switch ref.Kind {
		case RefFile:
			if _, exists := files[ref.Path]; exists {
				continue
			}
			files[ref.Path] = struct{}{}
			blocks = append(blocks, fileContext(ref.Path, caps.EmbeddedContext, read))
		case RefSelection:
			blocks = append(blocks, selectionContext(ref, caps.EmbeddedContext))
		case RefDiff:
			blocks = append(blocks, diffContext(ref, root))
		case RefDir, RefProject:
			block := acp.ResourceLinkBlock(ref.Path)
			block.MimeType = ""
			blocks = append(blocks, block)
		}
	}
	return blocks, nil
}

func fileContext(filePath string, embedded bool, read func(string) (string, error)) acp.ContentBlock {
	block := acp.ResourceLinkBlock(filePath)
	if info, err := os.Stat(filePath); err == nil {
		size := info.Size()
		block.Size = &size
		if !info.Mode().IsRegular() || size > maxEmbeddedFileBytes {
			return block
		}
	}
	if !embedded {
		return block
	}
	content, err := read(filePath)
	if err != nil {
		return block
	}
	if len(content) <= maxEmbeddedFileBytes && utf8.ValidString(content) && strings.IndexByte(content, 0) < 0 {
		return acp.EmbeddedTextBlock(filePath, content)
	}
	if block.Size == nil {
		size := int64(len(content))
		block.Size = &size
	}
	return block
}

func selectionContext(ref Ref, embedded bool) acp.ContentBlock {
	if embedded {
		block := acp.EmbeddedTextBlock(ref.Path, ref.Text)
		block.Resource.URI += "#L" + strconv.Itoa(ref.StartLine)
		if ref.StartLine != ref.EndLine {
			block.Resource.URI += ":" + strconv.Itoa(ref.EndLine)
		}
		return block
	}

	location := fmt.Sprintf("%s:%d-%d", ref.Path, ref.StartLine, ref.EndLine)
	fence := backtickFence(location, 1)
	name := acp.ResourceLinkBlock(ref.Path).Name
	language := strings.TrimPrefix(path.Ext(name), ".")
	if strings.ContainsAny(language, "`\r\n") {
		language = ""
	}
	return acp.TextBlock(fence + location + fence + "\n" + fencedContext(language, ref.Text))
}

func diffContext(ref Ref, root string) acp.ContentBlock {
	name := ref.Path
	if root != "" {
		if relative, err := filepath.Rel(root, ref.Path); err == nil {
			name = filepath.ToSlash(relative)
		}
	}
	return acp.TextBlock("Changes in " + name + "\n" + fencedContext("diff", ref.Text))
}

func fencedContext(language, content string) string {
	fence := backtickFence(content, 3)
	newline := ""
	if content != "" && !strings.HasSuffix(content, "\n") {
		newline = "\n"
	}
	return fence + language + "\n" + content + newline + fence
}

func backtickFence(content string, minimum int) string {
	length := minimum
	for run := range strings.FieldsFuncSeq(content, func(r rune) bool { return r != '`' }) {
		length = max(length, len(run)+1)
	}
	return strings.Repeat("`", length)
}

// ReadPreferring returns a read function for Blocks that takes a file's text
// from open, typically a snapshot of the editor's open buffers, and reads the
// file from disk otherwise.
func ReadPreferring(open func(path string) (string, bool)) func(string) (string, error) {
	return func(filePath string) (string, error) {
		if open != nil {
			if text, ok := open(filePath); ok {
				return text, nil
			}
		}
		data, err := os.ReadFile(filePath)
		return string(data), err
	}
}
