//go:build !windows

package fsroot

func (Registration) platformWritable() bool { return false }

func (r Registration) publishWorkspace(name string, before *Snapshot, _ []byte, _ string, _ func() error, asset *Identity, _ func(Identity) error) error {
	if asset == nil {
		if err := r.checkTarget(name, before); err != nil {
			return err
		}
	}
	return ErrDurability
}

func (Registration) GuardImage(string, string) (func(), error) { return nil, ErrDurability }
