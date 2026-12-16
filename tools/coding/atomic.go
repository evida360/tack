package coding

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// writeFileAtomic writes data to abs through a temporary file in the same directory and a rename,
// so a reader sees the old or the new content, never a mix. Missing parent directories are created.
// On any error the temporary file is removed.
func writeFileAtomic(abs string, data []byte, mode fs.FileMode) (err error) {
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // workspace directories are meant to be readable [E14-S03]
		return fmt.Errorf("create directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tack-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(name)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err = os.Chmod(name, mode); err != nil {
		return fmt.Errorf("set mode: %w", err)
	}
	if err = os.Rename(name, abs); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}
