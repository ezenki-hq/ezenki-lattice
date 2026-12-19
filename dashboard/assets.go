package dashboard

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

func validateAssetEntries(files fs.FS, entries []string) error {
	for _, name := range entries {
		if !fs.ValidPath(name) || name == "." || strings.HasPrefix(path.Base(name), ".") {
			return fmt.Errorf("invalid asset entry %q", name)
		}
		ext := strings.ToLower(path.Ext(name))
		if ext != ".css" && ext != ".js" {
			return fmt.Errorf("asset entry %q must be CSS or JavaScript", name)
		}
		if files == nil {
			return fmt.Errorf("asset entry %q has no asset filesystem", name)
		}
		info, err := fs.Stat(files, name)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("asset entry %q is unavailable", name)
		}
	}
	return nil
}

func assetHandler(prefix string, files fs.FS, entries []string) (http.Handler, error) {
	if !strings.HasPrefix(prefix, "/") || !strings.HasSuffix(prefix, "/") {
		return nil, fmt.Errorf("asset prefix must be an absolute directory path")
	}
	if err := validateAssetEntries(files, entries); err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if files == nil {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, prefix)
		if name == r.URL.Path || !fs.ValidPath(name) || name == "." {
			http.NotFound(w, r)
			return
		}
		for _, part := range strings.Split(name, "/") {
			if strings.HasPrefix(part, ".") {
				http.NotFound(w, r)
				return
			}
		}
		if strings.HasSuffix(strings.ToLower(name), ".gohtml") || strings.HasSuffix(strings.ToLower(name), ".html") {
			http.NotFound(w, r)
			return
		}
		info, err := fs.Stat(files, name)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		file, err := files.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			http.Error(w, "asset unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		modTime := info.ModTime()
		if modTime.IsZero() {
			modTime = time.Time{}
		}
		http.ServeContent(w, r, path.Base(name), modTime, bytes.NewReader(data))
	}), nil
}

func brandingHandler(prefix string, branding Branding) http.Handler {
	files := branding.FS
	logo, favicon := branding.Logo, branding.Favicon
	if files == nil {
		files, _ = fs.Sub(embeddedFiles, "static/dist/brand")
		logo, favicon = "logo.svg", "favicon.svg"
	}
	allowed := map[string]string{"logo.svg": logo, "favicon.svg": favicon}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, prefix)
		configured, ok := allowed[name]
		if !ok || configured == "" || !fs.ValidPath(configured) {
			http.NotFound(w, r)
			return
		}
		file, err := files.Open(configured)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := fs.Stat(files, configured)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		data, err := io.ReadAll(file)
		if err != nil {
			http.Error(w, "asset unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", "image/svg+xml")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	})
}
