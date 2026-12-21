package adt

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ErrSystemStopped means the ABAP system itself is down, so no logon was tried.
var ErrSystemStopped = errors.New("the SAP system is stopped: start it in the SAP BTP cockpit, then try again (no logon was attempted)")

// LazyPasswordReauth returns a Config.ReauthFunc for systems that log on at an
// identity provider (SAP cloud). Nothing happens until a request needs a
// session: then a live cached session is reused, and only without one is src
// asked, once per logon.
//
// After a logon that used the password and failed, it refuses to try again:
// repeating a wrong password locks the user at the identity provider.
//
// onRefused, when given, runs once the identity provider has refused the
// password: a cache of it is to be dropped.
func LazyPasswordReauth(sapURL, sapClient string, src CredentialSource, insecure, verbose bool, browserExec string, onRefused ...func()) func(context.Context) (map[string]string, error) {
	return lazyReauth(src, onRefused,
		func(ctx context.Context) error { return systemAnswers(ctx, sapURL, insecure) },
		func(ctx context.Context, p CredentialProvider) (map[string]string, error) {
			cookies, _, err := NewPasswordAuthProvider(ctx, sapURL, sapClient, p, insecure, verbose, browserExec)
			return cookies, err
		})
}

func lazyReauth(src CredentialSource, onRefused []func(), up func(context.Context) error, logon func(context.Context, CredentialProvider) (map[string]string, error)) func(context.Context) (map[string]string, error) {
	var (
		mu        sync.Mutex
		refused   error
		srcErr    error
		srcErrAt  time.Time
		user, pwd string
	)
	return func(ctx context.Context) (map[string]string, error) {
		mu.Lock()
		defer mu.Unlock()
		if refused != nil {
			return nil, refused
		}
		if srcErr != nil && time.Since(srcErrAt) < credentialRetryDelay {
			return nil, srcErr
		}
		srcErr = nil
		if err := up(ctx); err != nil {
			return nil, err
		}
		defer func() { user, pwd = "", "" }()
		cookies, err := logon(ctx, func(ctx context.Context) ([]byte, []byte, error) {
			if srcErr != nil {
				return nil, nil, srcErr
			}
			if pwd == "" {
				u, p, err := src(ctx)
				if err == nil && (u == "" || p == "") {
					err = errors.New("the password manager returned an empty user name or password")
				}
				if err != nil {
					srcErr, srcErrAt = err, time.Now()
					return nil, nil, err
				}
				user, pwd = u, p
			}
			return []byte(user), []byte(pwd), nil
		})
		switch {
		case err == nil:
			return cookies, nil
		case srcErr != nil:
			return nil, srcErr
		case pwd != "":
			refused = fmt.Errorf("the logon at the identity provider failed; not trying again, to avoid locking the user. Check the entry in the password manager (or a second factor), then reconnect the MCP server: %w", err)
			for _, f := range onRefused {
				if f != nil {
					f()
				}
			}
			return nil, refused
		}
		return nil, err
	}
}

// systemAnswers tells a stopped or unreachable system from one that merely
// wants a logon, before anyone is asked for a password.
func systemAnswers(ctx context.Context, sapURL string, insecure bool) error {
	if !strings.Contains(sapURL, "://") {
		sapURL = "https://" + sapURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(sapURL, "/")+"/sap/bc/adt/discovery", nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:             http.ProxyFromEnvironment,
			DisableKeepAlives: true,
			TLSClientConfig:   &tls.Config{InsecureSkipVerify: insecure}, //nolint:gosec // --insecure
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("the SAP system does not answer (no logon was attempted): %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 500 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if strings.Contains(string(body), "System is stopped") {
		return ErrSystemStopped
	}
	return fmt.Errorf("the SAP system answers HTTP %d (no logon was attempted)", resp.StatusCode)
}
