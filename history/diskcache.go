package history

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"github.com/snowbldr/fluent-sdfx/internal/atomicfile"
	"github.com/snowbldr/fluent-sdfx/sculpt"
)

// The disk cache keeps grids between runs. It is only ever a shortcut:
// whatever is wrong with a file or the directory, the grid is computed as
// if there were no cache, and CacheStats says what happened.
//
// A file is a head (cacheHead as JSON, its length before it and its
// SHA-256 after) and the grid as sculpt.Grid.Encode writes it, checksum and
// all. Its name is a hash of its key; the key inside is compared in full.
type diskCache struct {
	dir   string
	limit int64  // bytes; negative for none
	stamp string // everything in the key but the step

	mu    sync.Mutex
	stats CacheStats
}

// CacheStats counts what a runtime did with its cache directory.
type CacheStats struct {
	Dir    string `json:"dir,omitempty"` // "" when there is no disk cache, by choice or by Error
	Loads  int    `json:"loads"`         // grids read instead of computed
	Saves  int    `json:"saves"`
	Pruned int    `json:"pruned"` // files removed to stay under the limit
	Errors int    `json:"errors"` // files that could not be read, trusted or written; their grids were computed
	Error  string `json:"error,omitempty"`
}

// CacheStats returns what the runtime has done with Options.CacheDir.
func (rt *Runtime) CacheStats() CacheStats {
	if rt.disk == nil {
		return CacheStats{}
	}
	rt.disk.mu.Lock()
	defer rt.disk.mu.Unlock()
	return rt.disk.stats
}

const (
	// cacheVersion changes when the file or the meaning of a key does.
	cacheVersion      = 1
	defaultCacheBytes = 1 << 30
	// A temporary file this old was left by a process that died; a live
	// one is written in well under a second.
	staleTemp = time.Hour
)

var (
	cacheName = regexp.MustCompile(`^[0-9a-f]{64}\.sdfgrid$`)
	cacheTemp = regexp.MustCompile(`^\.sdfgrid-[0-9]+\.tmp$`)
)

// diskItem is one grid and what it is the result of.
type diskItem struct {
	kind          string // bake or grid
	hash          string // the step's cache key
	grid          *sculpt.Grid
	consumes      []string // for a grid step, what evaluating it would have found it used
	consumesInput bool
}

type cacheHead struct {
	Key           string   `json:"key"`
	Consumes      []string `json:"consumes,omitempty"`
	ConsumesInput bool     `json:"consumesInput,omitempty"`
}

func openDiskCache(o Options) *diskCache {
	if o.CacheDir == "" {
		return nil
	}
	c := &diskCache{dir: o.CacheDir, limit: o.CacheBytes}
	if c.limit == 0 {
		c.limit = defaultCacheBytes
	}
	code, err := codeStamp()
	if err == nil {
		err = os.MkdirAll(c.dir, 0o755)
	}
	if err != nil {
		c.fail(fmt.Errorf("cache off: %w", err))
		return c
	}
	c.stats.Dir = c.dir
	c.stamp = fmt.Sprintf("v%d code=%s bakeEvery=%d bakeCells=%d", cacheVersion, code, o.BakeEvery, o.BakeCells)
	return c
}

func (c *diskCache) off() bool { return c == nil || c.stamp == "" }

func (c *diskCache) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats.Errors++
	c.stats.Error = err.Error()
}

func (c *diskCache) count(n *int, by int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	*n += by
}

func (c *diskCache) key(it *diskItem) string { return c.stamp + " " + it.kind + "=" + it.hash }

func (c *diskCache) path(it *diskItem) string {
	sum := sha256.Sum256([]byte(c.key(it)))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".sdfgrid")
}

// load fills in the item's grid from its file. false means compute it.
func (c *diskCache) load(it *diskItem) bool {
	if c.off() {
		return false
	}
	path := c.path(it)
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err == nil {
		defer f.Close()
		err = c.read(f, it)
	}
	if err != nil {
		c.fail(fmt.Errorf("%s: %w; computed instead", path, err))
		return false
	}
	now := time.Now()
	os.Chtimes(path, now, now) // the last use, for prune; if it fails the file only looks older
	c.count(&c.stats.Loads, 1)
	return true
}

