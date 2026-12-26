package files

import (
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unra73d/x11-aura-go/internal/fileops"
	"golang.org/x/sys/unix"
)

// entry is a line of the list.
type entry struct {
	name  string
	path  string
	low   string // for sorting and searching
	info  fs.FileInfo
	dir   bool // or a link to a folder
	link  bool
	size  int64
	time  time.Time
	trash *fileops.Trashed
}

func newEntry(path string, info fs.FileInfo) *entry {
	e := &entry{name: info.Name(), path: path, info: info, dir: info.IsDir(), size: info.Size(), time: info.ModTime()}
	if info.Mode()&fs.ModeSymlink != 0 {
		e.link = true
		if i, err := os.Stat(path); err == nil {
			e.dir, e.size = i.IsDir(), i.Size()
		}
	}
	e.low = strings.ToLower(e.name)
	return e
}

func (e *entry) hidden() bool { return strings.HasPrefix(e.name, ".") }

type order struct {
	by    string // name, size or time
	down  bool
	mixed bool // the folders are not first
}

func (o order) sort(list []*entry) {
	slices.SortStableFunc(list, func(a, b *entry) int {
		if a.dir != b.dir && !o.mixed {
			if a.dir {
				return -1
			}
			return 1
		}
		c := 0
		switch o.by {
		case "size":
			if !a.dir {
				c = cmp.Compare(a.size, b.size)
			}
		case "time":
			c = a.time.Compare(b.time)
		}
		if c == 0 {
			c = cmp.Or(fileops.Natural(a.low, b.low), strings.Compare(a.name, b.name))
		}
		if o.down {
			return -c
		}
		return c
	})
}

const firstLook = 120 * time.Millisecond

// readFolder reads a folder in the background. show gets the entries: in a large
// or slow folder first what is there after a moment, and then everything.
func readFolder(dir string, o order, stop <-chan struct{}, show func(list []*entry, done bool, err error)) {
	stopped := func() bool {
		select {
		case <-stop:
			return true
		default:
			return false
		}
	}
	f, err := os.Open(dir)
	if err != nil {
		show(nil, true, err)
		return
	}
	defer f.Close()
	var mu sync.Mutex
	var list []*entry
	began, early := time.Now(), false
	for {
		batch, err := f.ReadDir(1024)
		// Asking for the size and the time of each file is the slow part, so share it.
		var wg sync.WaitGroup
		for part := range slices.Chunk(batch, 128) {
			wg.Go(func() {
				var got []*entry
				for _, d := range part {
					if i, err := d.Info(); err == nil {
						got = append(got, newEntry(filepath.Join(dir, d.Name()), i))
					}
				}
				mu.Lock()
				list = append(list, got...)
				mu.Unlock()
			})
		}
		wg.Wait()
		if stopped() {
			return
		}
		if len(batch) == 0 || err != nil {
			if err != nil && err.Error() == "EOF" {
				err = nil
			}
			o.sort(list)
			show(list, true, err)
			return
		}
		if !early && time.Since(began) > firstLook {
			early = true
			part := slices.Clone(list)
			o.sort(part)
			show(part, false, nil)
		}
	}
}

func readTrash(o order) (list []*entry) {
	for _, t := range fileops.ListTrash() {
		i, err := os.Lstat(t.Path)
		if err != nil {
			continue
		}
		e := newEntry(t.Path, i)
		e.trash, e.name, e.time = t, filepath.Base(t.Original), t.When
		e.low = strings.ToLower(e.name)
		list = append(list, e)
	}
	o.sort(list)
	return list
}

// watch calls changed when something in a folder changes. The result stops it.
func watch(dir string, changed func()) (stop func()) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return func() {}
	}
	f := os.NewFile(uintptr(fd), "inotify")
	if _, err := unix.InotifyAddWatch(fd, dir, unix.IN_CREATE|unix.IN_DELETE|unix.IN_MOVE|unix.IN_CLOSE_WRITE|unix.IN_ATTRIB|
		unix.IN_DELETE_SELF|unix.IN_MOVE_SELF|unix.IN_ONLYDIR); err != nil {
		f.Close()
		return func() {}
	}
	go func() {
		b := make([]byte, 16<<10)
		for {
			if _, err := f.Read(b); err != nil {
				return
			}
			changed()
			time.Sleep(300 * time.Millisecond) // many changes make one reading
		}
	}()
	return func() { f.Close() }
}
