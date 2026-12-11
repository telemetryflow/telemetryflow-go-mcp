// TelemetryFlow GO MCP Server - AI-Powered Observability & Incident Response Management (IRM) Platform
// Copyright (c) 2024-2026 Telemetri Data Indonesia. All rights reserved.
// Open Source Software built by Telemetri Data Indonesia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package streamhttp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

// Default transport parameters.
const (
	DefaultPath            = "/mcp"
	DefaultSessionTTL      = 30 * time.Minute
	DefaultReadTimeout     = 30 * time.Second
	DefaultWriteTimeout    = 0 // 0 = no write deadline (SSE streams stay open)
	DefaultShutdownTimeout = 10 * time.Second

	// SessionHeader is the MCP session identifier header (spec 2025-03-26).
	SessionHeader = "Mcp-Session-Id"
	// ProtocolVersionHeader carries the negotiated protocol version on
	// subsequent requests (spec 2025-06-18).
	ProtocolVersionHeader = "MCP-Protocol-Version"
)

// MessageHandler processes one raw JSON-RPC message and returns the marshaled
// JSON-RPC response bytes. A nil byte slice with a nil error means the message
// produced no response (a notification), which maps to HTTP 202 Accepted.
//
// Decoupling the transport from the MCP core through this function lets the
// Streamable HTTP server reuse the existing server.handleRequest pipeline
// without the transport importing server internals.
type MessageHandler func(ctx context.Context, msg []byte) ([]byte, error)

// Config configures the Streamable HTTP transport.
type Config struct {
	// Addr is the TCP bind address, e.g. "localhost:8080".
	Addr string
	// Path is the single MCP endpoint path. Defaults to /mcp.
	Path string
	// AllowedOrigins is the Origin allow-list. When empty, only requests with
	// no Origin or a loopback Origin are accepted (DNS-rebinding protection per
	// the spec's security guidance). A single "*" disables the check.
	AllowedOrigins []string
	// EnableGETStream allows clients to open a server->client SSE stream via GET.
	EnableGETStream bool
	// MaxBodyBytes caps a single request body. Defaults to 10 MiB.
	MaxBodyBytes int64

	SessionTTL      time.Duration
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	ShutdownTimeout time.Duration

	OAuth OAuthConfig
}

func (c *Config) applyDefaults() {
	if c.Path == "" {
		c.Path = DefaultPath
	}
	if c.SessionTTL == 0 {
		c.SessionTTL = DefaultSessionTTL
	}
	if c.ReadTimeout == 0 {
		c.ReadTimeout = DefaultReadTimeout
	}
	if c.ShutdownTimeout == 0 {
		c.ShutdownTimeout = DefaultShutdownTimeout
	}
	if c.MaxBodyBytes == 0 {
		c.MaxBodyBytes = 10 * 1024 * 1024
	}
}

// Server is the Streamable HTTP transport for the MCP server.
type Server struct {
	cfg       Config
	logger    zerolog.Logger
	handler   MessageHandler
	validator TokenValidator

	sessions *sessionStore
}

// New constructs a Streamable HTTP transport. handler must not be nil.
// When cfg.OAuth.Enabled is true and no validator is wired via
// SetTokenValidator, a fail-closed deny-all validator is used, unless
// cfg.OAuth.StaticTokens is populated (development convenience).
func New(cfg Config, logger zerolog.Logger, handler MessageHandler) *Server {
	cfg.applyDefaults()

	var validator TokenValidator = denyAllValidator{}
	if len(cfg.OAuth.StaticTokens) > 0 {
		validator = NewStaticTokenValidator(cfg.OAuth.StaticTokens, cfg.OAuth.Audience)
	}

	return &Server{
		cfg:       cfg,
		logger:    logger.With().Str("component", "mcp-http-transport").Logger(),
		handler:   handler,
		validator: validator,
		sessions:  newSessionStore(cfg.SessionTTL),
	}
}

// SetTokenValidator overrides the token validator (e.g. a JWKS or introspection
// validator). Safe to call before Run.
func (s *Server) SetTokenValidator(v TokenValidator) {
	if v != nil {
		s.validator = v
	}
}

// Handler returns the http.Handler serving the MCP endpoint and the OAuth
// metadata document. Exposed so it can be driven by httptest.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(s.cfg.Path, s.handleMCP)
	mux.HandleFunc(WellKnownProtectedResource, s.handleProtectedResourceMetadata)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

// Run starts the HTTP server and blocks until ctx is cancelled, then shuts down
// gracefully within ShutdownTimeout.
func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:        s.cfg.Addr,
		Handler:     s.Handler(),
		ReadTimeout: s.cfg.ReadTimeout,
		// WriteTimeout intentionally left per-config; SSE needs it unset (0).
		WriteTimeout:      s.cfg.WriteTimeout,
		ReadHeaderTimeout: s.cfg.ReadTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() {
		s.logger.Info().
			Str("addr", s.cfg.Addr).
			Str("path", s.cfg.Path).
			Bool("oauth", s.cfg.OAuth.Enabled).
			Msg("Starting MCP Streamable HTTP transport")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- fmt.Errorf("http transport listen: %w", err)
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
		defer cancel()
		s.sessions.closeAll()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("http transport shutdown: %w", err)
		}
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}

// originAllowed validates the request Origin to defend against DNS-rebinding, as
// the MCP transport security guidance requires.
func (s *Server) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Non-browser clients (and same-origin fetches) often omit Origin.
		return true
	}
	for _, a := range s.cfg.AllowedOrigins {
		if a == "*" || strings.EqualFold(a, origin) {
			return true
		}
	}
	// Default policy: allow loopback origins only.
	if u, err := url.Parse(origin); err == nil {
		host := u.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return true
		}
	}
	return false
}

// ---- session store ----

type httpSession struct {
	id       string
	created  time.Time
	lastSeen time.Time
	events   chan []byte
	closed   bool
}

type sessionStore struct {
	mu  sync.Mutex
	m   map[string]*httpSession
	ttl time.Duration
}

func newSessionStore(ttl time.Duration) *sessionStore {
	return &sessionStore{m: make(map[string]*httpSession), ttl: ttl}
}

func (st *sessionStore) create() *httpSession {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	sess := &httpSession{
		id:       uuid.NewString(),
		created:  now,
		lastSeen: now,
		events:   make(chan []byte, 16),
	}
	st.m[sess.id] = sess
	return sess
}

func (st *sessionStore) get(id string) (*httpSession, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.m[id]
	if !ok {
		return nil, false
	}
	if st.ttl > 0 && time.Since(sess.lastSeen) > st.ttl {
		delete(st.m, id)
		closeSession(sess)
		return nil, false
	}
	sess.lastSeen = time.Now()
	return sess, true
}

func (st *sessionStore) delete(id string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.m[id]
	if !ok {
		return false
	}
	delete(st.m, id)
	closeSession(sess)
	return true
}

func (st *sessionStore) closeAll() {
	st.mu.Lock()
	defer st.mu.Unlock()
	for id, sess := range st.m {
		closeSession(sess)
		delete(st.m, id)
	}
}

func closeSession(sess *httpSession) {
	if !sess.closed {
		sess.closed = true
		close(sess.events)
	}
}