func (c *diskCache) read(f io.Reader, it *diskItem) error {
	r := bufio.NewReaderSize(f, 1<<20)
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return err
	}
	if n > 1<<20 { // a guard: a head is a few hundred bytes
		return fmt.Errorf("not a cache file")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	var sum [sha256.Size]byte
	if _, err := io.ReadFull(r, sum[:]); err != nil {
		return err
	}
	if sha256.Sum256(b) != sum {
		return fmt.Errorf("damaged: the checksum of its head does not match")
	}
	var head cacheHead
	if err := json.Unmarshal(b, &head); err != nil {
		return err
	}
	if head.Key != c.key(it) {
		return fmt.Errorf("it belongs to another step or program")
	}
	g, err := sculpt.DecodeGrid(r)
	if err != nil {
		return err
	}
	if _, err := r.ReadByte(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("there is more after the grid")
	}
	it.grid, it.consumes, it.consumesInput = g, head.Consumes, head.ConsumesInput
	return nil
}

// save writes the item's file and then keeps the directory under its
// limit. Two processes saving the same item write the same bytes, and the
// rename leaves one of the two files.
func (c *diskCache) save(it *diskItem) {
	if c.off() {
		return
	}
	path := c.path(it)
	err := atomicfile.Write(path, ".sdfgrid-*.tmp", 0o644, func(w io.Writer) error {
		b, err := json.Marshal(cacheHead{Key: c.key(it), Consumes: it.consumes, ConsumesInput: it.consumesInput})
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out := binary.LittleEndian.AppendUint32(nil, uint32(len(b)))
		if _, err := w.Write(append(append(out, b...), sum[:]...)); err != nil {
			return err
		}
		return it.grid.Encode(w, false)
	})
	if err != nil {
		c.fail(fmt.Errorf("%s: not saved: %w", path, err))
		return
	}
	c.count(&c.stats.Saves, 1)
	c.prune()
}

// prune removes the cache's own files, those unused for longest first,
// until the directory is under the limit, and temporary files that a dead
// process left. Files with any other name are not touched. Another process
// pruning at the same time only makes a removal find nothing.
func (c *diskCache) prune() {
	list, err := os.ReadDir(c.dir)
	if err != nil {
		c.fail(err)
		return
	}
	type file struct {
		path string
		size int64
		used time.Time
	}
	var files []file
	total := int64(0)
	for _, d := range list {
		ours, temp := cacheName.MatchString(d.Name()), cacheTemp.MatchString(d.Name())
		if !ours && !temp {
			continue
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		path := filepath.Join(c.dir, d.Name())
		if temp {
			if time.Since(fi.ModTime()) > staleTemp {
				os.Remove(path)
			}
			continue
		}
		files = append(files, file{path, fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	if c.limit < 0 || total <= c.limit {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].used.Before(files[j].used) })
	removed := 0
	for _, f := range files {
		if total <= c.limit {
			break
		}
		if err := os.Remove(f.path); err == nil {
			removed++
		} else if !errors.Is(err, fs.ErrNotExist) {
			c.fail(err)
			continue
		}
		total -= f.size
	}
	c.count(&c.stats.Pruned, removed)
}

// started is about when this process began: before it, its executable was
// already the one that is running.
var started = time.Now()

// codeStamp identifies the code that is running: a hash of the executable,
// which holds this library, sdfx and every registered function, and what
// the build says about itself. A change to any of them is a new stamp. A
// variable so a test can pretend the code changed.
var codeStamp = sync.OnceValues(func() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if fi.ModTime().After(started) {
		// Rebuilt since: the file is not the code in memory any more, and
		// its hash would file this code's grids under the new code's name.
		// A copy that keeps the old file's date (cp -p) over a running
		// program gets past this; build info, below, still tells versions
		// apart.
		return "", fmt.Errorf("%s changed after this program started; restart it to use the cache", path)
	}
	hw := sha256.New()
	if _, err := io.Copy(hw, f); err != nil {
		return "", err
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		fmt.Fprint(hw, bi)
	}
	return hex.EncodeToString(hw.Sum(nil)), nil
})
