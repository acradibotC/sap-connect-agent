package hub

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/acradibotC/sap-connect-agent/internal/credcache"
	"github.com/acradibotC/sap-connect-agent/pkg/keepassxc"
	"github.com/acradibotC/sap-connect-agent/pkg/wincred"
)

//go:embed ui.html
var uiPage []byte

// ui5Page is the same page built with OpenUI5, loaded from the public CDN
// sdk.openui5.org; when that cannot be reached it links to uiPage at /classic.
//
//go:embed ui5.html
var ui5Page []byte

const ui5CDN = "https://sdk.openui5.org"

// DefaultUIPort is tried first, so the address stays the same across sessions.
const DefaultUIPort = 47821

// UI is the local page for managing connections. Only one runs per user: a
// hub that finds another one answering hands out its address.
type UI struct {
	Pool *Pool

	mu   sync.Mutex
	addr string
	key  string
}

type uiFile struct {
	Port int    `json:"port"`
	Key  string `json:"key"`
	PID  int    `json:"pid"`
}

func uiFilePath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "hub-ui.json"), nil
}

// Ensure returns the page's address, starting the page if no hub serves it.
func (u *UI) Ensure() (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.addr != "" {
		return u.url(u.addr, u.key), nil
	}
	if p, err := uiFilePath(); err == nil {
		var f uiFile
		if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &f) == nil && f.Port > 0 {
			addr := "127.0.0.1:" + strconv.Itoa(f.Port)
			if alive(addr, f.Key, u.build()) {
				return u.url(addr, f.Key), nil
			}
		}
	}
	key, err := randomKey()
	if err != nil {
		return "", err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", DefaultUIPort))
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return "", err
		}
	}
	addr := ln.Addr().String()
	srv := &http.Server{Handler: u.handler(addr, key), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	u.addr, u.key = addr, key
	if p, err := uiFilePath(); err == nil {
		port := ln.Addr().(*net.TCPAddr).Port
		_ = writeFileAtomic(p, uiFile{Port: port, Key: key, PID: os.Getpid()})
	}
	return u.url(addr, key), nil
}

func (u *UI) url(addr, key string) string { return "http://" + addr + "/#k=" + key }

func (u *UI) build() string {
	if u.Pool == nil {
		return ""
	}
	return u.Pool.Build
}

