//go:build windows

package wincred

import (
	"errors"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const supported = true

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2 // this user on this machine; not carried to other machines
	maxBlob                 = 5 * 512
)

// credential is CREDENTIALW.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

var (
	advapi32       = windows.NewLazySystemDLL("advapi32.dll")
	procCredRead   = advapi32.NewProc("CredReadW")
	procCredWrite  = advapi32.NewProc("CredWriteW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
	procCredFree   = advapi32.NewProc("CredFree")
)

func notFound(err error) bool { return errors.Is(err, windows.ERROR_NOT_FOUND) }

// Read returns the user and password saved under target.
func Read(target string) (string, string, error) {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return "", "", err
	}
	var c *credential
	r, _, e := procCredRead.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&c)))
	if r == 0 {
		if notFound(e) {
			return "", "", ErrNotFound
		}
		return "", "", e
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(c)))
	user := windows.UTF16PtrToString(c.UserName)
	n := int(c.CredentialBlobSize)
	if n == 0 || c.CredentialBlob == nil {
		return user, "", ErrNotFound
	}
	blob := unsafe.Slice(c.CredentialBlob, n)
	u := make([]uint16, n/2)
	for i := range u {
		u[i] = uint16(blob[2*i]) | uint16(blob[2*i+1])<<8
	}
	pass := string(utf16.Decode(u))
	for i := range u {
		u[i] = 0
	}
	return user, pass, nil
}

// Write saves user and password under target, replacing what was there.
func Write(target, user, password string) error {
	if password == "" {
		return errors.New("the password is empty")
	}
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	un, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return err
	}
	cm, _ := windows.UTF16PtrFromString("SAP logon kept by vsp (sap-connect)")
	u := utf16.Encode([]rune(password))
	blob := make([]byte, 2*len(u))
	for i, v := range u {
		blob[2*i], blob[2*i+1] = byte(v), byte(v>>8)
	}
	defer func() {
		for i := range blob {
			blob[i] = 0
		}
	}()
	if len(blob) > maxBlob {
		return errors.New("the password is too long for the Windows Credential Manager")
	}
	c := credential{
		Type:               credTypeGeneric,
		TargetName:         t,
		Comment:            cm,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocalMachine,
		UserName:           un,
	}
	if r, _, e := procCredWrite.Call(uintptr(unsafe.Pointer(&c)), 0); r == 0 {
		return e
	}
	return nil
}

// Delete removes target; a missing one is not an error.
func Delete(target string) error {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	if r, _, e := procCredDelete.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0); r == 0 && !notFound(e) {
		return e
	}
	return nil
}

// Exists reports whether target is saved. Nothing is decrypted for the caller.
func Exists(target string) bool {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return false
	}
	var c *credential
	r, _, _ := procCredRead.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&c)))
	if r == 0 {
		return false
	}
	procCredFree.Call(uintptr(unsafe.Pointer(c)))
	return true
}
