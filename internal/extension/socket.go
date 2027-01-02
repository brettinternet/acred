//go:build darwin || linux

package extension

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// pathLimit is the longest socket path macOS takes; Linux takes a few more.
const pathLimit = 103

// lockTimeout is how long a host waits for the name of one that is ending, as
// when the extension connects again after a refusal.
const lockTimeout = 300 * time.Millisecond

// SocketDir is where the sockets of one user's instances are. It depends on HOME
// alone, which is all a browser can be counted on to pass the host it starts.
func SocketDir() (string, error) {
	home := os.Getenv("HOME")
	if !filepath.IsAbs(home) {
		return "", errors.New("HOME is not an absolute path")
	}
	return filepath.Join(home, ".acred", "run"), nil
}

func socketPath(dir, name string) (string, error) {
	if err := CheckName(name); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name+".sock")
	if len(path) > pathLimit {
		return "", fmt.Errorf("the socket path %s is longer than %d bytes; use a shorter instance name", path, pathLimit)
	}
	return path, nil
}

// checkDir requires dir to be a directory that only uid can enter, in one that
// only uid can change. A missing dir is fs.ErrNotExist.
func checkDir(dir string, uid int) error {
	check := func(path string, info fs.FileInfo, forbidden fs.FileMode) error {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !info.IsDir() || !ok || int(stat.Uid) != uid || info.Mode().Perm()&forbidden != 0 {
			return fmt.Errorf("%s is not a directory of your own with mode %04o or less", path, 0o777&^forbidden)
		}
		return nil
	}
	// Lstat: a link here could have been put to lead elsewhere.
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := check(dir, info, 0o077); err != nil {
		return err
	}
	parent := filepath.Dir(dir)
	info, err = os.Stat(parent)
	if err != nil {
		return err
	}
	return check(parent, info, 0o022)
}

// tryLock holds an exclusive lock on the file at path until it is closed. With
// another holder it fails with EWOULDBLOCK.
func tryLock(path string) (*os.File, error) {
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return lock, nil
}

// HoldQuestion makes its caller the only one of this user's acreds asking the
// person a question, until release. No instance has a name that starts with a
// dot. It does not wait: with a question open it is ErrQuestionOpen.
func HoldQuestion() (release func(), err error) {
	dir, err := SocketDir()
	if err != nil {
		return nil, err
	}
	// A computer with no extension has no directory yet.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock, err := tryLock(filepath.Join(dir, ".question.lock"))
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, ErrQuestionOpen
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = lock.Close() }, nil
}

// listen listens on the socket of an instance. The lock file, held as long as
// the listener and never removed, is what makes a name one instance's: whoever
// holds it knows that a socket there is left over.
func listen(dir, name string, uid int) (net.Listener, func(), error) {
	path, err := socketPath(dir, name)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	if err := checkDir(dir, uid); err != nil {
		return nil, nil, err
	}
	lock, err := tryLock(filepath.Join(dir, name+".lock"))
	for end := time.Now().Add(lockTimeout); errors.Is(err, syscall.EWOULDBLOCK) && time.Now().Before(end); {
		time.Sleep(lockTimeout / 30)
		lock, err = tryLock(filepath.Join(dir, name+".lock"))
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		err = errNameInUse
	}
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (net.Listener, func(), error) {
		_ = lock.Close()
		return nil, nil, err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode().Type() == fs.ModeSocket {
		if err := os.Remove(path); err != nil {
			return fail(err)
		}
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return fail(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = listener.Close()
		return fail(err)
	}
	// Closing the listener removes the socket, which has to come before the lock
	// is given up.
	return listener, func() {
		_ = listener.Close()
		_ = lock.Close()
	}, nil
}

// Instances returns the names that have a socket, live or left over.
func Instances() ([]string, error) {
	dir, err := SocketDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".sock"); ok && CheckName(name) == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// checkPeer requires the process at the other end of conn to be uid's.
func checkPeer(conn net.Conn, uid int) error {
	unix, ok := conn.(*net.UnixConn)
	if !ok {
		return errors.New("not a Unix socket")
	}
	raw, err := unix.SyscallConn()
	if err != nil {
		return err
	}
	peer, peerErr := -1, error(nil)
	if err := raw.Control(func(fd uintptr) { peer, peerErr = peerUID(int(fd)) }); err != nil {
		return err
	}
	if peerErr != nil {
		return peerErr
	}
	if peer != uid {
		return errors.New("the other end of the socket is another user's")
	}
	return nil
}