// alive reports whether a page of the same build answers at addr. A page of
// another build belongs to an older hub still running in some session; a
// newer hub serves its own page rather than send the user to the old one.
func alive(addr, key, build string) bool {
	c := http.Client{Timeout: 2 * time.Second}
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/api/ping", nil)
	req.Header.Set("X-Hub-Key", key)
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var p struct {
		Build string `json:"build"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&p) == nil && p.Build == build
}

func randomKey() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (u *UI) handler(addr, key string) http.Handler {
	_, port, _ := net.SplitHostPort(addr)
	hosts := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /classic5", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline' "+ui5CDN+"; style-src 'unsafe-inline' "+ui5CDN+"; font-src "+ui5CDN+" data:; img-src 'self' data: "+ui5CDN+"; connect-src 'self' "+ui5CDN+"; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = w.Write(ui5Page)
	})
	mux.HandleFunc("GET /classic", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = w.Write(uiPage)
	})
	webRoutes(mux)
	api := http.NewServeMux()
	api.HandleFunc("GET /api/ping", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "build": u.build()})
	})
	api.HandleFunc("GET /api/state", u.state)
	api.HandleFunc("POST /api/system", u.saveSystem)
	api.HandleFunc("DELETE /api/system", u.deleteSystem)
	api.HandleFunc("POST /api/test", u.test)
	api.HandleFunc("GET /api/packages", u.packages)
	api.HandleFunc("POST /api/toggle", u.toggle)
	api.HandleFunc("POST /api/credcache/forget", u.forgetCredential)
	api.HandleFunc("POST /api/wincred", u.setWinCred)
	api.HandleFunc("DELETE /api/wincred", u.deleteWinCred)
	api.HandleFunc("GET /api/import", u.listImport)
	api.HandleFunc("POST /api/import", u.doImport)
	api.HandleFunc("GET /api/settings", u.settings)
	api.HandleFunc("POST /api/settings", u.settings)
	u.projectRoutes(api)
	u.pickFolderRoute(api)
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !hosts[strings.TrimPrefix(o, "http://")] {
			http.Error(w, "wrong origin", http.StatusForbidden)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Hub-Key")), []byte(key)) != 1 {
			http.Error(w, "missing or wrong key: open the address sap_manage gave", http.StatusUnauthorized)
			return
		}
		limit := int64(1 << 20)
		if r.URL.Path == "/api/project/upload" || r.URL.Path == "/api/project/template" && r.Method == http.MethodPost {
			limit = maxUpload
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		api.ServeHTTP(w, r)
	}))
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(noNulls(v))
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (u *UI) state(w http.ResponseWriter, _ *http.Request) {
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	path, _ := RegistryPath()
	_, perr := keepassxc.Load()
	writeJSON(w, map[string]any{"registry": path, "systems": reg.Systems, "status": LoadStatus(), "keepassxcPaired": perr == nil,
		"credcache": credCacheState(reg.Systems), "credcacheSupported": credcache.Supported(),
		"wincred": winCredState(reg.Systems), "wincredSupported": wincred.Supported()})
}

// winCredState says, per system that logs on through the Windows Credential
// Manager, whether a password is saved. Nothing is read out.
func winCredState(systems []System) map[string]bool {
	out := map[string]bool{}
	for _, s := range systems {
		if s.Auth == AuthWinCred && s.URL != "" {
			out[s.ID] = wincred.Exists(s.WinCredTarget())
		}
	}
	return out
}

// dropWinCred removes the password a system kept in the Credential Manager.
func dropWinCred(s System) {
	if s.Auth == AuthWinCred && s.URL != "" && s.User != "" {
		_ = wincred.Delete(s.WinCredTarget())
	}
}

// setWinCred saves the password typed on this page in the Windows Credential
// Manager, under the system, client and user. It travels only from the page
// to this local process and to Windows; it is never written to the registry,
// logged or answered back.
func (u *UI) setWinCred(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Password == "" {
		fail(w, http.StatusBadRequest, errors.New("the password is empty"))
		return
	}
	defer func() { body.Password = "" }()
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s, ok := reg.Find(r.URL.Query().Get("id"))
	if !ok {
		fail(w, http.StatusNotFound, errNoSystem)
		return
	}
	if s.Auth != AuthWinCred || s.URL == "" || s.User == "" {
		fail(w, http.StatusBadRequest, errors.New("this system does not log on through the Windows Credential Manager, or has no URL or user"))
		return
	}
	if err := wincred.Write(s.WinCredTarget(), s.User, body.Password); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (u *UI) deleteWinCred(w http.ResponseWriter, r *http.Request) {
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s, ok := reg.Find(r.URL.Query().Get("id"))
	if !ok {
		fail(w, http.StatusNotFound, errNoSystem)
		return
	}
	dropWinCred(*s)
	writeJSON(w, map[string]bool{"ok": true})
}

// credCacheState says, per system, until when its KeePassXC logon is kept.
// Only the expiry is read; nothing is decrypted.
func credCacheState(systems []System) map[string]string {
	out := map[string]string{}
	for _, s := range systems {
		if s.Auth != AuthKeePassXC || s.CredentialCacheHours <= 0 {
			continue
		}
		if c, err := s.CredentialCache(); err == nil {
			if until, ok := c.Until(); ok {
				out[s.ID] = until.Format(time.RFC3339)
			}
		}
	}
	return out
}

// forgetLogon drops the KeePassXC logon a system's sca-m may have kept.
func forgetLogon(s System) {
	if s.Auth != AuthKeePassXC {
		return
	}
	if c, err := s.CredentialCache(); err == nil {
		_ = c.Forget()
	}
}

func (u *UI) forgetCredential(w http.ResponseWriter, r *http.Request) {
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s, ok := reg.Find(r.URL.Query().Get("id"))
	if !ok {
		fail(w, http.StatusNotFound, errNoSystem)
		return
	}
	forgetLogon(*s)
	writeJSON(w, map[string]bool{"ok": true})
}

func (u *UI) saveSystem(w http.ResponseWriter, r *http.Request) {
	var s System
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	prev := strings.ToLower(r.URL.Query().Get("prev"))
	next := Registry{Systems: make([]System, 0, len(reg.Systems)+1)}
	replaced := false
	var before *System
	for _, old := range reg.Systems {
		if prev != "" && old.ID == prev {
			next.Systems = append(next.Systems, s)
			replaced = true
			o := old
			before = &o
			continue
		}
		next.Systems = append(next.Systems, old)
	}
	if !replaced {
		next.Systems = append(next.Systems, s)
	}
	if err := Save(&next); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	// A kept logon the edit no longer wants is dropped: the cache switched
	// off, or another logon (system, client, user, entry) in its place.
	if before != nil {
		saved, _ := Load()
		var now *System
		if saved != nil {
			now, _ = saved.Find(s.ID)
		}
		if now == nil || now.CredentialCacheHours <= 0 || now.Auth != AuthKeePassXC ||
			now.URL != before.URL || now.Client != before.Client || now.User != before.User || now.KeePassXCURL != before.KeePassXCURL {
			forgetLogon(*before)
		}
		// A saved password stays only while it still names the same logon.
		if before.Auth == AuthWinCred && (now == nil || now.Auth != AuthWinCred || now.WinCredTarget() != before.WinCredTarget()) {
			dropWinCred(*before)
		}
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (u *UI) deleteSystem(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(r.URL.Query().Get("id"))
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	next := Registry{}
	for _, s := range reg.Systems {
		if s.ID != id {
			next.Systems = append(next.Systems, s)
		} else {
			forgetLogon(s)
			dropWinCred(s)
		}
	}
	if len(next.Systems) == len(reg.Systems) {
		fail(w, http.StatusNotFound, errNoSystem)
		return
	}
	if err := Save(&next); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (u *UI) test(w http.ResponseWriter, r *http.Request) {
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s, ok := reg.Find(r.URL.Query().Get("id"))
	if !ok {
		fail(w, http.StatusNotFound, errNoSystem)
		return
	}
	if u.Pool == nil {
		fail(w, http.StatusInternalServerError, errors.New("no connection pool"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	st := u.Pool.Test(ctx, *s)
	_ = SaveStatus(s.ID, st)
	writeJSON(w, st)
}

func (u *UI) packages(w http.ResponseWriter, r *http.Request) {
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s, ok := reg.Find(r.URL.Query().Get("id"))
	if !ok {
		fail(w, http.StatusNotFound, errNoSystem)
		return
	}
	if u.Pool == nil {
		fail(w, http.StatusInternalServerError, errors.New("no connection pool"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	pkgs, truncated, err := u.Pool.SearchPackages(ctx, *s, r.URL.Query().Get("q"))
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, map[string]any{"packages": pkgs, "truncated": truncated})
}

// toggle switches one flag of a system: "disabled" or "readOnly".
func (u *UI) toggle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	on, err := strconv.ParseBool(q.Get("on"))
	if err != nil {
		fail(w, http.StatusBadRequest, errors.New("on must be true or false"))
		return
	}
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s, ok := reg.Find(q.Get("id"))
	if !ok {
		fail(w, http.StatusNotFound, errNoSystem)
		return
	}
	switch q.Get("field") {
	case "disabled":
		s.Disabled = on
	case "readOnly":
		s.ReadOnly = on
	default:
		fail(w, http.StatusBadRequest, errors.New("field must be disabled or readOnly"))
		return
	}
	if err := Save(reg); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, s)
}

func (u *UI) listImport(w http.ResponseWriter, _ *http.Request) {
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	c, err := ImportCandidates(reg)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, c)
}

func (u *UI) doImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From []string `json:"from"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reg, err := Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	cands, err := ImportCandidates(reg)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	added := 0
	for _, c := range cands {
		for _, f := range req.From {
			if c.From == f && !c.Exists && c.Problem == "" {
				reg.Systems = append(reg.Systems, c.System)
				added++
			}
		}
	}
	if err := Save(reg); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]int{"added": added})
}
