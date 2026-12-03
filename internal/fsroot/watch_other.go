//go:build !windows && !linux

package fsroot

import "context"

func (Registration) WatchChanges(context.Context, func()) error { return ErrBoundary }
