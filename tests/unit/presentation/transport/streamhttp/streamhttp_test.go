// TelemetryFlow GO MCP Server - AI-Powered Observability & Incident Response Management (IRM) Platform
// Copyright (c) 2024-2026 Telemetri Data Indonesia. All rights reserved.
// Open Source Software built by Telemetri Data Indonesia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.

package streamhttp_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/telemetryflow/telemetryflow-go-mcp/internal/presentation/transport/streamhttp"
)

// echoHandler returns a fixed JSON-RPC result for requests and nil for
// notifications (mirrors how server.handleRequest behaves).
func echoHandler(_ context.Context, msg []byte) ([]byte, error) {
	if strings.Contains(string(msg), `"id"`) {
		return []byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`), nil
	}
	return nil, nil // notification
}

func newServer(t *testing.T, cfg streamhttp.Config) *httptest.Server {
	t.Helper()
	s := streamhttp.New(cfg, zerolog.Nop(), echoHandler)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func post(t *testing.T, ts *httptest.Server, body string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := ts.Client().Do(req)
	require.NoError(t, err)
	return resp
}

func TestPostInitializeReturnsSessionAndJSON(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})
	resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, nil)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	assert.NotEmpty(t, resp.Header.Get(streamhttp.SessionHeader), "initialize must mint a session id")

	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), `"result"`)
}

func TestPostNotificationReturns202(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})
	resp := post(t, ts, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusAccepted, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Empty(t, strings.TrimSpace(string(body)))
}

func TestPostUnknownSessionIs404(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})
	resp := post(t, ts, `{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		map[string]string{streamhttp.SessionHeader: "does-not-exist"})
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestSessionLifecycleInitThenUseThenDelete(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})

	// initialize -> get session id
	initResp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, nil)
	sid := initResp.Header.Get(streamhttp.SessionHeader)
	_ = initResp.Body.Close()
	require.NotEmpty(t, sid)

	// subsequent request with the session id succeeds
	useResp := post(t, ts, `{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		map[string]string{streamhttp.SessionHeader: sid})
	assert.Equal(t, http.StatusOK, useResp.StatusCode)
	_ = useResp.Body.Close()

	// DELETE terminates the session
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/mcp", nil)
	delReq.Header.Set(streamhttp.SessionHeader, sid)
	delResp, err := ts.Client().Do(delReq)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNoContent, delResp.StatusCode)
	_ = delResp.Body.Close()

	// session is now gone
	goneResp := post(t, ts, `{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		map[string]string{streamhttp.SessionHeader: sid})
	assert.Equal(t, http.StatusNotFound, goneResp.StatusCode)
	_ = goneResp.Body.Close()
}

func TestDeleteWithoutHeaderIs400(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})
	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/mcp", nil)
	resp, err := ts.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestParseErrorReturns400JSONRPC(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})
	resp := post(t, ts, `{not json`, nil)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), "-32700")
}

func TestMethodNotAllowed(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/mcp", nil)
	resp, err := ts.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
}

func TestOriginValidation(t *testing.T) {
	t.Run("cross-origin rejected by default", func(t *testing.T) {
		ts := newServer(t, streamhttp.Config{})
		resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
			map[string]string{"Origin": "https://evil.example.com"})
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("loopback origin allowed", func(t *testing.T) {
		ts := newServer(t, streamhttp.Config{})
		resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
			map[string]string{"Origin": "http://localhost:3000"})
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("wildcard allowlist allows any origin", func(t *testing.T) {
		ts := newServer(t, streamhttp.Config{AllowedOrigins: []string{"*"}})
		resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
			map[string]string{"Origin": "https://app.example.com"})
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

func TestPreferSSEResponse(t *testing.T) {
	ts := newServer(t, streamhttp.Config{})
	resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		map[string]string{"Accept": "text/event-stream"})
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), "event: message")
	assert.Contains(t, string(body), `"result"`)
}

func TestOAuthEnabled(t *testing.T) {
	cfg := streamhttp.Config{
		OAuth: streamhttp.OAuthConfig{
			Enabled:              true,
			ResourceURI:          "https://mcp.example.com",
			AuthorizationServers: []string{"https://auth.example.com"},
			StaticTokens:         map[string]string{"good-token": "alice"},
		},
	}

	t.Run("missing token -> 401 with challenge", func(t *testing.T) {
		ts := newServer(t, cfg)
		resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil)
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		assert.Contains(t, resp.Header.Get("WWW-Authenticate"), "resource_metadata=")
	})

	t.Run("invalid token -> 401", func(t *testing.T) {
		ts := newServer(t, cfg)
		resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
			map[string]string{"Authorization": "Bearer nope"})
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("valid token -> 200", func(t *testing.T) {
		ts := newServer(t, cfg)
		resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
			map[string]string{"Authorization": "Bearer good-token"})
		defer func() { _ = resp.Body.Close() }()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

func TestOAuthEnabledWithoutValidatorFailsClosed(t *testing.T) {
	// OAuth on but no static tokens and no custom validator => deny all.
	ts := newServer(t, streamhttp.Config{OAuth: streamhttp.OAuthConfig{Enabled: true}})
	resp := post(t, ts, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		map[string]string{"Authorization": "Bearer anything"})
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestAudienceMismatchRejected(t *testing.T) {
	cfg := streamhttp.Config{
		OAuth: streamhttp.OAuthConfig{
			Enabled:      true,
			Audience:     "https://other.example.com",
			StaticTokens: map[string]string{"tok": "bob"},
		},
	}
	// A custom validator returning a token whose audience does not match the
	// configured resource binding must be rejected (RFC 8707).
	s := streamhttp.New(cfg, zerolog.Nop(), echoHandler)
	s.SetTokenValidator(fixedValidator{info: &streamhttp.TokenInfo{
		Subject: "bob", Active: true, Audience: []string{"https://wrong.example.com"},
	}})
	ts2 := httptest.NewServer(s.Handler())
	defer ts2.Close()

	req, _ := http.NewRequest(http.MethodPost, ts2.URL+"/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

type fixedValidator struct{ info *streamhttp.TokenInfo }

func (f fixedValidator) Validate(_ context.Context, _ string) (*streamhttp.TokenInfo, error) {
	return f.info, nil
}

func TestProtectedResourceMetadata(t *testing.T) {
	cfg := streamhttp.Config{OAuth: streamhttp.OAuthConfig{
		Enabled:              true,
		ResourceURI:          "https://mcp.example.com",
		AuthorizationServers: []string{"https://auth.example.com"},
		ScopesSupported:      []string{"mcp"},
	}}
	ts := newServer(t, cfg)
	resp, err := ts.Client().Get(ts.URL + streamhttp.WellKnownProtectedResource)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), `"resource"`)
	assert.Contains(t, string(body), "https://auth.example.com")
}

func TestGetStreamDisabledReturns405(t *testing.T) {
	ts := newServer(t, streamhttp.Config{EnableGETStream: false})
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/mcp", nil)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := ts.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
}

func TestGetStreamEnabledOpensSSE(t *testing.T) {
	ts := newServer(t, streamhttp.Config{EnableGETStream: true})

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/mcp", nil)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := ts.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
	// Let the context cancel the long-lived stream; no assertion on body needed.
}
