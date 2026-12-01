package coding

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// maxEditBytes is the largest existing file Edit and Write will load or replace (10 MiB, as Grep reads).
const maxEditBytes = 10 << 20

// errNotRegular reports a path that is not a regular file: a FIFO, socket or device.
var errNotRegular = errors.New("not a regular file")

// bom is the UTF-8 byte order mark.
const bom = "\xef\xbb\xbf"

// openRegular opens abs for reading without blocking, so a FIFO with no writer cannot hold the call,
// and refuses anything that is not a regular file. The check is on the opened file, which also closes
// the gap between a Stat and the open.
func openRegular(abs string) (*os.File, fs.FileInfo, error) {
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // abs comes from Workspace.Resolve [M3-C1-1]
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, errNotRegular
	}
	return f, fi, nil
}

// readRegular reads a regular file of at most limit bytes into memory.
func readRegular(abs string, limit int64) ([]byte, fs.FileInfo, error) {
	f, fi, err := openRegular(abs)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	return data, fi, err
}

// startsWithBOM reports whether the file at abs begins with a UTF-8 byte order mark.
func startsWithBOM(abs string) bool {
	f, _, err := openRegular(abs)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(bom))
	n, _ := io.ReadFull(f, head)
	return string(head[:n]) == bom
}
