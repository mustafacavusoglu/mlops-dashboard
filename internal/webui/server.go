package webui

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
)

// ShareToken is the form of a share link's token (internal/pages): 32 random
// bytes in base64url without padding.
var ShareToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// ShareHeader carries a share link's token from the share page to
// /api/share/*. The link is /share#<token>: the browser never sends the
// fragment, and the page sends the token in this header, so no request path
// or query holds it and no access log (router, login proxy, app) records it.
const ShareHeader = "X-Share-Token"

var sharePath = regexp.MustCompile(`/share/[A-Za-z0-9_-]{43}`)

// Redact hides every token-shaped path segment after /share/ in s: no route
// takes a token in its path any more (ShareHeader), but a log line with a
// path a client made up must not hand out a link either.
func Redact(s string) string { return sharePath.ReplaceAllLiteralString(s, "/share/<token>") }

// New serves the API, a health probe and the single-page app. Hashed build
// assets are cached forever and served from their build-time .gz sibling when
// the client accepts gzip; index.html is always revalidated.
//
// With shareLinks, /share (exactly) serves the app too: it reads the token
// from the URL fragment and sends it to /api/share/* in ShareHeader
// (internal/pages). /share and /api/share/* may be framed by embedOrigins
// (exact https origins, checked by internal/config) and by nothing else.
// /share/<anything> answers 404 always, and /share does too without shareLinks.
func New(api http.Handler, webDir string, shareLinks bool, embedOrigins []string) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.HandleFunc("/share", func(w http.ResponseWriter, r *http.Request) {
		// only the literal spelling: "/%73hare" decodes to /share but the browser keeps it, so
		// the app would start as the signed-in app with the share page's frame permission
		if !shareLinks || r.URL.EscapedPath() != "/share" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		serveFile(w, r, webDir, "index.html")
	})
	// no token is ever taken from a path: not the app page for a made-up /share/<token>
	mux.HandleFunc("/share/", http.NotFound)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := filepath.ToSlash(filepath.Clean(strings.TrimPrefix(r.URL.Path, "/")))
		if !fs.ValidPath(name) || !isFile(filepath.Join(webDir, name)) {
			name = "index.html"
		}
		serveFile(w, r, webDir, name)
	})
	ancestors := "'none'"
	if len(embedOrigins) > 0 {
		ancestors = strings.Join(embedOrigins, " ")
	}
	return secure(mux, shareLinks, ancestors)
}

// contentSecurityPolicy: the app loads only its own script, style, font and
// API, runs no inline script and may not be framed.
// A share page may be framed by the sites EMBED_ALLOWED_ORIGINS names.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors "

// secure adds the browser security headers to every response and turns a
// panic in a handler into a logged 500, so one bad object cannot close the
// connection of every viewer without a trace. The share routes, when on, get
// shareAncestors as frame-ancestors and no X-Frame-Options (which cannot name
// a site), are never stored and are not indexed; every other route may not be framed.
func secure(next http.Handler, shareLinks bool, shareAncestors string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// the escaped path: an encoded spelling of a share route is not one (see New)
		if path := r.URL.EscapedPath(); shareLinks && (path == "/share" || strings.HasPrefix(path, "/api/share/")) {
			h.Set("Content-Security-Policy", contentSecurityPolicy+shareAncestors)
			h.Set("Cache-Control", "no-store")
			h.Set("X-Robots-Tag", "noindex")
		} else {
			h.Set("Content-Security-Policy", contentSecurityPolicy+"'none'")
			h.Set("X-Frame-Options", "DENY")
		}
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		defer func() {
			if cause := recover(); cause != nil {
				if cause == http.ErrAbortHandler {
					panic(cause)
				}
				log.Print(Redact(fmt.Sprintf("panic serving %s %q: %v\n%s", r.Method, r.URL.Path, cause, debug.Stack())))
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, webDir, name string) {
	path := filepath.Join(webDir, name)
	switch {
	case w.Header().Get("Cache-Control") != "": // a share page: no-store, set by secure
	case strings.HasPrefix(name, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && isFile(path+".gz") {
		if contentType := mime.TypeByExtension(filepath.Ext(name)); contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.Header().Set("Content-Encoding", "gzip")
		path += ".gz"
	}
	http.ServeFile(w, r, path)
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// GetOnly answers every other method with 405 and reports whether the request
// may go on. Every route but /api/pages/<id> (internal/pages, editors only) uses it.
func GetOnly(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	return false
}

// WriteJSON sends v, gzipped when the client accepts it and never cached.
// Build v before calling: a failure while building must not follow a 200.
func WriteJSON(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Accept-Encoding")
	var out io.Writer = w
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		out = gz
	}
	if err := json.NewEncoder(out).Encode(v); err != nil {
		log.Print(Redact(fmt.Sprintf("response %q: %v", r.URL.Path, err)))
	}
}
