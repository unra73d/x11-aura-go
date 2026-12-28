// Package fileops copies, moves and removes files. Its rules: nothing is replaced
// without a yes, a new file appears only when it is complete, and an original is
// removed only when its copy is safe on the disk.
package fileops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Answer is what to do when the target exists.
type Answer int

const (
	Skip     Answer = iota
	Replace         // a file by a file; folders are merged
	KeepBoth        // under a new name
	Stop
)

// Conflict is a target that exists.
type Conflict struct {
	From, To         string
	FromInfo, ToInfo fs.FileInfo
	CanReplace       bool // false for a file against a folder
	Merge            bool // both are folders
}

// Progress is safe to read while the job runs.
type Progress struct {
	Files, FilesDone int64
	Bytes, BytesDone int64
	Counting         bool
	Current          string
}

// Move is something that Undo can put back.
type Move struct{ From, To string }

// Job is one copy or move. Ask is called from the goroutine of the job.
type Job struct {
	Ask func(Conflict) (answer Answer, forAll bool)

	ctx    context.Context
	mu     sync.Mutex
	p      Progress
	always map[bool]Answer // by Merge
	moving bool
	copied []original          // to another disk, to be removed when the copies are safe
	disks  map[uint64]*os.File // where these copies are

	Errors []error
	Moved  []Move   // renamed or moved things, for undo
	Made   []string // new things at the top of the target, to select them
}

func New(ctx context.Context, ask func(Conflict) (Answer, bool)) *Job {
	return &Job{Ask: ask, ctx: ctx, always: map[bool]Answer{}}
}

func (j *Job) Progress() Progress {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.p
}

func (j *Job) note(f func(*Progress)) {
	j.mu.Lock()
	f(&j.p)
	j.mu.Unlock()
}

var errStop = errors.New("stopped")

// fail remembers an error and goes on with the other files.
func (j *Job) fail(err error) {
	if err != nil && !errors.Is(err, errStop) && !errors.Is(err, context.Canceled) && len(j.Errors) < 1000 {
		j.Errors = append(j.Errors, err)
	}
}

func (j *Job) stopped() bool { return j.ctx.Err() != nil }

// Run copies or moves the sources into a folder.
func (j *Job) Run(sources []string, folder string, move bool) {
	j.moving = move
	if move {
		defer j.removeCopied() // also after a stop: what was copied has moved
	}
	if !move {
		// When the job is done, the files are on the disk and not only on their way:
		// a memory stick may be pulled out right after.
		defer func() {
			j.note(func(p *Progress) { p.Current = "" })
			if d, err := os.Open(folder); err == nil {
				j.fail(unix.Syncfs(int(d.Fd())))
				d.Close()
			}
		}()
	}
	if !move {
		j.count(sources)
	} else {
		j.note(func(p *Progress) { p.Files = int64(len(sources)) })
	}
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		j.fail(err)
		return
	}
	for _, src := range sources {
		if j.stopped() {
			return
		}
		src = filepath.Clean(src)
		info, err := os.Lstat(src)
		if err != nil {
			j.fail(err)
			continue
		}
		if info.IsDir() {
			from, err := filepath.EvalSymlinks(src)
			if err != nil {
				j.fail(err)
				continue
			}
			if within(real, from) {
				j.fail(fmt.Errorf("%s cannot go into itself", filepath.Base(src)))
				continue
			}
		}
		to := filepath.Join(folder, filepath.Base(src))
		if parent, err := filepath.EvalSymlinks(filepath.Dir(src)); err == nil && parent == real {
			if move {
				continue // it is there already
			}
			if to, err = free(to); err != nil {
				j.fail(err)
				continue
			}
		}
		var made string
		if move {
			made, err = j.move(src, to, info)
		} else {
			made, err = j.copy(src, to, info)
		}
		if made != "" {
			j.Made = append(j.Made, made)
		}
		if errors.Is(err, errStop) {
			return
		}
		j.fail(err)
		if move {
			j.note(func(p *Progress) { p.FilesDone++ })
		}
	}
}

func within(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, "/")+"/")
}

