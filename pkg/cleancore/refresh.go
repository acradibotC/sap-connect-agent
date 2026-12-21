package cleancore

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// sourceURL is SAP's repository; a variable for tests.
var sourceURL = "https://raw.githubusercontent.com/SAP/abap-atc-cr-cv-s4hc/main/src/"

const maxListBytes = 64 << 20

// Refresh fetches the newest state of the given lists from SAP's repository
// on GitHub and keeps them for this user. Only the lists' own names are in
// the requests. A list that cannot be fetched or read leaves the one there is.
func Refresh(ctx context.Context, ids ...string) error {
	dir, err := cacheDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	for _, id := range ids {
		i := datasetIndex(id)
		if i < 0 {
			return fmt.Errorf("no list %q", id)
		}
		d := Datasets[i]
		b, err := fetch(ctx, sourceURL+d.File)
		if err != nil {
			return fmt.Errorf("fetching SAP's list %s: %w", d.File, err)
		}
		entries, err := Decode(b)
		if err != nil {
			return fmt.Errorf("SAP's list %s: %w", d.File, err)
		}
		tmp, err := os.CreateTemp(dir, d.File+".*")
		if err != nil {
			return err
		}
		_, werr := tmp.Write(b)
		if cerr := tmp.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), filepath.Join(dir, d.File))
		}
		if werr != nil {
			os.Remove(tmp.Name())
			return werr
		}
		listMu.Lock()
		lists[id] = newList(d, time.Now().Format(time.DateOnly), entries)
		listMu.Unlock()
	}
	return nil
}

func fetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxListBytes+1))
	if err == nil && len(b) > maxListBytes {
		err = fmt.Errorf("larger than %d MB", maxListBytes>>20)
	}
	return b, err
}
