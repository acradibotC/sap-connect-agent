package hub

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestPickFolderOneDialogAtATime(t *testing.T) {
	if runtime.GOOS != "windows" {
		if _, err := pickFolder(t.Context(), "", "x"); err == nil || !strings.Contains(err.Error(), "only on Windows") {
			t.Fatalf("off Windows the dialog must be refused, got %v", err)
		}
		return
	}
	pickFolderMu.Lock()
	defer pickFolderMu.Unlock()
	if _, err := pickFolder(t.Context(), "", "x"); err != errPickFolderBusy {
		t.Fatalf("a second dialog must be refused while one is open, got %v", err)
	}
}

func TestPickFolderNeedsTheKey(t *testing.T) {
	u := &UI{}
	srv := httptest.NewServer(u.handler("127.0.0.1:0", "secret-key"))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/pickfolder", nil)
	req.Host = "127.0.0.1:0"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("the folder dialog must not open without the page's key")
	}
}
