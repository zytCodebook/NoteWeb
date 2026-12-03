//go:build !windows && !linux

package fsroot

func (Registration) platformNetwork() bool { return false }
