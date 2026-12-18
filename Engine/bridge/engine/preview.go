package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
)

// Local preview of a built bundle.
//
// bv's StartPreviewWithConfig is not usable in a long-lived app process: it
// returns only on SIGINT/SIGTERM or a serve error, keeps no handle, and
// installs a signal.Notify for those signals, which in a c-archive consumes
// the app's first SIGTERM. So vbx serves the bundle itself, from an
// http.Server it can Shutdown, keyed by bundle path in the session. Only bv's
// live-reload hub and script are reused; nothing here handles signals.

// previewPortStart and previewPortEnd are bv's preview port range.
const (
	previewPortStart = 8787
	previewPortEnd   = 8887
)

// previewRequest names the bundle to serve, or to stop serving.
type previewRequest struct {
	BundlePath string `json:"bundle_path"`
	Port       int    `json:"port"`
}

// previewServer is one running preview.
type previewServer struct {
	bundlePath string
	port       int
	server     *http.Server
	hub        *export.LiveReloadHub
	done       chan struct{}
}

func (p *previewServer) url() string { return fmt.Sprintf("http://localhost:%d", p.port) }

// stop shuts the server down, falling back to Close when the grace period
// expires, and stops the live-reload watcher. It returns once Serve has.
func (p *previewServer) stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.server.Shutdown(ctx); err != nil {
		_ = p.server.Close()
	}
	if p.hub != nil {
		p.hub.Stop()
	}
	<-p.done
}

// previewSite serves a built bundle locally and answers with its URL.
//
// A repeat request for a bundle already served reuses the running server, so
// previewing, re-exporting and previewing again does not leave a second
// listener behind.
func (s *Session) previewSite(req []byte) ([]byte, error) {
	r, err := parsePreviewRequest(req, "export_preview")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(r.BundlePath, "index.html")); err != nil {
		return nil, fmt.Errorf("%s does not look like a built bundle", r.BundlePath)
	}
	key, err := previewKey(r.BundlePath)
	if err != nil {
		return nil, err
	}

	s.previewMu.Lock()
	defer s.previewMu.Unlock()
	p := s.previews[key]
	if p == nil {
		p, err = startPreview(key, r.Port)
		if err != nil {
			return nil, fmt.Errorf("starting the preview server: %w", err)
		}
		if s.previews == nil {
			s.previews = map[string]*previewServer{}
		}
		s.previews[key] = p
	}

	return json.Marshal(map[string]any{
		"url":         p.url(),
		"port":        p.port,
		"bundle_path": r.BundlePath,
	})
}

// stopPreview stops the preview of one bundle. Stopping one that is not
// running is not an error: the caller wants it down, and it is.
func (s *Session) stopPreview(req []byte) ([]byte, error) {
	r, err := parsePreviewRequest(req, "export_preview_stop")
	if err != nil {
		return nil, err
	}
	key, err := previewKey(r.BundlePath)
	if err != nil {
		return nil, err
	}

	s.previewMu.Lock()
	p := s.previews[key]
	delete(s.previews, key)
	s.previewMu.Unlock()

	if p != nil {
		p.stop()
	}
	return json.Marshal(map[string]any{"stopped": p != nil, "bundle_path": r.BundlePath})
}

// stopAllPreviews stops every preview the session started. Called by Close.
func (s *Session) stopAllPreviews() {
	s.previewMu.Lock()
	all := s.previews
	s.previews = nil
	s.previewMu.Unlock()
	for _, p := range all {
		p.stop()
	}
}

func parsePreviewRequest(req []byte, method string) (previewRequest, error) {
	var r previewRequest
	if len(req) == 0 {
		return r, fmt.Errorf("%s requires a \"bundle_path\"", method)
	}
	if err := json.Unmarshal(req, &r); err != nil {
		return r, err
	}
	if r.BundlePath == "" {
		return r, fmt.Errorf("%s requires a non-empty \"bundle_path\"", method)
	}
	return r, nil
}

// previewKey is the absolute, symlink-resolved bundle path, so two spellings
// of one directory share a server.
func previewKey(bundlePath string) (string, error) {
	abs, err := filepath.Abs(bundlePath)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

// listenForPreview binds the requested port, or the first free one in bv's
// range. Binding is the check, so nothing can take the port in between.
func listenForPreview(port int) (net.Listener, int, error) {
	if port != 0 {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		return l, port, err
	}
	for p := previewPortStart; p <= previewPortEnd; p++ {
		if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			return l, p, nil
		}
	}
	return nil, 0, fmt.Errorf("no free port in %d-%d", previewPortStart, previewPortEnd)
}

func startPreview(bundlePath string, port int) (*previewServer, error) {
	// os.Root refuses a path, or a symlink, that leaves the bundle.
	root, err := os.OpenRoot(bundlePath)
	if err != nil {
		return nil, err
	}
	listener, port, err := listenForPreview(port)
	if err != nil {
		_ = root.Close()
		return nil, err
	}

	mux := http.NewServeMux()
	hub, hubErr := export.NewLiveReloadHub(bundlePath)
	if hubErr == nil {
		if hubErr = hub.Start(); hubErr != nil {
			hub.Stop()
		}
	}
	live := hubErr == nil
	if live {
		mux.HandleFunc("/__preview__/events", hub.SSEHandler())
		mux.HandleFunc(export.LiveReloadScriptPath, serveLiveReloadScript)
	} else {
		hub = nil
	}
	mux.Handle("/", previewFiles(root, live))

	p := &previewServer{
		bundlePath: bundlePath,
		port:       port,
		hub:        hub,
		done:       make(chan struct{}),
		server: &http.Server{
			Handler:           mux,
			ReadTimeout:       10 * time.Second,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
	}
	go func() {
		defer close(p.done)
		defer root.Close()
		_ = p.server.Serve(listener)
	}()
	return p, nil
}

func serveLiveReloadScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, export.LiveReloadScript)
}

// previewFiles serves the bundle without caching, adding the live-reload
// script tag to HTML pages when live reload is on.
func previewFiles(root *os.Root, live bool) http.Handler {
	files := http.FileServerFS(root.FS())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "."
		}
		if live && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			if page := htmlPage(root, name); page != "" {
				body, err := root.ReadFile(page)
				if err == nil {
					body = injectLiveReload(body)
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					http.ServeContent(w, r, page, time.Time{}, bytes.NewReader(body))
					return
				}
			}
		}
		files.ServeHTTP(w, r)
	})
}

// htmlPage is the HTML file a request for name is answered with, or "".
func htmlPage(root *os.Root, name string) string {
	if name == "." {
		return "index.html"
	}
	if strings.HasSuffix(name, ".html") {
		return name
	}
	if info, err := root.Stat(name); err == nil && info.IsDir() {
		if _, err := root.Stat(path.Join(name, "index.html")); err == nil {
			return path.Join(name, "index.html")
		}
	}
	return ""
}

// injectLiveReload puts the script tag before </body>, or at the end.
func injectLiveReload(page []byte) []byte {
	tag := []byte(export.LiveReloadScriptTag)
	if i := bytes.LastIndex(page, []byte("</body>")); i >= 0 {
		out := append([]byte{}, page[:i]...)
		out = append(out, tag...)
		return append(out, page[i:]...)
	}
	return append(append([]byte{}, page...), tag...)
}
