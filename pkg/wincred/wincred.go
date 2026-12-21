// Package wincred keeps an SAP password in the Windows Credential Manager,
// encrypted to the Windows user (DPAPI) by Windows itself. One generic
// credential per system, user and client; nothing else is stored.
package wincred

import (
	"errors"
	"net/url"
	"strings"
)

var (
	// ErrNotFound means no password is saved for the target.
	ErrNotFound = errors.New("no password is saved for this system in the Windows Credential Manager: set it on the management page (/sap-connect:sap manage)")
	// ErrUnsupported means this build has no Credential Manager (not Windows).
	ErrUnsupported = errors.New("the Windows Credential Manager exists only on Windows")
)

// Supported reports whether this build can use the Credential Manager.
func Supported() bool { return supported }

// Target is the credential's name for one SAP system, client and user. The
// hub that writes it and the sca-m that reads it both derive it from the same
// three values, so they always agree.
func Target(sapURL, client, user string) string {
	u := strings.TrimRight(strings.TrimSpace(sapURL), "/")
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		u = strings.ToLower(p.Scheme + "://" + p.Host + p.Path)
	} else {
		u = strings.ToLower(u)
	}
	return "vsp:" + u + "|" + strings.TrimSpace(client) + "|" + strings.ToUpper(strings.TrimSpace(user))
}
