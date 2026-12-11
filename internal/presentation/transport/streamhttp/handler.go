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
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// rpcEnvelope is a minimal view of a JSON-RPC message used to classify it.
type rpcEnvelope struct {
	Method string          `json:"method"`
	ID     json.RawMessage `json:"id"`
}

func (e rpcEnvelope) isRequest() bool    { return e.Method != "" && len(e.ID) > 0 }
func (e rpcEnvelope) isInitialize() bool { return e.Method == "initialize" }

// handleMCP is the single MCP endpoint handling POST/GET/DELETE.
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if !s.originAllowed(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	if !s.authorize(w, r) {
		return // 401 already written
	}

	switch r.Method {
	case http.MethodPost:
		s.handlePost(w, r)
	case http.MethodGet:
		s.handleGetStream(w, r)
	case http.MethodDelete:
		s.handleDelete(w, r)
	default:
		w.Header().Set("Allow", "POST, GET, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// handlePost processes a single JSON-RPC message posted by the client.
func (s *Server) handlePost(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes))
	if err != nil {
		http.Error(w, "request body too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}

	var env rpcEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		writeJSONRPCParseError(w)
		return
	}

	// Session validation: a client that was issued a session id must present it;
	// an unknown id is rejected (404) so stale sessions fail fast.
	sessionID := r.Header.Get(SessionHeader)
	if sessionID != "" {
		if _, ok := s.sessions.get(sessionID); !ok {
			http.Error(w, "unknown or expired session", http.StatusNotFound)
			return
		}
	}

	// Notifications and client responses yield no reply.
	if !env.isRequest() {
		if _, err := s.handler(r.Context(), body); err != nil {
			s.logger.Error().Err(err).Msg("handler error on notification")
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}

	respBytes, err := s.handler(r.Context(), body)
	if err != nil {
		s.logger.Error().Err(err).Msg("handler error")
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// On initialize, mint a transport session and advertise it.
	if env.isInitialize() {
		sess := s.sessions.create()
		w.Header().Set(SessionHeader, sess.id)
	} else if sessionID != "" {
		w.Header().Set(SessionHeader, sessionID)
	}

	if respBytes == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// Choose the response content type. Per spec the server MAY reply with a
	// single JSON object or an SSE stream; we prefer JSON unless the client
	// explicitly only accepts text/event-stream.
	if preferSSE(r) {
		s.writeSSEMessage(w, respBytes)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(respBytes)
}

// handleGetStream opens a server->client SSE stream for the session.
func (s *Server) handleGetStream(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.EnableGETStream {
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "server-initiated stream not supported", http.StatusMethodNotAllowed)
		return
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		http.Error(w, "Accept: text/event-stream required", http.StatusNotAcceptable)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	var sess *httpSession
	if id := r.Header.Get(SessionHeader); id != "" {
		s, found := s.sessions.get(id)
		if !found {
			http.Error(w, "unknown or expired session", http.StatusNotFound)
			return
		}
		sess = s
	}

	setSSEHeaders(w)
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, open := <-sessionEvents(sess):
			if !open {
				return
			}
			writeSSEEvent(w, msg)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = io.WriteString(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// handleDelete terminates a session (explicit client teardown).
func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get(SessionHeader)
	if id == "" {
		http.Error(w, "Mcp-Session-Id header required", http.StatusBadRequest)
		return
	}
	if !s.sessions.delete(id) {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sessionEvents returns a receive channel for a session, or a nil (forever
// blocking) channel when there is no session, so the select only relies on
// context cancellation and keepalive.
func sessionEvents(sess *httpSession) <-chan []byte {
	if sess == nil {
		return nil
	}
	return sess.events
}

func preferSSE(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	if !strings.Contains(accept, "text/event-stream") {
		return false
	}
	// Prefer SSE only when JSON is not also acceptable.
	return !strings.Contains(accept, "application/json") && !strings.Contains(accept, "*/*")
}

func setSSEHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
}

func (s *Server) writeSSEMessage(w http.ResponseWriter, payload []byte) {
	setSSEHeaders(w)
	w.WriteHeader(http.StatusOK)
	writeSSEEvent(w, payload)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func writeSSEEvent(w io.Writer, payload []byte) {
	_, _ = io.WriteString(w, "event: message\ndata: ")
	_, _ = w.Write(payload)
	_, _ = io.WriteString(w, "\n\n")
}

func writeJSONRPCParseError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error"}}`)
}
