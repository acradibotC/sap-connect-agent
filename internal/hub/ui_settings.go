package hub

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
)

// PageSettings are the management page's language and theme, kept by the hub
// so that every address the page is opened at shows the same.
type PageSettings struct {
	Lang  string `json:"lang"`
	Theme string `json:"theme"`
}

var (
	pageLangs  = map[string]bool{"vi": true, "en": true, "ja": true}
	pageThemes = map[string]bool{"auto": true, "joule": true, "joule_dark": true, "horizon": true, "horizon_dark": true, "hcb": true, "hcw": true}
)

func pageSettingsPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "ui-settings.json"), nil
}

// LoadPageSettings gives the saved settings, or the defaults.
func LoadPageSettings() PageSettings {
	s := PageSettings{Lang: "vi", Theme: "auto"}
	p, err := pageSettingsPath()
	if err != nil {
		return s
	}
	if b, err := os.ReadFile(p); err == nil {
		var got PageSettings
		if json.Unmarshal(b, &got) == nil && pageLangs[got.Lang] && pageThemes[got.Theme] {
			s = got
		}
	}
	return s
}

func (u *UI) settings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, LoadPageSettings())
		return
	}
	var s PageSettings
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !pageLangs[s.Lang] || !pageThemes[s.Theme] {
		fail(w, http.StatusBadRequest, errors.New("lang must be vi, en or ja, and theme one of auto, joule, joule_dark, horizon, horizon_dark, hcb, hcw"))
		return
	}
	p, err := pageSettingsPath()
	if err == nil {
		err = writeFileAtomic(p, s)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, s)
}
