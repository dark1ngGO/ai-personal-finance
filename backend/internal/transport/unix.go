package transport

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type Unix struct {
	*net.UnixListener
	path string
	node os.FileInfo
	lock *os.File
}

func owner(info os.FileInfo) uint32 { return info.Sys().(*syscall.Stat_t).Uid }

func Open(path string) (_ *Unix, result error) {
	dir := filepath.Dir(path)
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil || physical != dir {
		return nil, errors.New("socket directory must exist and have a physical path")
	}
	uid := uint32(os.Geteuid())
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || owner(info) != uid || info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("invalid socket directory ownership or permissions")
	}
	if dir == "/run/finance-proxy" &&
		(info.Mode().Perm() != 0750 || info.Mode()&os.ModeSetgid == 0 || info.Sys().(*syscall.Stat_t).Gid != 65531) {
		return nil, errors.New("invalid socket volume permissions")
	}
	for parent := filepath.Dir(dir); ; parent = filepath.Dir(parent) {
		info, err := os.Lstat(parent)
		if err != nil || !info.IsDir() || (owner(info) != 0 && owner(info) != uid) ||
			(info.Mode().Perm()&0022 != 0 && info.Mode()&os.ModeSticky == 0) {
			return nil, errors.New("unsafe socket directory ancestor")
		}
		if parent == "/" {
			break
		}
	}
	// Reject an unexpected object before creating the first lock file.
	if existing, err := os.Lstat(path); err == nil {
		if existing.Mode()&os.ModeType != os.ModeSocket || owner(existing) != uid {
			return nil, errors.New("unexpected object at socket path")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect socket: %w", err)
	}
	lockPath := path + ".lock"
	if existing, err := os.Lstat(lockPath); err == nil {
		if !validLock(existing, uid) {
			return nil, errors.New("invalid socket owner lock")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect socket owner lock: %w", err)
	}
	fd, err := syscall.Open(lockPath, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, fmt.Errorf("open socket owner lock: %w", err)
	}
	lock := os.NewFile(uintptr(fd), lockPath)
	s := &Unix{path: path, lock: lock}
	defer func() {
		if result != nil {
			result = errors.Join(result, s.Release())
		}
	}()
	locked, err := lock.Stat()
	if err != nil || !validLock(locked, uid) {
		return nil, errors.New("invalid socket owner lock")
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, fmt.Errorf("acquire socket owner lock: %w", err)
	}
	if !same(lockPath, locked) {
		return nil, errors.New("socket owner lock changed")
	}
	old, err := os.Lstat(path)
	switch {
	case err == nil:
		if old.Mode()&os.ModeType != os.ModeSocket || owner(old) != uid {
			return nil, errors.New("unexpected object at socket path")
		}
		conn, dialErr := net.DialTimeout("unix", path, 250*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return nil, errors.New("socket already serves connections")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) || !same(path, old) {
			return nil, errors.New("socket could not be confirmed stale")
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("remove stale socket: %w", err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("inspect socket: %w", err)
	}
	s.UnixListener, err = net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("bind Unix socket: %w", err)
	}
	s.SetUnlinkOnClose(false)
	s.node, err = os.Lstat(path)
	if err != nil || s.node.Mode()&os.ModeType != os.ModeSocket || owner(s.node) != uid {
		s.node = nil
		return nil, errors.New("invalid bound socket")
	}
	if dir == "/run/finance-proxy" && s.node.Sys().(*syscall.Stat_t).Gid != 65531 {
		return nil, errors.New("unexpected socket group")
	}
	if err := os.Chmod(path, 0660); err != nil {
		return nil, fmt.Errorf("set socket permissions: %w", err)
	}
	return s, nil
}

func validLock(info os.FileInfo, uid uint32) bool {
	return info.Mode().IsRegular() && info.Mode().Perm() == 0600 &&
		owner(info) == uid && info.Sys().(*syscall.Stat_t).Nlink == 1
}

func same(path string, expected os.FileInfo) bool {
	current, err := os.Lstat(path)
	return err == nil && os.SameFile(current, expected)
}

// Release runs after HTTP serving has stopped and keeps the lock through unlink.
func (s *Unix) Release() error {
	var closeErr, unlinkErr error
	if s.UnixListener != nil {
		closeErr = s.Close()
		if errors.Is(closeErr, net.ErrClosed) {
			closeErr = nil
		}
	}
	if s.node != nil {
		switch {
		case same(s.path, s.node):
			unlinkErr = os.Remove(s.path)
		default:
			unlinkErr = errors.New("socket changed before cleanup")
		}
	}
	return errors.Join(closeErr, unlinkErr, s.lock.Close())
}