func (j *Job) count(sources []string) {
	j.note(func(p *Progress) { p.Counting = true })
	for _, s := range sources {
		filepath.WalkDir(s, func(_ string, d fs.DirEntry, err error) error {
			if j.stopped() {
				return filepath.SkipAll
			}
			if err != nil || d.IsDir() {
				return nil
			}
			size := int64(0)
			if i, err := d.Info(); err == nil && i.Mode().IsRegular() {
				size = i.Size()
			}
			j.note(func(p *Progress) { p.Files++; p.Bytes += size })
			return nil
		})
	}
	j.note(func(p *Progress) { p.Counting = false })
}

// maxName is the longest name, in bytes, that the usual file systems take.
const maxName = 255

// free finds a name that is not used, such as "a (2).txt".
func free(path string) (string, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	dir, name := filepath.Split(path)
	ext := filepath.Ext(name)
	if strings.HasSuffix(strings.TrimSuffix(name, ext), ".tar") {
		ext = ".tar" + ext
	}
	if ext == name { // .bashrc
		ext = ""
	}
	if i, err := os.Lstat(path); err == nil && i.IsDir() {
		ext = ""
	}
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		tail := fmt.Sprintf(" (%d)%s", i, ext)
		if len(tail) >= maxName/2 { // that is no real ending, so it is cut like the rest
			base, ext = name, ""
			tail = fmt.Sprintf(" (%d)", i)
		}
		if n := maxName - len(tail); len(base) > n {
			for n > 0 && !utf8.RuneStart(base[n]) {
				n--
			}
			base = base[:n]
		}
		p := filepath.Join(dir, base+tail)
		_, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return p, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// settle decides what to do about a target. It returns the path to use, or "" to skip.
func (j *Job) settle(src, to string, info fs.FileInfo) (path string, old fs.FileInfo, err error) {
	old, err = os.Lstat(to)
	if errors.Is(err, fs.ErrNotExist) {
		return to, nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if os.SameFile(info, old) && info.Mode().Type() == old.Mode().Type() && !info.IsDir() {
		return "", nil, fmt.Errorf("%s and its copy are the same file", to)
	}
	// A link in the place of the file that it leads to would be left pointing to itself.
	if info.Mode()&fs.ModeSymlink != 0 && !old.IsDir() {
		if led, err := os.Stat(src); err == nil && os.SameFile(led, old) {
			return "", nil, fmt.Errorf("%s and its copy are the same file", to)
		}
	}
	c := Conflict{From: src, To: to, FromInfo: info, ToInfo: old,
		CanReplace: info.IsDir() == old.IsDir(), Merge: info.IsDir() && old.IsDir()}
	a, known := j.always[c.Merge]
	if !known || a == Replace && !c.CanReplace {
		var all bool
		a, all = j.Ask(c)
		if all && a != Stop {
			j.always[c.Merge] = a
		}
	}
	switch {
	case a == Replace && c.CanReplace:
		return to, old, nil
	case a == KeepBoth:
		path, err = free(to)
		return path, nil, err
	case a == Stop:
		return "", nil, errStop
	}
	return "", nil, nil
}

// --- copying ---

// copy copies a file, a link or a folder. It returns the path of the copy, if there is one.
func (j *Job) copy(src, to string, info fs.FileInfo) (string, error) {
	path, old, err := j.settle(src, to, info)
	if path == "" {
		if err == nil {
			j.skipped(src, info)
		}
		return "", err
	}
	if info.IsDir() {
		_, err := j.copyFolder(src, path, info, old != nil, nil)
		return path, err
	}
	if err := j.copyFile(src, path, info, old != nil); err != nil {
		return "", err
	}
	return path, nil
}

func (j *Job) skipped(src string, info fs.FileInfo) {
	if !info.IsDir() {
		j.note(func(p *Progress) { p.FilesDone++; p.BytesDone += info.Size() })
	}
}

// copyFolder copies what is in a folder. After each entry that was copied, done is called, if it is not nil.
func (j *Job) copyFolder(src, to string, info fs.FileInfo, merge bool, done func(path string, info fs.FileInfo) error) (complete bool, err error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return false, err
	}
	if !merge {
		if err := os.Mkdir(to, 0o700); err != nil { // open to others only when it is finished
			return false, err
		}
	}
	complete = true
	for _, e := range entries {
		if j.stopped() {
			return false, errStop
		}
		from, target := filepath.Join(src, e.Name()), filepath.Join(to, e.Name())
		i, err := os.Lstat(from)
		if err != nil {
			j.fail(err)
			complete = false
			continue
		}
		var path string
		var old fs.FileInfo
		if merge {
			path, old, err = j.settle(from, target, i)
		} else {
			path = target
		}
		if errors.Is(err, errStop) {
			return false, err
		}
		if err != nil || path == "" {
			if err == nil {
				j.skipped(from, i)
			}
			j.fail(err)
			complete = false
			continue
		}
		whole := true
		if i.IsDir() {
			whole, err = j.copyFolder(from, path, i, old != nil, done)
		} else {
			err = j.copyFile(from, path, i, old != nil)
		}
		if errors.Is(err, errStop) {
			return false, err
		}
		if err == nil && whole && done != nil {
			err = done(from, i)
		}
		if err != nil || !whole {
			j.fail(err)
			complete = false
		}
	}
	if !merge {
		dress(to, info)
	}
	return complete, nil
}

// dress gives a copy the time and the permissions of the original. Some disks cannot do that, which is fine.
func dress(path string, info fs.FileInfo) {
	os.Chmod(path, info.Mode().Perm()|info.Mode()&(fs.ModeSticky))
	os.Chtimes(path, info.ModTime(), info.ModTime())
}

func (j *Job) copyFile(src, to string, info fs.FileInfo, replace bool) error {
	j.note(func(p *Progress) { p.Current = src })
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		tmp := tempName(to)
		if err := os.Symlink(link, tmp); err != nil {
			return err
		}
		if err := putInPlace(tmp, to, replace); err != nil {
			os.Remove(tmp)
			return err
		}
	case info.Mode().IsRegular():
		if err := j.copyData(src, to, info, replace); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%s is not a normal file", src)
	}
	j.note(func(p *Progress) { p.FilesDone++ })
	return nil
}

