package acpadapter

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxFileBytes  = 1 << 30 // 1 GiB per extracted file
	maxTotalBytes = 2 << 30 // 2 GiB per archive
)

// extractOptions selects what is unpacked from an archive.
type extractOptions struct {
	strip int
	only  []string
}

// entryName maps an archive entry to its install-relative name. ok is false
// when the entry is skipped; an unsafe name is an error.
func (o extractOptions) entryName(raw string) (name string, ok bool, err error) {
	raw = strings.ReplaceAll(raw, "\\", "/")
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", false, fmt.Errorf("unsafe archive path %q", raw)
		}
	}
	raw = strings.TrimPrefix(path.Clean("/"+raw), "/")
	if raw == "" || raw == "." {
		return "", false, nil
	}
	parts := strings.Split(raw, "/")
	if len(parts) <= o.strip {
		return "", false, nil
	}
	name = strings.Join(parts[o.strip:], "/")
	if len(o.only) == 0 {
		return name, true, nil
	}
	for _, want := range o.only {
		if name == want || strings.HasPrefix(name, strings.TrimSuffix(want, "/")+"/") {
			return name, true, nil
		}
	}
	return "", false, nil
}

// extract unpacks archive into dst. Paths are confined to dst, links are not
// followed or created, and sizes are capped.
func extract(archive string, format Format, dst string, o extractOptions) error {
	switch format {
	case FormatZip:
		return extractZip(archive, dst, o)
	case FormatTarGz:
		return extractTarGz(archive, dst, o)
	}
	return fmt.Errorf("unsupported archive format %q", format)
}

func extractZip(archive, dst string, o extractOptions) (err error) {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	var total int64
	for _, file := range reader.File {
		name, ok, nameErr := o.entryName(file.Name)
		if nameErr != nil {
			return nameErr
		}
		if !ok {
			continue
		}
		mode := file.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(name)), 0o700); err != nil {
				return err
			}
		case mode.IsRegular():
			if file.UncompressedSize64 > maxFileBytes {
				return fmt.Errorf("archive entry %q is too large", name)
			}
			src, err := file.Open()
			if err != nil {
				return fmt.Errorf("open %q: %w", name, err)
			}
			n, werr := writeFile(dst, name, src, mode.Perm())
			total += n
			if err := errors.Join(werr, src.Close()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("archive entry %q is not a regular file", name)
		}
		if total > maxTotalBytes {
			return errors.New("archive is too large")
		}
	}
	return nil
}

func extractTarGz(archive, dst string, o extractOptions) (err error) {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	zr, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("open gzip: %w", err)
	}
	defer func() { err = errors.Join(err, zr.Close()) }()
	tr := tar.NewReader(zr)
	var total int64
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read tar: %w", err)
		}
		name, ok, nameErr := o.entryName(header.Name)
		if nameErr != nil {
			return nameErr
		}
		if !ok {
			continue
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(name)), 0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if header.Size > maxFileBytes {
				return fmt.Errorf("archive entry %q is too large", name)
			}
			n, err := writeFile(dst, name, tr, os.FileMode(header.Mode).Perm())
			if err != nil {
				return err
			}
			total += n
		case tar.TypeXGlobalHeader, tar.TypeXHeader:
		default:
			return fmt.Errorf("archive entry %q is not a regular file", name)
		}
		if total > maxTotalBytes {
			return errors.New("archive is too large")
		}
	}
}

// writeFile creates name below dst. The owner can always read and write it;
// the execute bit follows the archive.
func writeFile(dst, name string, src io.Reader, perm os.FileMode) (int64, error) {
	target := filepath.Join(dst, filepath.FromSlash(name))
	if rel, err := filepath.Rel(dst, target); err != nil || strings.HasPrefix(rel, "..") {
		return 0, fmt.Errorf("unsafe archive path %q", name)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600|perm&0o100)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(src, maxFileBytes+1))
	if err == nil && n > maxFileBytes {
		err = fmt.Errorf("archive entry %q is too large", name)
	}
	return n, errors.Join(err, out.Close())
}
