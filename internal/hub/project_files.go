package hub

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// The project tab shows the project's folders as a tree and previews a text
// file. Both read only inside the project folder: a path is relative to it,
// and one that leaves it (.., an absolute path, a link pointing outside) is
// refused.

// maxListEntries caps one folder's listing; maxPreviewBytes caps a preview.
const (
	maxListEntries  = 1000
	maxPreviewBytes = 1 << 20
)

// skippedDirs are never listed: dependency and build output, and VCS data.
var skippedDirs = map[string]bool{".git": true, "node_modules": true, ".svn": true, ".hg": true, "__pycache__": true, ".venv": true}

type fileEntry struct {
	Name string `json:"name"`
	Path string `json:"path"` // relative to the project, with forward slashes
	Dir  bool   `json:"dir"`
	Size int64  `json:"size,omitempty"`
}

type folderListing struct {
	Path    string      `json:"path"`
	Entries []fileEntry `json:"entries"`
	Cut     bool        `json:"cut,omitempty"`
}

type filePreview struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Kind says how the page shows it: text, image, pdf, sheet (Sheets),
	// document (Text is Markdown made from a Word or PowerPoint file) or
	// binary (nothing to show).
	Kind    string      `json:"kind"`
	Text    string      `json:"text,omitempty"`
	DataURL string      `json:"dataUrl,omitempty"` // image, pdf
	Sheets  []sheetGrid `json:"sheets,omitempty"`
	Binary  bool        `json:"binary,omitempty"`
	Cut     bool        `json:"cut,omitempty"`
	Note    string      `json:"note,omitempty"` // why it is not shown, or only in part
}

// insideProject resolves rel inside the project folder dir, refusing a path
// that leaves it, also through a link.
func insideProject(dir, rel string) (string, error) {
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || filepath.VolumeName(rel) != "" {
		return "", errors.New("the path must be relative to the project folder")
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("the path leaves the project folder")
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	full := filepath.Join(root, clean)
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	if real != root && !strings.HasPrefix(strings.ToLower(real), strings.ToLower(root)+string(filepath.Separator)) {
		return "", errors.New("the path leaves the project folder")
	}
	return real, nil
}

// listProjectFolder lists one folder of the project: folders first, then
// files, each by name.
func listProjectFolder(dir, rel string) (folderListing, error) {
	full, err := insideProject(dir, rel)
	if err != nil {
		return folderListing{}, err
	}
	items, err := os.ReadDir(full)
	if err != nil {
		return folderListing{}, err
	}
	base := strings.Trim(filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/")))), "/")
	if base == "." {
		base = ""
	}
	out := folderListing{Path: base, Entries: []fileEntry{}}
	for _, it := range items {
		if it.IsDir() && skippedDirs[it.Name()] {
			continue
		}
		if len(out.Entries) == maxListEntries {
			out.Cut = true
			break
		}
		e := fileEntry{Name: it.Name(), Path: strings.TrimPrefix(base+"/"+it.Name(), "/"), Dir: it.IsDir()}
		if it.Type()&fs.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(full, it.Name())); err == nil {
				e.Dir = st.IsDir()
			}
		}
		if !e.Dir {
			if info, err := it.Info(); err == nil {
				e.Size = info.Size()
			}
		}
		out.Entries = append(out.Entries, e)
	}
	sort.SliceStable(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out, nil
}

// readProjectFile reads a file of the project for the preview. Text comes
// back as it is (at most maxPreviewBytes); images, PDFs, spreadsheets, Word
// and PowerPoint files in the form the page shows them (previewSpecial); any
// other file with nothing but its size.
func readProjectFile(dir, rel string) (filePreview, error) {
	full, err := insideProject(dir, rel)
	if err != nil {
		return filePreview{}, err
	}
	st, err := os.Stat(full)
	if err != nil {
		return filePreview{}, err
	}
	if st.IsDir() {
		return filePreview{}, fmt.Errorf("%s is a folder", rel)
	}
	if p, ok, err := previewSpecial(full, rel, st.Size()); ok || err != nil {
		return p, err
	}
	f, err := os.Open(full)
	if err != nil {
		return filePreview{}, err
	}
	defer f.Close()
	buf := make([]byte, min(st.Size(), maxPreviewBytes))
	n, _ := f.Read(buf)
	buf = buf[:n]
	out := filePreview{Path: strings.ReplaceAll(rel, "\\", "/"), Size: st.Size(), Kind: "text", Cut: st.Size() > maxPreviewBytes}
	if isBinary(buf, out.Cut) {
		out.Kind, out.Binary = "binary", true
		return out, nil
	}
	out.Text = string(buf)
	return out, nil
}

// isBinary is true for content with a NUL byte or that is not UTF-8 (a cut
// may split the last character, which is allowed).
func isBinary(b []byte, cut bool) bool {
	if strings.IndexByte(string(b), 0) >= 0 {
		return true
	}
	if utf8.Valid(b) {
		return false
	}
	if cut {
		for i := 1; i <= 3 && i <= len(b); i++ {
			if utf8.Valid(b[:len(b)-i]) {
				return false
			}
		}
	}
	return true
}

// inboxFile gives the full path of a file the user attached in .sap/inbox.
func inboxFile(dir, rel string) (string, error) {
	rel = strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	parent, name := path.Split(rel)
	if path.Clean(parent) != rulesDir+"/"+inboxDir || name == "" || name == "." || name == ".." {
		return "", errors.New("only a file attached in " + rulesDir + "/" + inboxDir + " can be used here")
	}
	full, err := insideProject(dir, rel)
	if err != nil {
		return "", err
	}
	st, err := os.Lstat(full)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a file", rel)
	}
	return full, nil
}

// deleteInboxFile deletes a file the user attached, in .sap/inbox, and the
// text made of a workbook beside it. Nothing else is deleted.
func deleteInboxFile(dir, rel string) ([]string, error) {
	full, err := inboxFile(dir, rel)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(full); err != nil {
		return nil, err
	}
	base := rulesDir + "/" + inboxDir + "/"
	deleted := []string{base + path.Base(strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"))}
	if isWorkbook(full) {
		more, err := removeWorkbookText(full)
		for _, m := range more {
			deleted = append(deleted, base+m)
		}
		if err != nil {
			return deleted, fmt.Errorf("the workbook is deleted, its text is not: %w", err)
		}
	}
	return deleted, nil
}
