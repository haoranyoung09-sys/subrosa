package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"subrosa/internal/config"
	"subrosa/internal/hub"
	"subrosa/internal/ratelimit"
	"subrosa/internal/store"
)

// Server wires HTTP REST endpoints, WebSocket relay, blinded rate-limiting,
// strict privacy headers, and embedded SPA serving with zero PII logging.
type Server struct {
	cfg      config.Config
	store    store.Store
	hub      *hub.Hub
	blind    *ratelimit.BlindFingerprint
	mux      *http.ServeMux
	upgrader websocket.Upgrader
	logger   *log.Logger
	staticFS fs.FS
}

// Options allows tests to inject custom logger or static FS.
type Options struct {
	StaticFS fs.FS
	LogOut   io.Writer
}

// New constructs a Subrosa HTTP/WebSocket server.
func New(cfg config.Config, st store.Store, opts Options) *Server {
	logOut := opts.LogOut
	if logOut == nil {
		logOut = io.Discard
	}
	s := &Server{
		cfg:      cfg,
		store:    st,
		hub:      hub.New(st),
		blind:    ratelimit.NewBlindFingerprint(cfg.RateLimitHMACKey, cfg.TrustProxy),
		mux:      http.NewServeMux(),
		logger:   log.New(logOut, "", 0),
		staticFS: opts.StaticFS,
	}
	s.upgrader = websocket.Upgrader{
		ReadBufferSize:  8192,
		WriteBufferSize: 8192,
		CheckOrigin:     s.checkOrigin,
	}
	s.registerRoutes()
	return s
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("POST /api/rooms", s.handleCreateRoom)
	s.mux.HandleFunc("GET /api/rooms/{roomId}/meta", s.handleRoomMeta)
	s.mux.HandleFunc("POST /api/rooms/{roomId}/join", s.handleJoinRoom)
	s.mux.HandleFunc("POST /api/rooms/{roomId}/destroy", s.handleDestroyRoom)
	s.mux.HandleFunc("GET /ws/{roomId}", s.handleWebSocket)
	s.mux.HandleFunc("/", s.handleStatic)
}

// Handler returns the root http.Handler wrapped with strict privacy/security headers.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store, no-cache, must-revalidate, private")
		h.Set("Pragma", "no-cache")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), interest-cohort=()")
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' blob: data:; connect-src 'self' ws: wss:; "+
				"object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) checkOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	for _, allowed := range s.cfg.AllowedOrigins {
		if strings.EqualFold(origin, allowed) {
			return true
		}
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || r.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func generateRandomToken(byteLen int) (string, error) {
	b := make([]byte, byteLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func readJSON(r *http.Request, maxBytes int64, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func retryAfterSeconds(d time.Duration) int {
	sec := int((d + time.Second - 1) / time.Second)
	if sec < 1 {
		return 1
	}
	return sec
}
