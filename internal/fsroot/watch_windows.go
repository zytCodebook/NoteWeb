package fsroot

import (
	"context"
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// WatchChanges treats every observation as a hint. An empty or overflowed
// notification schedules the same verified workspace scan as an ordinary event.
func (r Registration) WatchChanges(ctx context.Context, notify func()) error {
	if r.Network() || !r.Available() {
		return ErrUnavailable
	}
	name, err := windows.UTF16PtrFromString(`\\?\` + r.Path)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(handle), r.Path)
	defer file.Close()
	if id, err := identify(file); err != nil || id != r.Identity || checkRoot(file) != nil {
		return ErrUnavailable
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	var buffer [32 << 10]byte
	const events = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_ATTRIBUTES |
		windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_SECURITY
	for ctx.Err() == nil {
		if err := windows.ResetEvent(event); err != nil {
			return err
		}
		overlap := windows.Overlapped{HEvent: event}
		err := windows.ReadDirectoryChanges(handle, &buffer[0], uint32(len(buffer)), true, events, nil, &overlap, 0)
		if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
			if errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) {
				notify()
				continue
			}
			return err
		}
		for {
			if ctx.Err() != nil {
				_ = windows.CancelIoEx(handle, &overlap)
				var size uint32
				_ = windows.GetOverlappedResult(handle, &overlap, &size, true)
				return ctx.Err()
			}
			state, err := windows.WaitForSingleObject(event, 350)
			if err != nil {
				_ = windows.CancelIoEx(handle, &overlap)
				var size uint32
				_ = windows.GetOverlappedResult(handle, &overlap, &size, true)
				return err
			}
			if state == windows.WAIT_OBJECT_0 {
				break
			}
		}
		var size uint32
		if err := windows.GetOverlappedResult(handle, &overlap, &size, false); err != nil && !errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) {
			return err
		}
		notify()
	}
	return ctx.Err()
}
