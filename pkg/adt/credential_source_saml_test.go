package adt

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func alwaysUp(context.Context) error { return nil }

func TestLazyReauthAsksOncePerLogon(t *testing.T) {
	asked := 0
	f := lazyReauth(func(context.Context) (string, string, error) { asked++; return "u", "p", nil }, nil, alwaysUp,
		func(ctx context.Context, p CredentialProvider) (map[string]string, error) {
			for range 2 { // HTTP flow, then the browser fallback
				if u, pw, err := p(ctx); err != nil || string(u) != "u" || string(pw) != "p" {
					t.Fatalf("got %q, %v", u, err)
				}
			}
			return map[string]string{"s": "1"}, nil
		})
	if c, err := f(context.Background()); err != nil || c["s"] != "1" || asked != 1 {
		t.Fatalf("%v, %v, asked %d", c, err, asked)
	}
}

func TestLazyReauthCachedSessionAsksNobody(t *testing.T) {
	f := lazyReauth(func(context.Context) (string, string, error) { t.Fatal("asked"); return "", "", nil }, nil, alwaysUp,
		func(context.Context, CredentialProvider) (map[string]string, error) {
			return map[string]string{"s": "1"}, nil
		})
	if _, err := f(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLazyReauthStopsAfterARejectedPassword(t *testing.T) {
	logons := 0
	f := lazyReauth(func(context.Context) (string, string, error) { return "u", "wrong-pw", nil }, nil, alwaysUp,
		func(ctx context.Context, p CredentialProvider) (map[string]string, error) {
			_, _, _ = p(ctx)
			logons++
			return nil, errors.New("rejected")
		})
	for range 3 {
		if _, err := f(context.Background()); err == nil || strings.Contains(err.Error(), "wrong-pw") {
			t.Fatalf("got %v", err)
		}
	}
	if logons != 1 {
		t.Fatalf("%d logons", logons)
	}
}

func TestLazyReauthDeniedPromptIsNotARejection(t *testing.T) {
	denied, asked := errors.New("denied"), 0
	f := lazyReauth(func(context.Context) (string, string, error) { asked++; return "", "", denied }, nil, alwaysUp,
		func(ctx context.Context, p CredentialProvider) (map[string]string, error) {
			_, _, err := p(ctx)
			_, _, _ = p(ctx)
			return nil, err
		})
	for range 2 {
		if _, err := f(context.Background()); !errors.Is(err, denied) {
			t.Fatalf("got %v", err)
		}
	}
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
}

func TestLazyPasswordReauthStoppedSystem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "<title>ABAP Environment - System is stopped</title>")
	}))
	defer srv.Close()
	src := func(context.Context) (string, string, error) { t.Error("asked for a password"); return "", "", nil }
	if _, err := LazyPasswordReauth(srv.URL, "100", src, false, false, "")(context.Background()); !errors.Is(err, ErrSystemStopped) {
		t.Fatalf("got %v", err)
	}
}

// The real SAML flow, with the password from the source.
func TestLazyPasswordReauthLogsOn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	idp := mockSAMLServer(t, "dev@example.com", "pw")
	defer idp.Close()
	asked := 0
	src := func(context.Context) (string, string, error) { asked++; return "dev@example.com", "pw", nil }
	cookies, err := LazyPasswordReauth(idp.URL, "001", src, false, false, "")(context.Background())
	if err != nil || cookies["MYSAPSSO2"] == "" || asked != 1 {
		t.Fatalf("%d cookies, %v, asked %d", len(cookies), err, asked)
	}
}

// A password the identity provider refused is dropped from any cache.
func TestLazyReauthTellsOfARefusal(t *testing.T) {
	told := 0
	f := lazyReauth(func(context.Context) (string, string, error) { return "u", "wrong-pw", nil },
		[]func(){func() { told++ }}, alwaysUp,
		func(ctx context.Context, p CredentialProvider) (map[string]string, error) {
			_, _, _ = p(ctx)
			return nil, errors.New("refused")
		})
	_, _ = f(context.Background())
	_, _ = f(context.Background())
	if told != 1 {
		t.Fatalf("told %d times, want 1", told)
	}
}
