package keepassxc

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// StorePath is where the association is kept: VSP_KEEPASSXC_FILE, else
// vsp/keepassxc.json under the user's configuration folder. It never holds a
// password.
func StorePath() (string, error) {
	if p := os.Getenv("VSP_KEEPASSXC_FILE"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "vsp", "keepassxc.json"), nil
}

// Load reads the association; ErrNotPaired when there is none.
func Load() (Association, error) {
	var a Association
	p, err := StorePath()
	if err != nil {
		return a, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return a, ErrNotPaired
	}
	if err != nil {
		return a, err
	}
	if json.Unmarshal(b, &a) != nil || a.ID == "" || a.Key == "" {
		return Association{}, fmt.Errorf("%s is not a valid pairing file: run `sca-m keepassxc pair` again", p)
	}
	return a, nil
}

// Save writes the association, readable by the user only.
func Save(a Association) (string, error) {
	p, err := StorePath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	b, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	return p, os.WriteFile(p, b, 0o600)
}
