package lspinstall

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

func extractArchive(ctx context.Context, file *os.File, size int64, a asset, staging string) (err error) {
	root, err := os.OpenRoot(staging)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	ex := archiveExtractor{ctx: ctx, root: root}
	switch a.format {
	case "zip":
		err = ex.zip(file, size)
	case "tar.gz", "gz":
		err = ex.gzip(file, a)
	default:
		return fmt.Errorf("unsupported archive format %q", a.format)
	}
	if err != nil {
		return err
	}
	if err := ex.createLinks(); err != nil {
		return err
	}
	executable, err := archivePath(a.executable)
	if err != nil {
		return err
	}
	info, err := root.Stat(executable)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("archive entry %q is not executable", a.executable)
	}
	return nil
}

type archiveReader struct {
	ctx context.Context
	io.Reader
}

func (r archiveReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

type archiveExtractor struct {
	ctx   context.Context
	root  *os.Root
	links []archiveLink
}

type archiveLink struct {
	name, target string
}

func (ex *archiveExtractor) zip(file *os.File, size int64) error {
	reader, err := zip.NewReader(file, size)
	if err != nil {
		return err
	}
	for _, entry := range reader.File {
		if err := ex.ctx.Err(); err != nil {
			return err
		}
		if err := ex.zipEntry(entry); err != nil {
			return fmt.Errorf("zip entry %q: %w", entry.Name, err)
		}
	}
	return nil
}

func (ex *archiveExtractor) zipEntry(entry *zip.File) (err error) {
	mode := entry.Mode()
	if mode.IsDir() && mode&fs.ModeSymlink == 0 {
		return ex.mkdir(entry.Name)
	}
	body, err := entry.Open()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, body.Close()) }()
	if mode&fs.ModeSymlink != 0 {
		const maxLink = 4096
		target, err := io.ReadAll(io.LimitReader(archiveReader{ex.ctx, body}, maxLink+1))
		if err != nil {
			return err
		}
		if len(target) > maxLink {
			return errors.New("symbolic link target is too long")
		}
		return ex.addLink(entry.Name, string(target))
	}
	if !mode.IsRegular() {
		return fmt.Errorf("unsupported file mode %v", mode)
	}
	return ex.writeFile(entry.Name, mode, body)
}

func (ex *archiveExtractor) gzip(file *os.File, a asset) (err error) {
	gz, err := gzip.NewReader(archiveReader{ex.ctx, file})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, gz.Close()) }()
	r := archiveReader{ex.ctx, gz}
	if a.format == "gz" {
		return ex.writeFile(a.executable, 0755, r)
	}
	if err := ex.tar(r); err != nil {
		return err
	}
	// tar may stop at the end marker before gzip checks its trailer.
	_, err = io.Copy(io.Discard, r)
	return err
}

func (ex *archiveExtractor) tar(input io.Reader) error {
	reader := tar.NewReader(input)
	for {
		entry, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch entry.Typeflag {
		case tar.TypeDir:
			err = ex.mkdir(entry.Name)
		case tar.TypeReg:
			err = ex.writeFile(entry.Name, entry.FileInfo().Mode(), reader)
		case tar.TypeSymlink:
			err = ex.addLink(entry.Name, entry.Linkname)
		default:
			err = fmt.Errorf("unsupported tar type %q", entry.Typeflag)
		}
		if err != nil {
			return fmt.Errorf("tar entry %q: %w", entry.Name, err)
		}
	}
}

func (ex *archiveExtractor) mkdir(name string) error {
	local, err := archivePath(name)
	if err != nil {
		return err
	}
	return ex.root.MkdirAll(local, 0755)
}

func (ex *archiveExtractor) writeFile(name string, mode fs.FileMode, input io.Reader) (err error) {
	local, err := archivePath(name)
	if err != nil {
		return err
	}
	if err := ex.root.MkdirAll(filepath.Dir(local), 0755); err != nil {
		return err
	}
	file, err := ex.root.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if _, err := io.Copy(file, archiveReader{ex.ctx, input}); err != nil {
		return err
	}
	return file.Chmod(mode.Perm())
}

func (ex *archiveExtractor) addLink(name, target string) error {
	local, err := archivePath(name)
	if err != nil {
		return err
	}
	if !relativeArchivePath(target) {
		return fmt.Errorf("unsafe symbolic link target %q", target)
	}
	if _, err := archivePath(path.Join(path.Dir(path.Clean(name)), target)); err != nil {
		return fmt.Errorf("unsafe symbolic link target %q: %w", target, err)
	}
	if runtime.GOOS == "windows" {
		return fmt.Errorf("cannot extract symbolic link %q: archive links are unsupported on Windows", name)
	}
	ex.links = append(ex.links, archiveLink{local, target})
	return nil
}

func (ex *archiveExtractor) createLinks() error {
	// Write files before creating links so archive entries cannot traverse them.
	for _, link := range ex.links {
		if err := ex.ctx.Err(); err != nil {
			return err
		}
		if err := ex.root.MkdirAll(filepath.Dir(link.name), 0755); err != nil {
			return err
		}
		if err := ex.root.Symlink(link.target, link.name); err != nil {
			return err
		}
	}
	for _, link := range ex.links {
		// Root resolves the whole chain and rejects escapes via symlink/.. .
		if _, err := ex.root.Stat(link.name); err != nil {
			return fmt.Errorf("invalid symbolic link %q: %w", link.name, err)
		}
	}
	return nil
}

func archivePath(name string) (string, error) {
	if relativeArchivePath(name) {
		if local, err := filepath.Localize(path.Clean(name)); err == nil {
			return local, nil
		}
	}
	return "", fmt.Errorf("unsafe archive path %q", name)
}

func relativeArchivePath(name string) bool {
	return name != "" && !path.IsAbs(name) && !strings.ContainsAny(name, "\\:\x00")
}
