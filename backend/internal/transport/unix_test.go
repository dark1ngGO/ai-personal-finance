package transport

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestOwnerAndStaleSocket(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "finance-socket-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.sock")
	owner, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if owner != nil {
			_ = owner.Release()
		}
	}()
	if competitor, err := Open(path); err == nil {
		_ = competitor.Release()
		t.Fatal("second owner acquired the lock")
	}
	if err := owner.Release(); err != nil {
		t.Fatal(err)
	}
	owner = nil
	if _, err := os.Stat(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	owner, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
}

func TestUnexpectedSocketObject(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.sock")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if listener, err := Open(path); err == nil {
		_ = listener.Release()
		t.Fatal("opened over a regular file")
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "keep" {
		t.Fatalf("unexpected file state: %q, %v", content, err)
	}
}

func TestUnsafeDirectoryAndSymlinks(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.sock")
	for _, object := range []string{path, path + ".lock"} {
		if err := os.Symlink("missing", object); err != nil {
			t.Fatal(err)
		}
		if listener, err := Open(path); err == nil {
			_ = listener.Release()
			t.Fatalf("followed symlink at %s", object)
		}
		if target, err := os.Readlink(object); err != nil || target != "missing" {
			t.Fatalf("modified symlink at %s: %q, %v", object, target, err)
		}
		if err := os.Remove(object); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	if listener, err := Open(path); err == nil {
		_ = listener.Release()
		t.Fatal("accepted writable directory")
	}
	if _, err := os.Lstat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("unexpected lock state: %v", err)
	}
}

func TestLiveSocketWithoutLockIsPreserved(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "finance-live-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.sock")
	live, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Close() }()
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if listener, err := Open(path); err == nil {
		_ = listener.Release()
		t.Fatal("accepted a live socket without an owner lock")
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("changed live socket: %v", err)
	}
}
