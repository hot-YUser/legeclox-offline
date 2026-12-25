package offlinecore

import (
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// CoreDataFS abstracts read-only core datasets (master ZIPs, JSON/gz seeds, fileInfo
// manifests, lcpack manifest, and console/UI locale dictionaries) across both:
//   - Directory layout (development / legacy $LEGECLO_OFFLINE_DIR)
//   - Single ZIP / APK container (Windows portable core_data.zip, Android base.apk)
type CoreDataFS struct {
	dirRoot string
	zipPath string
	zipPref string // e.g. "assets/offline_" (APK) or "offline_" (core_data.zip)
	zr      *zip.ReadCloser
	zmap    map[string]*zip.File
}

// OpenCoreData auto-detects whether source is a ZIP/APK file or a directory.
// For a directory, if <dir>/core_data.zip exists and <dir>/generated/master/master_meta.json
// does not, it transparently opens core_data.zip.
func OpenCoreData(source string) (*CoreDataFS, error) {
	if source == "" {
		return nil, errors.New("empty core data source")
	}
	fi, err := os.Stat(source)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return openZipCore(source)
	}
	// Directory mode: prefer live generated/ if present, else sibling core_data.zip
	if _, err := os.Stat(filepath.Join(source, "generated", "master", "master_meta.json")); err == nil {
		return &CoreDataFS{dirRoot: source}, nil
	}
	candZip := filepath.Join(source, "core_data.zip")
	if _, err := os.Stat(candZip); err == nil {
		return openZipCore(candZip)
	}
	return &CoreDataFS{dirRoot: source}, nil
}

func openZipCore(zp string) (*CoreDataFS, error) {
	zr, err := zip.OpenReader(zp)
	if err != nil {
		return nil, err
	}
	zm := make(map[string]*zip.File, len(zr.File))
	pref := ""
	for _, f := range zr.File {
		name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
		zm[name] = f
		if pref == "" {
			if strings.HasPrefix(name, "assets/offline_master/") {
				pref = "assets/offline_"
			} else if strings.HasPrefix(name, "offline_master/") {
				pref = "offline_"
			}
		}
	}
	return &CoreDataFS{
		zipPath: zp,
		zipPref: pref,
		zr:      zr,
		zmap:    zm,
	}, nil
}

func (c *CoreDataFS) Close() error {
	if c != nil && c.zr != nil {
		return c.zr.Close()
	}
	return nil
}

func (c *CoreDataFS) SourceDesc() string {
	if c == nil {
		return ""
	}
	if c.zipPath != "" {
		return c.zipPath
	}
	return c.dirRoot
}

func (c *CoreDataFS) DirRoot() string {
	if c == nil {
		return ""
	}
	return c.dirRoot
}

func (c *CoreDataFS) IsZip() bool {
	return c != nil && c.zr != nil
}

// ReadFile loads a core resource by category ("master", "seed", "asset_union", "locales")
// and slash-separated relative path. If a .json file is absent, transparently reads and
// decompresses <relPath>.gz when available.
func (c *CoreDataFS) ReadFile(category, relPath string) ([]byte, error) {
	if c == nil {
		return nil, os.ErrNotExist
	}
	rel := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(relPath, "\\", "/")), "/")
	if b, err := c.readExact(category, rel); err == nil {
		return b, nil
	}
	if strings.HasSuffix(rel, ".json") {
		if gzBytes, err := c.readExact(category, rel+".gz"); err == nil {
			return gunzipBytes(gzBytes)
		}
	}
	return nil, os.ErrNotExist
}

// Exists reports whether category/relPath (or its .gz counterpart for .json) exists.
func (c *CoreDataFS) Exists(category, relPath string) bool {
	if c == nil {
		return false
	}
	rel := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(relPath, "\\", "/")), "/")
	if c.existsExact(category, rel) {
		return true
	}
	if strings.HasSuffix(rel, ".json") && c.existsExact(category, rel+".gz") {
		return true
	}
	return false
}

func (c *CoreDataFS) zipCandidates(category, rel string) []string {
	cands := make([]string, 0, 4)
	if c.zipPref != "" {
		cands = append(cands, c.zipPref+category+"/"+rel)
	}
	cands = append(cands,
		"assets/offline_"+category+"/"+rel,
		"offline_"+category+"/"+rel,
	)
	if category == "locales" {
		cands = append(cands, "locales/"+rel)
	} else if category == "translations" {
		cands = append(cands, "translations/"+rel, "generated/translations/"+rel)
	} else {
		cands = append(cands, "generated/"+category+"/"+rel)
	}
	return cands
}

func (c *CoreDataFS) dirPath(category, rel string) string {
	if category == "locales" {
		return filepath.Join(c.dirRoot, "locales", filepath.FromSlash(rel))
	}
	if category == "misc" || category == "notification" {
		return filepath.Join(c.dirRoot, "assets_rescued", filepath.FromSlash(rel))
	}
	return filepath.Join(c.dirRoot, "generated", category, filepath.FromSlash(rel))
}

func (c *CoreDataFS) existsExact(category, rel string) bool {
	if c.zr != nil {
		for _, k := range c.zipCandidates(category, rel) {
			if _, ok := c.zmap[k]; ok {
				return true
			}
		}
		return false
	}
	if st, err := os.Stat(c.dirPath(category, rel)); err == nil && !st.IsDir() {
		return true
	}
	if category == "translations" {
		alt := filepath.Join(c.dirRoot, "translations", filepath.FromSlash(rel))
		if st, err := os.Stat(alt); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

func (c *CoreDataFS) readExact(category, rel string) ([]byte, error) {
	if c.zr != nil {
		for _, k := range c.zipCandidates(category, rel) {
			if zf, ok := c.zmap[k]; ok {
				rc, err := zf.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, os.ErrNotExist
	}
	b, err := os.ReadFile(c.dirPath(category, rel))
	if err == nil || category != "translations" {
		return b, err
	}
	return os.ReadFile(filepath.Join(c.dirRoot, "translations", filepath.FromSlash(rel)))
}

func gunzipBytes(raw []byte) ([]byte, error) {
	gr, err := gzip.NewReader(strings.NewReader(string(raw)))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	return io.ReadAll(gr)
}
