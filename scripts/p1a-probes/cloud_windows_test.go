//go:build p1aprobes

package probes

import (
	"encoding/binary"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func residentPlaceholderBytes(t *testing.T, path string) uint64 {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	require(t, err)
	handle, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	require(t, err)
	defer windows.CloseHandle(handle)
	var info [512]byte
	var size uint32
	query := windows.NewLazySystemDLL("cldapi.dll").NewProc("CfGetPlaceholderInfo")
	require(t, query.Find())
	const standardInfo = 1
	result, _, _ := query.Call(uintptr(handle), standardInfo, uintptr(unsafe.Pointer(&info[0])), uintptr(len(info)), uintptr(unsafe.Pointer(&size)))
	if int32(result) < 0 || size < 8 {
		t.Fatalf("CfGetPlaceholderInfo failed: HRESULT %#08x, %d bytes returned", uint32(result), size)
	}
	return binary.LittleEndian.Uint64(info[:8])
}

type syncRegistration struct {
	size               uint32
	name, version      *uint16
	rootIdentity       *byte
	rootIdentityLength uint32
	fileIdentity       *byte
	fileIdentityLength uint32
	providerID         windows.GUID
}

type syncPolicies struct {
	size, hydration, population, inSync, hardLink, placeholderManagement uint32
}

type placeholder struct {
	name                      *uint16
	times                     [4]int64
	attributes                uint32
	size                      int64
	fileIdentity              *byte
	fileIdentityLength, flags uint32
	result                    uint32
	usn                       int64
}

// The Cloud Files API creates a real reparse point on a disposable local NTFS
// directory. No sync provider is connected and no data source is configured.
func makeCloudPlaceholder(t *testing.T, syncRoot, dir, name string) {
	t.Helper()
	api := windows.NewLazySystemDLL("cldapi.dll")
	register := api.NewProc("CfRegisterSyncRoot")
	unregister := api.NewProc("CfUnregisterSyncRoot")
	create := api.NewProc("CfCreatePlaceholders")
	require(t, register.Find())
	require(t, unregister.Find())
	require(t, create.Find())
	path, err := windows.UTF16PtrFromString(syncRoot)
	require(t, err)
	provider, err := windows.UTF16PtrFromString("DevKnowledge P1-A disposable probe")
	require(t, err)
	version, err := windows.UTF16PtrFromString("1")
	require(t, err)
	registration := syncRegistration{name: provider, version: version}
	registration.size = uint32(unsafe.Sizeof(registration))
	// Partial hydration, complete directory population.
	policies := syncPolicies{population: 2}
	policies.size = uint32(unsafe.Sizeof(policies))
	result, _, _ := register.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&registration)), uintptr(unsafe.Pointer(&policies)), 0)
	if int32(result) < 0 {
		t.Fatalf("CfRegisterSyncRoot failed: HRESULT %#08x", uint32(result))
	}
	t.Cleanup(func() {
		result, _, _ := unregister.Call(uintptr(unsafe.Pointer(path)))
		if int32(result) < 0 {
			t.Errorf("CfUnregisterSyncRoot failed: HRESULT %#08x", uint32(result))
		}
	})
	filename, err := windows.UTF16PtrFromString(name)
	require(t, err)
	directory, err := windows.UTF16PtrFromString(dir)
	require(t, err)
	identity := byte(1)
	file := placeholder{name: filename, attributes: windows.FILE_ATTRIBUTE_NORMAL, size: 4096, fileIdentity: &identity, fileIdentityLength: 1}
	var created uint32
	result, _, _ = create.Call(uintptr(unsafe.Pointer(directory)), uintptr(unsafe.Pointer(&file)), 1, 0, uintptr(unsafe.Pointer(&created)))
	if int32(result) < 0 || int32(file.result) < 0 || created != 1 {
		t.Fatalf("CfCreatePlaceholders failed: HRESULT %#08x, entry result %#08x, processed %d", uint32(result), file.result, created)
	}
}
