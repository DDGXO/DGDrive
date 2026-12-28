package mountfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

var (
	ErrInvalidPath   = errors.New("invalid path")
	ErrSymlink       = errors.New("symlink not allowed")
	ErrReadOnly      = errors.New("mount is read-only")
	ErrNotDir        = errors.New("not a directory")
	ErrIsDir         = errors.New("is a directory")
	ErrSpecialFile   = errors.New("special file not allowed")
	ErrForbiddenRoot = errors.New("mount root overlaps a forbidden path")
	ErrExist         = fs.ErrExist
	ErrNotFound      = fs.ErrNotExist
)

var builtinForbidden = []string{"/proc", "/sys", "/dev"}

type Entry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"isDir"`
	IsSymlink bool   `json:"isSymlink,omitempty"`
	Size      int64  `json:"size"`
	ModTime   int64  `json:"modTime"`
}

type FS struct {
	root     string
	readOnly bool
}

func (f *FS) Root() string   { return f.root }
func (f *FS) ReadOnly() bool { return f.readOnly }

func New(root string, readOnly bool, forbidden []string) (*FS, error) {
	if root == "" || strings.ContainsRune(root, 0) {
		return nil, ErrInvalidPath
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	canonical, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrNotDir
	}
	if canonical == string(filepath.Separator) {
		return nil, ErrForbiddenRoot
	}
	for _, prefix := range append(append([]string{}, builtinForbidden...), forbidden...) {
		if prefix == "" {
			continue
		}
		pAbs, err := filepath.Abs(prefix)
		if err != nil {
			return nil, err
		}
		if resolved, err := filepath.EvalSymlinks(pAbs); err == nil {
			pAbs = resolved
		}
		if overlaps(canonical, pAbs) {
			return nil, fmt.Errorf("%w: %s", ErrForbiddenRoot, prefix)
		}
	}
	return &FS{root: canonical, readOnly: readOnly}, nil
}

func overlaps(a, b string) bool {
	return a == b ||
		strings.HasPrefix(a, b+string(filepath.Separator)) ||
		strings.HasPrefix(b, a+string(filepath.Separator))
}

func cleanRel(rel string, allowRoot bool) ([]string, error) {
	if strings.ContainsRune(rel, 0) || filepath.IsAbs(rel) ||
		strings.HasPrefix(rel, "/") {
		return nil, ErrInvalidPath
	}
	if rel == "" || rel == "." {
		if allowRoot {
			return nil, nil
		}
		return nil, ErrInvalidPath
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, ErrInvalidPath
		}
	}
	return parts, nil
}

func (f *FS) resolve(rel string, allowRoot bool) (string, os.FileInfo, error) {
	parts, err := cleanRel(rel, allowRoot)
	if err != nil {
		return "", nil, err
	}
	current := f.root
	var info os.FileInfo
	for i, part := range parts {
		current = filepath.Join(current, part)
		info, err = os.Lstat(current)
		if err != nil {
			return "", nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", nil, ErrSymlink
		}
		if i < len(parts)-1 && !info.IsDir() {
			return "", nil, ErrNotDir
		}
	}
	if len(parts) == 0 {
		info, err = os.Lstat(f.root)
		if err != nil {
			return "", nil, err
		}
	}
	return current, info, nil
}

func (f *FS) resolveParent(rel string) (string, string, error) {
	parts, err := cleanRel(rel, false)
	if err != nil {
		return "", "", err
	}
	parent := f.root
	for _, part := range parts[:len(parts)-1] {
		parent = filepath.Join(parent, part)
		info, err := os.Lstat(parent)
		if err != nil {
			return "", "", err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", "", ErrSymlink
		}
		if !info.IsDir() {
			return "", "", ErrNotDir
		}
	}
	return parent, parts[len(parts)-1], nil
}

func entryFor(rel string, info os.FileInfo) Entry {
	name := info.Name()
	if rel == "" || rel == "." {
		name = ""
	}
	e := Entry{
		Name:      name,
		Path:      rel,
		IsDir:     info.IsDir(),
		IsSymlink: info.Mode()&fs.ModeSymlink != 0,
		ModTime:   info.ModTime().Unix(),
	}
	if info.Mode().IsRegular() {
		e.Size = info.Size()
	}
	if e.Path == "." {
		e.Path = ""
	}
	return e
}

func (f *FS) List(rel string) ([]Entry, error) {
	abs, info, err := f.resolve(rel, true)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrNotDir
	}
	dir, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	des, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		fi, err := de.Info()
		if err != nil {
			continue
		}
		child := de.Name()
		if rel != "" && rel != "." {
			child = rel + "/" + de.Name()
		}
		out = append(out, entryFor(child, fi))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (f *FS) Stat(rel string) (Entry, error) {
	_, info, err := f.resolve(rel, true)
	if err != nil {
		return Entry{}, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return Entry{}, ErrSpecialFile
	}
	return entryFor(rel, info), nil
}

func (f *FS) Open(rel string) (*os.File, Entry, error) {
	abs, info, err := f.resolve(rel, false)
	if err != nil {
		return nil, Entry{}, err
	}
	if info.IsDir() {
		return nil, Entry{}, ErrIsDir
	}
	if !info.Mode().IsRegular() {
		return nil, Entry{}, ErrSpecialFile
	}
	file, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, Entry{}, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		file.Close()
		if err != nil {
			return nil, Entry{}, err
		}
		return nil, Entry{}, ErrSymlink
	}
	return file, entryFor(rel, opened), nil
}

func (f *FS) checkWritable() error {
	if f.readOnly {
		return ErrReadOnly
	}
	return nil
}

func (f *FS) Create(rel string, r io.Reader) (int64, error) {
	return f.writeAtomic(rel, r, false)
}

func (f *FS) Replace(rel string, r io.Reader) (int64, error) {
	return f.writeAtomic(rel, r, true)
}

func (f *FS) writeAtomic(rel string, r io.Reader, overwrite bool) (int64, error) {
	if err := f.checkWritable(); err != nil {
		return 0, err
	}
	parent, name, err := f.resolveParent(rel)
	if err != nil {
		return 0, err
	}
	dest := filepath.Join(parent, name)
	mode := os.FileMode(0o644)
	if info, err := os.Lstat(dest); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return 0, ErrSymlink
		}
		if info.IsDir() {
			return 0, ErrIsDir
		}
		if !info.Mode().IsRegular() {
			return 0, ErrSpecialFile
		}
		if !overwrite {
			return 0, ErrExist
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	tmp, err := os.CreateTemp(parent, ".dgxo-upload-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	written, err := io.Copy(tmp, r)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, err
	}
	if overwrite {
		err = os.Rename(tmpName, dest)
	} else {

		err = os.Link(tmpName, dest)
	}
	if err != nil {
		return 0, err
	}
	syncDir(parent)
	return written, nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

func (f *FS) Mkdir(rel string) error {
	if err := f.checkWritable(); err != nil {
		return err
	}
	parent, name, err := f.resolveParent(rel)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(filepath.Join(parent, name)); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return ErrSymlink
		}
		return ErrExist
	}
	return os.Mkdir(filepath.Join(parent, name), 0o755)
}

func (f *FS) Rename(oldRel, newRel string) error {
	if err := f.checkWritable(); err != nil {
		return err
	}
	oldAbs, info, err := f.resolve(oldRel, false)
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return ErrSpecialFile
	}
	parent, name, err := f.resolveParent(newRel)
	if err != nil {
		return err
	}
	dest := filepath.Join(parent, name)
	if _, err := os.Lstat(dest); err == nil {
		return ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if info.IsDir() && (dest == oldAbs ||
		strings.HasPrefix(dest, oldAbs+string(filepath.Separator))) {
		return ErrInvalidPath
	}
	if err := os.Rename(oldAbs, dest); err != nil {
		return err
	}
	syncDir(parent)
	return nil
}

func (f *FS) Delete(rel string) error {
	if err := f.checkWritable(); err != nil {
		return err
	}
	abs, info, err := f.resolve(rel, false)
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return ErrSpecialFile
	}
	return os.Remove(abs)
}

func (f *FS) DeleteRecursive(rel string) error {
	if err := f.checkWritable(); err != nil {
		return err
	}
	abs, info, err := f.resolve(rel, false)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return f.Delete(rel)
	}
	err = filepath.WalkDir(abs, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return ErrSymlink
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return ErrSpecialFile
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.RemoveAll(abs)
}