var tempCount struct {
	sync.Mutex
	n int
}

// tempName is a name next to the target that nobody uses.
func tempName(to string) string {
	tempCount.Lock()
	defer tempCount.Unlock()
	tempCount.n++
	return filepath.Join(filepath.Dir(to), fmt.Sprintf(".aura-part-%d-%d", os.Getpid(), tempCount.n))
}

const chunk = 4 << 20

func (j *Job) copyData(src, to string, info fs.FileInfo, replace bool) (err error) {
	// Without O_NONBLOCK, a file that became a pipe in the meantime would hang us.
	in, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	if now, err := in.Stat(); err != nil || !now.Mode().IsRegular() {
		return fmt.Errorf("%s has changed while it was copied", src)
	}
	tmp := tempName(to)
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			out.Close()
			os.Remove(tmp)
		}
	}()
	// On the same disk some file systems can share the data, which takes no time.
	if unix.IoctlFileClone(int(out.Fd()), int(in.Fd())) == nil {
		j.note(func(p *Progress) { p.BytesDone += info.Size() })
	} else {
		for {
			if j.stopped() {
				return errStop
			}
			n, err := io.CopyN(out, in, chunk) // inside the kernel where possible
			j.note(func(p *Progress) { p.BytesDone += n })
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
		}
	}
	copyAttributes(in, out)
	// The original will be removed. All is synced before that, but a large file
	// is written at once, so that the progress does not run far ahead of the disk.
	if j.moving && info.Size() >= chunk {
		if err := out.Sync(); err != nil {
			return err
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	dress(tmp, info)
	return putInPlace(tmp, to, replace)
}

func copyAttributes(in, out *os.File) {
	names := make([]byte, 4096)
	n, err := unix.Flistxattr(int(in.Fd()), names)
	if err != nil {
		return
	}
	val := make([]byte, 64<<10)
	for _, name := range strings.Split(strings.TrimRight(string(names[:n]), "\x00"), "\x00") {
		if strings.HasPrefix(name, "user.") {
			if n, err := unix.Fgetxattr(int(in.Fd()), name, val); err == nil {
				unix.Fsetxattr(int(out.Fd()), name, val[:n], 0)
			}
		}
	}
}

// putInPlace renames a finished file. Without replace it fails if the target exists.
func putInPlace(tmp, to string, replace bool) error {
	if replace {
		if i, err := os.Lstat(to); err == nil && i.IsDir() {
			return fmt.Errorf("%s has become a folder", to)
		}
		return os.Rename(tmp, to)
	}
	return RenameNew(tmp, to)
}

// RenameNew renames, but never replaces anything.
func RenameNew(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.ENOTSUP) { // some file systems do not know this
		if _, e := os.Lstat(to); e == nil {
			err = unix.EEXIST
		} else if errors.Is(e, fs.ErrNotExist) {
			return os.Rename(from, to)
		} else {
			err = e
		}
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

// --- moving ---

func (j *Job) move(src, to string, info fs.FileInfo) (string, error) {
	j.note(func(p *Progress) { p.Current = src })
	path, old, err := j.settle(src, to, info)
	if path == "" {
		return "", err
	}
	if old == nil {
		err = RenameNew(src, path)
		if err == nil {
			j.Moved = append(j.Moved, Move{src, path})
			return path, nil
		}
	} else if !info.IsDir() {
		if err = os.Rename(src, path); err == nil { // the yes to replace was given
			return path, nil
		}
	} else {
		return path, j.moveInto(src, path)
	}
	if !errors.Is(err, unix.EXDEV) {
		return "", err
	}
	// To another disk: copy now, and remove what was copied when all of it is on the disk.
	if err := j.target(filepath.Dir(path)); err != nil {
		return "", err
	}
	if info.IsDir() {
		if mountInside(src) {
			return "", fmt.Errorf("another disk is mounted in %s", src)
		}
		j.count([]string{src})
		whole, err := j.copyFolder(src, path, info, false, func(p string, i fs.FileInfo) error {
			j.copied = append(j.copied, original{path: p, info: i})
			return nil
		})
		if err != nil {
			return path, err
		}
		if !whole {
			return path, fmt.Errorf("%s has stayed, because not all of it could be moved", src)
		}
		j.copied = append(j.copied, original{path: src, info: info})
		return path, nil
	}
	j.note(func(p *Progress) { p.Bytes += info.Size() })
	if err := j.copyFile(src, path, info, old != nil); err != nil {
		return "", err
	}
	j.note(func(p *Progress) { p.FilesDone-- }) // the caller counts it
	j.copied = append(j.copied, original{path: src, info: info})
	return path, nil
}

// original is something that was copied to another disk and is still to be removed.
type original struct {
	path   string
	info   fs.FileInfo
	merged bool // a folder that was merged into another: it goes only if nothing stayed in it
}

// target remembers a folder that gets copies. It is opened before they are written,
// so that syncing it tells about every error of writing them.
func (j *Job) target(folder string) error {
	d, err := os.Open(folder)
	if err != nil {
		return err
	}
	i, err := d.Stat()
	if err != nil || j.disks[device(i)] != nil {
		d.Close()
		return err
	}
	if j.disks == nil {
		j.disks = map[uint64]*os.File{}
	}
	j.disks[device(i)] = d
	return nil
}

var syncDisk = func(d *os.File) error { return unix.Syncfs(int(d.Fd())) }

// removeCopied writes the copies to their disks, once for all, and then removes the originals.
func (j *Job) removeCopied() {
	defer func() {
		for _, d := range j.disks {
			d.Close()
		}
		j.copied, j.disks = nil, nil
	}()
	if len(j.copied) == 0 {
		return
	}
	j.note(func(p *Progress) { p.Current = "" })
	for _, d := range j.disks {
		if err := syncDisk(d); err != nil {
			j.fail(fmt.Errorf("the originals have stayed, because the copies may not be on the disk: %w", err))
			return
		}
	}
	stayed := map[string]bool{} // folders that cannot be empty
	for _, o := range j.copied {
		var err error
		switch {
		case stayed[o.path]:
		case o.merged:
			if left, e := os.ReadDir(o.path); e != nil || len(left) > 0 {
				stayed[o.path] = true
			} else {
				err = os.Remove(o.path)
			}
		default:
			err = remove(o.path, o.info)
		}
		if stayed[o.path] || err != nil {
			j.fail(err)
			stayed[filepath.Dir(o.path)] = true
		}
	}
}

// moveInto merges a folder into another one.
func (j *Job) moveInto(src, to string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if j.stopped() {
			return errStop
		}
		from := filepath.Join(src, e.Name())
		i, err := os.Lstat(from)
		if err == nil {
			_, err = j.move(from, filepath.Join(to, e.Name()), i)
		}
		if errors.Is(err, errStop) {
			return err
		}
		j.fail(err)
	}
	if left, err := os.ReadDir(src); err == nil && len(left) == 0 {
		return os.Remove(src)
	}
	// What was skipped is still there, and what went to another disk is until it is safe.
	j.copied = append(j.copied, original{path: src, merged: true})
	return nil
}

// remove deletes an original after it was copied. Folders must be empty by now.
func remove(path string, copied fs.FileInfo) error {
	now, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !copied.IsDir() && (!os.SameFile(now, copied) || now.Size() != copied.Size() || !now.ModTime().Equal(copied.ModTime())) {
		return fmt.Errorf("%s has changed while it was moved, so it has stayed", path)
	}
	return os.Remove(path)
}

func device(i fs.FileInfo) uint64 {
	if s, ok := i.Sys().(*syscall.Stat_t); ok {
		return uint64(s.Dev)
	}
	return 0
}

var mountInfo = "/proc/self/mountinfo"

// mountPoints reads the fifth field of the lines of mountinfo.
func mountPoints(info string) (list []string) {
	for _, line := range strings.Split(info, "\n") {
		if f := strings.Fields(line); len(f) > 4 {
			list = append(list, unescapeMount.Replace(f[4]))
		}
	}
	return list
}

// mountInside reports whether something is mounted in a folder, or on it.
func mountInside(path string) bool {
	// The list of mounts has no links in its paths. It also shows a folder of the same disk
	// that is mounted a second time, which has the same device number.
	if parent, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		real := filepath.Join(parent, filepath.Base(path))
		b, err := os.ReadFile(mountInfo)
		if err == nil && slices.ContainsFunc(mountPoints(string(b)), func(m string) bool { return within(m, real) }) {
			return true
		}
	}
	top, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return true
	}
	found := false
	filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if i, err := d.Info(); err == nil && device(i) != device(top) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// Delete removes things for good.
