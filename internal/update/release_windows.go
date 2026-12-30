package update

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	archiveExt = ".zip"
	binaryName = "feedsync.exe"
)

func extract(src *os.File, member, path string) error {
	info, err := src.Stat()
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(src, info.Size())
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if f.Name != member {
			continue
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > 128<<20 {
			return fmt.Errorf("invalid executable in release archive")
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(path)
		if err != nil {
			return err
		}
		// Read through EOF so archive/zip also verifies the entry's CRC.
		n, err := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if n != int64(f.UncompressedSize64) {
			return fmt.Errorf("invalid executable size")
		}
		return closeErr
	}
	return fmt.Errorf("missing %s in release archive", member)
}

// A running Windows image can be renamed but may block replacement or deletion.
func replace(staged, target string) error {
	cleanRetired(filepath.Dir(target))
	backup := filepath.Join(filepath.Dir(staged), "previous.exe")
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("install failed: %w; restore %s to %s manually: %v", err, backup, target, restoreErr)
		}
		return err
	}
	// Windows may keep the previous image locked until the last process exits.
	if err := os.Remove(backup); err != nil {
		_ = os.Rename(backup, filepath.Join(filepath.Dir(staged), "retired.exe"))
	}
	return nil
}

// Only a completed installation can leave retired.exe. Never touch previous.exe,
// which may be the only copy after an interrupted installation.
func cleanRetired(parent string) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), stagePrefix)
		if !entry.IsDir() || !ok {
			continue
		}
		if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
			continue
		}
		dir := filepath.Join(parent, entry.Name())
		if os.Remove(filepath.Join(dir, "retired.exe")) == nil {
			_ = os.Remove(dir)
		}
	}
}
