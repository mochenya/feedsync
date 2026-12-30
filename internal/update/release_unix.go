//go:build !windows

package update

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
)

const (
	archiveExt = ".tar.gz"
	binaryName = "feedsync"
)

func replace(staged, target string) error {
	return os.Rename(staged, target)
}

func extract(src *os.File, member, path string) error {
	gz, err := gzip.NewReader(src)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(io.LimitReader(gz, 256<<20))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("missing %s in release archive", member)
		}
		if err != nil {
			return err
		}
		if h.Name != member {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > 128<<20 {
			return fmt.Errorf("invalid executable in release archive")
		}
		out, err := os.Create(path)
		if err != nil {
			return err
		}
		_, err = io.CopyN(out, tr, h.Size)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		return os.Chmod(path, 0755)
	}
}
