// Package streamhttp implements the MCP Streamable HTTP transport (spec
// revision 2025-03-26 / 2025-06-18) with optional OAuth 2.1 protected-resource
// authorization, running alongside the stdio transport.
//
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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// WellKnownProtectedResource is the RFC 9728 OAuth protected-resource metadata path.
const WellKnownProtectedResource = "/.well-known/oauth-protected-resource"

// OAuthConfig configures the MCP OAuth 2.1 Resource Server behaviour
// (MCP authorization, spec revision 2025-06-18).
type OAuthConfig struct {
	// Enabled turns bearer-token authorization on. Default false so stdio
	// parity and local development work without credentials.
	Enabled bool
	// ResourceURI is the canonical identifier of this MCP server, used as the
	// RFC 8707 resource indicator and advertised in the protected-resource
	// metadata (the `resource` field).
	ResourceURI string
	// AuthorizationServers lists the issuer URLs clients should use to obtain
	// tokens (advertised in the metadata document).
	AuthorizationServers []string
	// Audience is the expected token audience / resource indicator. When set,
	// a validated token must carry it (RFC 8707 resource binding).
	Audience string
	// JWKSURL is an optional JWKS endpoint for signature validation. It is an
	// extension point consumed by a custom TokenValidator; this package does
	// not ship a JWKS validator to avoid heavyweight dependencies.
	JWKSURL string
	// ScopesSupported is advertised in the metadata document.
	ScopesSupported []string
	// StaticTokens is a development-only map of opaque bearer token -> subject.
	// Never use in production; wire a real TokenValidator instead.
	StaticTokens map[string]string
}

// TokenInfo is the result of validating a bearer token.
type TokenInfo struct {
	Subject  string
	Scopes   []string
	Audience []string
	Active   bool
}

// TokenValidator validates an opaque or JWT bearer token. Implementations may
// call an introspection endpoint, verify a JWT against a JWKS, or match static
// tokens. It is pluggable so no identity provider is hardcoded.
type TokenValidator interface {
	Validate(ctx context.Context, token string) (*TokenInfo, error)
}

// ErrInvalidToken is returned by validators when a token is not acceptable.
var ErrInvalidToken = errors.New("invalid token")

// staticTokenValidator validates opaque tokens from a configured map. For
// development and tests only.
type staticTokenValidator struct {
	tokens   map[string]string // token -> subject
	audience string
}

// NewStaticTokenValidator builds a development validator over opaque tokens.
func NewStaticTokenValidator(tokens map[string]string, audience string) TokenValidator {
	cp := make(map[string]string, len(tokens))
	for k, v := range tokens {
		cp[k] = v
	}
	return &staticTokenValidator{tokens: cp, audience: audience}
}

func (v *staticTokenValidator) Validate(_ context.Context, token string) (*TokenInfo, error) {
	subject, ok := v.tokens[token]
	if !ok {
		return nil, ErrInvalidToken
	}
	info := &TokenInfo{Subject: subject, Active: true}
	if v.audience != "" {
		info.Audience = []string{v.audience}
	}
	return info, nil
}

// denyAllValidator rejects every token. It is the fail-closed default used when
// OAuth is enabled but no validator has been wired, so turning auth on can never
// silently allow unauthenticated access.
type denyAllValidator struct{}

func (denyAllValidator) Validate(_ context.Context, _ string) (*TokenInfo, error) {
	return nil, fmt.Errorf("%w: no token validator configured", ErrInvalidToken)
}

// bearerToken extracts a bearer token from the Authorization header.
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", false
	}
	const prefix = "Bearer "
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(h[len(prefix):]), true
}

// resourceMetadataURL returns the absolute URL of this server's
// protected-resource metadata, used in the WWW-Authenticate challenge.
func (s *Server) resourceMetadataURL(r *http.Request) string {
	if s.cfg.OAuth.ResourceURI != "" {
		return strings.TrimRight(s.cfg.OAuth.ResourceURI, "/") + WellKnownProtectedResource
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + WellKnownProtectedResource
}

// writeUnauthorized emits a 401 with an RFC 9728 WWW-Authenticate challenge that
// points the client at the protected-resource metadata document.
func (s *Server) writeUnauthorized(w http.ResponseWriter, r *http.Request, detail string) {
	challenge := fmt.Sprintf(`Bearer resource_metadata=%q`, s.resourceMetadataURL(r))
	if detail != "" {
		challenge += fmt.Sprintf(`, error="invalid_token", error_description=%q`, detail)
	}
	w.Header().Set("WWW-Authenticate", challenge)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

// audienceMatches reports whether the token's audience satisfies the configured
// resource binding (RFC 8707). When no audience is configured, any token passes.
func (s *Server) audienceMatches(info *TokenInfo) bool {
	want := s.cfg.OAuth.Audience
	if want == "" {
		want = s.cfg.OAuth.ResourceURI
	}
	if want == "" || len(info.Audience) == 0 {
		return true
	}
	for _, a := range info.Audience {
		if a == want {
			return true
		}
	}
	return false
}

// authorize runs the bearer-token check. It returns true when the request may
// proceed; otherwise it has already written the 401 response.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) bool {
	if !s.cfg.OAuth.Enabled {
		return true
	}

	token, ok := bearerToken(r)
	if !ok {
		s.writeUnauthorized(w, r, "missing bearer token")
		return false
	}

	info, err := s.validator.Validate(r.Context(), token)
	if err != nil || info == nil || !info.Active {
		s.writeUnauthorized(w, r, "token rejected")
		return false
	}
	if !s.audienceMatches(info) {
		s.writeUnauthorized(w, r, "token audience mismatch")
		return false
	}
	return true
}

// handleProtectedResourceMetadata serves the RFC 9728 metadata document.
func (s *Server) handleProtectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	resource := s.cfg.OAuth.ResourceURI
	if resource == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		resource = scheme + "://" + r.Host
	}
	doc := map[string]any{
		"resource":                 resource,
		"authorization_servers":    s.cfg.OAuth.AuthorizationServers,
		"bearer_methods_supported": []string{"header"},
	}
	if len(s.cfg.OAuth.ScopesSupported) > 0 {
		doc["scopes_supported"] = s.cfg.OAuth.ScopesSupported
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(doc)
}
