package hub

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// pickFolderScript shows Windows' folder dialog in front of every window and
// prints the chosen folder, or nothing when the user cancels. The starting
// folder arrives in an environment variable, never in the script text.
const pickFolderScript = `
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$owner.ShowInTaskbar = $false
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = $env:VSP_PICK_TITLE
$d.ShowNewFolderButton = $true
if ($env:VSP_PICK_START -and (Test-Path -LiteralPath $env:VSP_PICK_START -PathType Container)) { $d.SelectedPath = $env:VSP_PICK_START }
if ($d.ShowDialog($owner) -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }
$owner.Dispose()
`

// pickFolderWait is how long the dialog may stay open.
const pickFolderWait = 10 * time.Minute

var pickFolderMu sync.Mutex

// errPickFolderBusy means a folder dialog is already open.
var errPickFolderBusy = errors.New("a folder dialog is already open: finish or cancel it first")

// pickFolder opens the folder dialog on this computer and returns the chosen
// folder, or "" when the user cancels. A browser page cannot learn a folder's
// full path, so the dialog is shown by the hub, which runs on the same
// computer as the page.
func pickFolder(ctx context.Context, start, title string) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("the folder dialog exists only on Windows: type the folder's full path")
	}
	if !pickFolderMu.TryLock() {
		return "", errPickFolderBusy
	}
	defer pickFolderMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, pickFolderWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass", "-Command", pickFolderScript)
	cmd.Env = append(os.Environ(), "VSP_PICK_START="+start, "VSP_PICK_TITLE="+title)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", errors.New("the folder dialog was open too long and was closed")
	}
	if err != nil {
		return "", errors.New("the folder dialog could not be shown: " + err.Error())
	}
	return strings.TrimSpace(string(out)), nil
}

// pickFolderRoute answers POST /api/pickfolder with {"dir": "..."}; an empty
// dir means the user cancelled. The request waits while the dialog is open.
func (u *UI) pickFolderRoute(api *http.ServeMux) {
	api.HandleFunc("POST /api/pickfolder", func(w http.ResponseWriter, r *http.Request) {
		title := strings.TrimSpace(r.URL.Query().Get("title"))
		if title == "" {
			title = "Project folder"
		}
		dir, err := pickFolder(r.Context(), strings.TrimSpace(r.URL.Query().Get("start")), title)
		answer(w)(map[string]string{"dir": dir}, err)
	})
}
