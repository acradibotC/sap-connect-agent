package adt

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func sourceClient(t *testing.T, h http.HandlerFunc, src CredentialSource) (*http.Client, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewConfig(srv.URL, "TESTUSER", "", WithCredentialSource(src)).NewHTTPClient(), srv.URL
}

func TestCredentialSourceAsksOnceAndLazily(t *testing.T) {
	var asked atomic.Int32
	c, url := sourceClient(t, func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "TESTUSER" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}, func(context.Context) (string, string, error) { asked.Add(1); return "TESTUSER", "pw", nil })
	if asked.Load() != 0 {
		t.Fatal("asked before any request")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := c.Get(url)
			if err != nil || resp.StatusCode != 200 {
				t.Errorf("got %v, %v", resp, err)
				return
			}
			resp.Body.Close()
		}()
	}
	wg.Wait()
	if asked.Load() != 1 {
		t.Fatalf("asked %d times", asked.Load())
	}
}

func TestCredentialSourceSendsAWrongPasswordOnce(t *testing.T) {
	var logons atomic.Int32
	c, url := sourceClient(t, func(w http.ResponseWriter, r *http.Request) {
		logons.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}, func(context.Context) (string, string, error) { return "TESTUSER", "wrong", nil })
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := c.Get(url)
			if err == nil {
				resp.Body.Close()
			} else if !errors.Is(err, ErrLogonRefused) {
				t.Errorf("got %v", err)
			}
		}()
	}
	wg.Wait()
	if logons.Load() != 1 {
		t.Fatalf("SAP saw %d logons", logons.Load())
	}
}

// The whole ADT client retries a 401 of its own accord; SAP must still see one.
func TestCredentialSourceWrongPasswordThroughClient(t *testing.T) {
	var logons atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logons.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "TESTUSER", "", WithCredentialSource(func(context.Context) (string, string, error) { return "TESTUSER", "wrong-pw", nil }))
	for range 3 {
		_, err := c.SearchObject(context.Background(), "ZCL_*", 1)
		if err == nil || strings.Contains(err.Error(), "wrong-pw") {
			t.Fatalf("got %v", err)
		}
	}
	if logons.Load() != 1 {
		t.Fatalf("SAP saw %d logons", logons.Load())
	}
}

// Two clients on one gate — the server's and its debug session's — ask the
// password manager once between them.
func TestCredentialGateSharesOneLogon(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "TESTUSER" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	gate := NewCredentialGate(func(context.Context) (string, string, error) { asked.Add(1); return "TESTUSER", "pw", nil })
	for range 2 {
		c := NewConfig(srv.URL, "TESTUSER", "", WithCredentialGate(gate)).NewHTTPClient()
		resp, err := c.Get(srv.URL)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("got %v, %v", resp, err)
		}
		resp.Body.Close()
	}
	if asked.Load() != 1 {
		t.Fatalf("asked %d times", asked.Load())
	}
}

// A refusal seen by one client stops the other before it reaches SAP.
func TestCredentialGateRefusalStopsEveryClient(t *testing.T) {
	var logons atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logons.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	gate := NewCredentialGate(func(context.Context) (string, string, error) { return "TESTUSER", "wrong", nil })
	first := NewConfig(srv.URL, "TESTUSER", "", WithCredentialGate(gate)).NewHTTPClient()
	resp, err := first.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	second := NewConfig(srv.URL, "TESTUSER", "", WithCredentialGate(gate)).NewHTTPClient()
	if _, err := second.Get(srv.URL); !errors.Is(err, ErrLogonRefused) {
		t.Fatalf("second client: got %v", err)
	}
	if logons.Load() != 1 {
		t.Fatalf("SAP saw %d logons", logons.Load())
	}
}

func TestCredentialSourceFailureSendsNothing(t *testing.T) {
	var hits, asked atomic.Int32
	denied := errors.New("denied")
	c, url := sourceClient(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) },
		func(context.Context) (string, string, error) { asked.Add(1); return "", "", denied })
	for range 2 {
		if _, err := c.Get(url); !errors.Is(err, denied) {
			t.Fatalf("got %v", err)
		}
	}
	if hits.Load() != 0 || asked.Load() != 1 {
		t.Fatalf("hits %d, asked %d", hits.Load(), asked.Load())
	}
}

func TestCredentialSourceStaysOnTheSAPHost(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
	}))
	defer other.Close()
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	c, url := sourceClient(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere, http.StatusFound) },
		func(context.Context) (string, string, error) { return "TESTUSER", "pw", nil })
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if leaked.Load() {
		t.Fatal("the password left the SAP host")
	}
}

// SAP refusing the logon tells whoever cached it, once.
func TestCredentialGateTellsOfARefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	var told atomic.Int32
	gate := NewCredentialGate(func(context.Context) (string, string, error) { return "TESTUSER", "cached-pw", nil })
	gate.OnRefused = func() { told.Add(1) }
	c := NewConfig(srv.URL, "TESTUSER", "", WithCredentialGate(gate)).NewHTTPClient()
	for range 3 {
		if resp, err := c.Get(srv.URL); err == nil {
			resp.Body.Close()
		}
	}
	if told.Load() != 1 {
		t.Fatalf("told %d times, want 1", told.Load())
	}
}
