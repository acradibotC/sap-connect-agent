package hub

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// projectRoutes are the calls behind the page's project tab.
func (u *UI) projectRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/projects", func(w http.ResponseWriter, _ *http.Request) {
		answer(w)(Projects())
	})
	api.HandleFunc("POST /api/projects", func(w http.ResponseWriter, r *http.Request) {
		dir, err := AddProject(r.URL.Query().Get("dir"))
		answer(w)(map[string]string{"dir": dir}, err)
	})
	api.HandleFunc("DELETE /api/projects", onProject(func(dir string, _ *http.Request) (any, error) {
		return map[string]bool{"ok": true}, RemoveProject(dir)
	}))
	api.HandleFunc("GET /api/project", onProject(func(dir string, _ *http.Request) (any, error) {
		return viewProject(dir), nil
	}))
	api.HandleFunc("GET /api/project/check", onProject(func(dir string, r *http.Request) (any, error) {
		n, _, err := readNaming(dir)
		if err != nil {
			return nil, err
		}
		up := func(k string) string { return strings.ToUpper(strings.TrimSpace(r.URL.Query().Get(k))) }
		return n.Judge(newObject{Type: up("type"), Name: up("name"), Package: up("package")})
	}))
	api.HandleFunc("POST /api/project/rule", onProject(func(dir string, r *http.Request) (any, error) {
		q := r.URL.Query()
		on, err := strconv.ParseBool(q.Get("on"))
		if err != nil {
			return nil, errors.New("on must be true or false")
		}
		return map[string]bool{"ok": true}, SetRuleOn(dir, q.Get("scope"), q.Get("type"), on)
	}))
	api.HandleFunc("GET /api/project/files", onProject(func(dir string, r *http.Request) (any, error) {
		return listProjectFolder(dir, r.URL.Query().Get("path"))
	}))
	api.HandleFunc("GET /api/project/file", onProject(func(dir string, r *http.Request) (any, error) {
		return readProjectFile(dir, r.URL.Query().Get("path"))
	}))
	api.HandleFunc("POST /api/project/chat", u.chat)
	api.HandleFunc("POST /api/project/upload", u.upload)
	api.HandleFunc("POST /api/project/sheetcheck", u.sheetCheck)
	u.templateRoutes(api)
	api.HandleFunc("DELETE /api/project/inbox", onProject(func(dir string, r *http.Request) (any, error) {
		deleted, err := deleteInboxFile(dir, r.URL.Query().Get("path"))
		return map[string][]string{"deleted": deleted}, err
	}))
	api.HandleFunc("GET /api/project/usage", onProject(func(dir string, r *http.Request) (any, error) {
		days, err := usageDays(r.URL.Query().Get("days"))
		if err != nil {
			return nil, err
		}
		return ProjectUsage(dir, days)
	}))
	api.HandleFunc("POST /api/project/proposal", onProject(func(dir string, r *http.Request) (any, error) {
		q := r.URL.Query()
		accept, err := strconv.ParseBool(q.Get("accept"))
		if err != nil {
			return nil, errors.New("accept must be true or false")
		}
		return map[string]bool{"ok": true}, DecideProposal(dir, q.Get("id"), q.Get("hash"), accept)
	}))
}

func answer(w http.ResponseWriter) func(any, error) {
	return func(v any, err error) {
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, v)
	}
}

func onProject(f func(dir string, r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dir, err := knownProject(r.URL.Query().Get("dir"))
		if err != nil {
			fail(w, http.StatusNotFound, err)
			return
		}
		answer(w)(f(dir, r))
	}
}
