package mountfs_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"dgxodrive/internal/mountfs"
)

func setupMount(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "mount")
	outside = filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(root, "a.txt"):        "alpha",
		filepath.Join(root, "sub", "b.txt"): "beta",
		filepath.Join(outside, "secret"):    "outside",
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "secret"),
		filepath.Join(root, "outlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linkdir")); err != nil {
		t.Fatal(err)
	}
	return root, outside
}

func TestMountReadWrite(t *testing.T) {
	root, _ := setupMount(t)
	fsys, err := mountfs.New(root, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fsys.List("")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]mountfs.Entry{}
	for _, e := range entries {
		names[e.Name] = e
	}
	if !names["sub"].IsDir || names["a.txt"].Size != 5 || !names["outlink"].IsSymlink {
		t.Fatalf("unexpected listing: %+v", entries)
	}
	file, entry, err := fsys.Open("sub/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(file)
	file.Close()
	if err != nil || string(body) != "beta" || entry.Path != "sub/b.txt" {
		t.Fatalf("open = %q entry=%+v err=%v", body, entry, err)
	}
	if st, err := fsys.Stat("a.txt"); err != nil || st.Size != 5 {
		t.Fatalf("stat = %+v err=%v", st, err)
	}

	if n, err := fsys.Create("sub/c.txt", strings.NewReader("gamma")); err != nil || n != 5 {
		t.Fatalf("create = %d err=%v", n, err)
	}
	if _, err := fsys.Create("sub/c.txt", strings.NewReader("x")); !errors.Is(err, mountfs.ErrExist) {
		t.Fatalf("create existing err = %v, want ErrExist", err)
	}
	if _, err := fsys.Replace("sub/c.txt", strings.NewReader("delta!")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "sub", "c.txt")); string(got) != "delta!" {
		t.Fatalf("replaced content = %q", got)
	}

	if leftovers, _ := filepath.Glob(filepath.Join(root, "sub", ".dgxo-upload-*")); len(leftovers) > 0 {
		t.Fatalf("temp files left: %v", leftovers)
	}

	if err := fsys.Mkdir("baru"); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Mkdir("baru"); !errors.Is(err, mountfs.ErrExist) {
		t.Fatalf("mkdir existing err = %v", err)
	}
	if err := fsys.Rename("baru", "sub/pindah"); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Rename("a.txt", "sub/b.txt"); !errors.Is(err, mountfs.ErrExist) {
		t.Fatalf("rename onto existing err = %v, want ErrExist", err)
	}
	if err := fsys.Delete("sub/c.txt"); err != nil {
		t.Fatal(err)
	}
	if err := fsys.DeleteRecursive("sub"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "sub")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sub still exists: %v", err)
	}
}

func TestMountTraversalAndSymlinks(t *testing.T) {
	root, outside := setupMount(t)
	fsys, err := mountfs.New(root, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"../outside/secret", "..", "sub/../../outside/secret",
		"/etc/passwd", "a.txt/../sub", "./a.txt", "sub//b.txt", "sub/",
	} {
		if _, _, err := fsys.Open(rel); err == nil {
			t.Errorf("Open(%q) succeeded, want rejection", rel)
		}
	}

	if _, _, err := fsys.Open("outlink"); !errors.Is(err, mountfs.ErrSymlink) {
		t.Errorf("Open(outlink) err = %v, want ErrSymlink", err)
	}
	if _, _, err := fsys.Open("linkdir/secret"); !errors.Is(err, mountfs.ErrSymlink) {
		t.Errorf("Open(linkdir/secret) err = %v, want ErrSymlink", err)
	}
	if _, err := fsys.List("linkdir"); !errors.Is(err, mountfs.ErrSymlink) {
		t.Errorf("List(linkdir) err = %v, want ErrSymlink", err)
	}
	if _, err := fsys.Create("linkdir/evil", strings.NewReader("x")); !errors.Is(err, mountfs.ErrSymlink) {
		t.Errorf("Create through symlink err = %v, want ErrSymlink", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "evil")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("write escaped the mount root")
	}
	if _, err := fsys.Replace("outlink", strings.NewReader("x")); !errors.Is(err, mountfs.ErrSymlink) {
		t.Errorf("Replace(outlink) err = %v, want ErrSymlink", err)
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "secret")); string(got) != "outside" {
		t.Fatalf("outside file modified: %q", got)
	}

	if err := os.MkdirAll(filepath.Join(root, "tree"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tree", "keep.txt"),
		[]byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "tree", "escape")); err != nil {
		t.Fatal(err)
	}
	if err := fsys.DeleteRecursive("tree"); !errors.Is(err, mountfs.ErrSymlink) {
		t.Fatalf("DeleteRecursive with symlink err = %v, want ErrSymlink", err)
	}
	if _, err := os.Stat(filepath.Join(root, "tree", "keep.txt")); err != nil {
		t.Fatalf("file deleted despite refusal: %v", err)
	}
}

func TestMountForbiddenRootsAndReadOnly(t *testing.T) {
	root, outside := setupMount(t)
	if _, err := mountfs.New("/", false, nil); !errors.Is(err, mountfs.ErrForbiddenRoot) {
		t.Errorf("root / err = %v", err)
	}
	if _, err := mountfs.New("/proc", false, nil); !errors.Is(err, mountfs.ErrForbiddenRoot) {
		t.Errorf("root /proc err = %v", err)
	}

	if _, err := mountfs.New(root, false,
		[]string{filepath.Join(root, "sub")}); !errors.Is(err, mountfs.ErrForbiddenRoot) {
		t.Errorf("forbidden inside root err = %v", err)
	}
	if _, err := mountfs.New(root, false,
		[]string{filepath.Dir(root)}); !errors.Is(err, mountfs.ErrForbiddenRoot) {
		t.Errorf("root inside forbidden err = %v", err)
	}

	if _, err := mountfs.New(root, false, []string{outside}); err != nil {
		t.Errorf("sibling forbidden rejected: %v", err)
	}

	link := filepath.Join(filepath.Dir(root), "rootlink")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	fsys, err := mountfs.New(link, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fsys.Root() != root {
		t.Fatalf("canonical root = %q, want %q", fsys.Root(), root)
	}

	if _, _, err := fsys.Open("a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := fsys.Create("x.txt", strings.NewReader("x")); !errors.Is(err, mountfs.ErrReadOnly) {
		t.Errorf("readonly create err = %v", err)
	}
	if err := fsys.Mkdir("x"); !errors.Is(err, mountfs.ErrReadOnly) {
		t.Errorf("readonly mkdir err = %v", err)
	}
	if err := fsys.Rename("a.txt", "z.txt"); !errors.Is(err, mountfs.ErrReadOnly) {
		t.Errorf("readonly rename err = %v", err)
	}
	if err := fsys.Delete("a.txt"); !errors.Is(err, mountfs.ErrReadOnly) {
		t.Errorf("readonly delete err = %v", err)
	}

	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fsys.Open("pipe"); !errors.Is(err, mountfs.ErrSpecialFile) {
		t.Errorf("open fifo err = %v, want ErrSpecialFile", err)
	}
	if _, err := fsys.Stat("pipe"); !errors.Is(err, mountfs.ErrSpecialFile) {
		t.Errorf("stat fifo err = %v, want ErrSpecialFile", err)
	}
}
