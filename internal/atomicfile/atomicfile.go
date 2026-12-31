// Package atomicfile writes files that a reader never sees half of.
package atomicfile

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
)

// Write writes a file through write and puts it at path in one step: it
// goes to a temporary file in the same directory (named with pattern, as
// in os.CreateTemp), which is then renamed. A reader sees the old file or
// the new one, and two writers at once leave one of the two whole. When
// anything fails the temporary file is removed and path is as it was.
//
// It does not force the bytes to the disk, so a power cut can still leave
// a damaged file: use it for formats that carry a checksum, or whose loss
// costs only time.
func Write(path, pattern string, perm os.FileMode, write func(io.Writer) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	b := bufio.NewWriterSize(f, 1<<20)
	if err = write(b); err != nil {
		return err
	}
	if err = b.Flush(); err != nil {
		return err
	}
	if err = f.Chmod(perm); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
