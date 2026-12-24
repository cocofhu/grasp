package store

import (
	"archive/tar"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Include the private Git sidecars as well as the visible workspace. Never
// follow links or allow an entry to escape its new, empty checkout.
func pack(out io.Writer, root string) error {
	tw := tar.NewWriter(out)
	err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == root {
			return err
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h := &tar.Header{Name: filepath.ToSlash(rel), Mode: int64(info.Mode().Perm()), Typeflag: tar.TypeDir}
		if d.IsDir() {
			return tw.WriteHeader(h)
		}
		if !info.Mode().IsRegular() {
			return errors.New("unsupported file in agent catalog")
		}
		h.Typeflag = tar.TypeReg
		h.Size = info.Size()
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, f)
		return errors.Join(err, f.Close())
	})
	return errors.Join(err, tw.Close())
}

func unpack(in io.Reader, root string) error {
	tr := tar.NewReader(in)
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !fs.ValidPath(h.Name) || h.Name == "." {
			return errors.New("invalid catalog entry")
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := dir.Mkdir(h.Name, 0700); err != nil {
				return err
			}
		case tar.TypeReg:
			f, err := dir.OpenFile(h.Name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600|h.FileInfo().Mode().Perm()&0100)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
		default:
			return errors.New("unsupported catalog entry")
		}
	}
}
