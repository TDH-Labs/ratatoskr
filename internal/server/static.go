package server

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	// Python's mimetypes doesn't know .webmanifest either; we register it here
	// for parity so the PWA manifest is served with the correct MIME type.
	mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// staticHandler returns an http.Handler that:
//   - serves /_next/*, /icons/*, /sw.js, /manifest.webmanifest directly
//   - falls back to index.html for all other non-/api paths (SPA client routes)
func (s *Server) staticHandler() http.Handler {
	root := s.cfg.FrontendBuildDir
	fs := http.FileServer(http.Dir(root))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Assets that always live at a known path — serve directly.
		if strings.HasPrefix(path, "/_next/") ||
			strings.HasPrefix(path, "/icons/") ||
			path == "/sw.js" ||
			path == "/manifest.webmanifest" ||
			path == "/favicon.ico" {
			fs.ServeHTTP(w, r)
			return
		}

		// Check if an exact file exists in the build output (e.g. exported
		// Next.js pages like /404.html, /index.html, or directory index pages).
		candidate := filepath.Join(root, filepath.FromSlash(path))
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		// Next.js static export writes /page/index.html for /page routes.
		candidate = filepath.Join(root, filepath.FromSlash(path), "index.html")
		if _, err := os.Stat(candidate); err == nil {
			http.ServeFile(w, r, candidate)
			return
		}

		// SPA fallback: all unmatched routes return the root index.
		http.ServeFile(w, r, filepath.Join(root, "index.html"))
	})
}
