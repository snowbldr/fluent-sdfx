// Package atomicfile writes files that a reader never sees half of.
package atomicfile

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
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

// Replace is Write for a writer that takes a path: write fills the file at
// tmp, beside path, and it is then renamed into place. The file keeps the
// permissions the one at path had; a new one gets what any new file gets
// (0666 less the umask), which a file from os.CreateTemp does not.
func Replace(path, prefix string, write func(tmp string) error) error {
	tmp, err := create(filepath.Dir(path), prefix)
	if err != nil {
		return err
	}
	if err = write(tmp); err == nil {
		var old fs.FileInfo
		switch old, err = os.Stat(path); {
		case err == nil:
			err = os.Chmod(tmp, old.Mode().Perm())
		case errors.Is(err, fs.ErrNotExist):
			err = nil
		}
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// create makes an empty file with a name of its own in dir.
func create(dir, prefix string) (string, error) {
	for try := 0; ; try++ {
		name := filepath.Join(dir, fmt.Sprintf("%s%d", prefix, rand.Uint64()))
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
		if errors.Is(err, fs.ErrExist) && try < 100 {
			continue
		}
		if err != nil {
			return "", err
		}
		return name, f.Close()
	}
}
