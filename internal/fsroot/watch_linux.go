package fsroot

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func (r Registration) WatchChanges(ctx context.Context, notify func()) error {
	if r.Network() {
		return ErrUnavailable
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	const events = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_CLOSE_WRITE | unix.IN_ATTRIB | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF
	add := func() error {
		pending := []string{""}
		for len(pending) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			dir, err := r.open(name, true)
			if err != nil {
				return err
			}
			_, watchErr := unix.InotifyAddWatch(fd, fmt.Sprintf("/proc/self/fd/%d", dir.Fd()), events)
			dir.Close()
			if watchErr != nil {
				return watchErr
			}
			entries, err := r.Tree(name)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if entry.Kind == "directory" {
					pending = append(pending, entry.Path)
				}
			}
		}
		return nil
	}
	if err := add(); err != nil {
		return err
	}
	var buffer [32 << 10]byte
	for ctx.Err() == nil {
		ready, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 350)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if ready == 0 {
			continue
		}
		if _, err := unix.Read(fd, buffer[:]); errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		} else if err != nil {
			return err
		}
		// A buffer containing IN_Q_OVERFLOW is also a hint. Refresh directory
		// subscriptions so newly created or moved directories are covered.
		notify()
		if err := add(); err != nil {
			return err
		}
	}
	return ctx.Err()
}