func Delete(ctx context.Context, paths []string) (errs []error) {
	for _, p := range paths {
		if ctx.Err() != nil {
			return errs
		}
		if i, err := os.Lstat(p); err != nil {
			errs = append(errs, err)
			continue
		} else if i.IsDir() && mountInside(p) {
			errs = append(errs, fmt.Errorf("another disk is mounted in %s", p))
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// GoodName reports whether a name can be given to a file.
func GoodName(s string) error {
	switch {
	case s == "" || s == "." || s == "..":
		return errors.New("this name is not possible")
	case strings.ContainsAny(s, "/\x00"):
		return errors.New("a name cannot have / in it")
	case len(s) > 255:
		return errors.New("this name is too long")
	}
	return nil
}

func Rename(path, name string) (string, error) {
	if err := GoodName(name); err != nil {
		return "", err
	}
	to := filepath.Join(filepath.Dir(path), name)
	if to == path {
		return to, nil
	}
	if err := RenameNew(path, to); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("%s exists already", name)
		}
		return "", err
	}
	return to, nil
}

// PutBack undoes moves, the last one first.
func PutBack(moves []Move) (errs []error) {
	for i := len(moves) - 1; i >= 0; i-- {
		m := moves[i]
		if err := os.MkdirAll(filepath.Dir(m.From), 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := RenameNew(m.To, m.From); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// Free is the space left for the user on the disk of a path.
func Free(path string) (int64, bool) {
	var s unix.Statfs_t
	if unix.Statfs(path, &s) != nil {
		return 0, false
	}
	return int64(s.Bavail) * s.Bsize, true
}
