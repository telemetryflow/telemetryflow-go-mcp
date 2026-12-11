// Package server contains the MCP server implementation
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

package server

import (
	"encoding/json"
	"fmt"
	"sync"

	vo "github.com/telemetryflow/telemetryflow-go-mcp/internal/domain/valueobjects"
)

// encodeJSONLine marshals v and appends a trailing newline, matching the
// newline-delimited framing used by the stdio transport.
func encodeJSONLine(v interface{}) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// notifyWriteMu serializes concurrent outbound notification writes to the
// transport writer. A dedicated mutex (rather than Server.mu) is used on
// purpose: request handlers hold Server.mu.RLock while they run, so emitting a
// notification under Server.mu would deadlock a handler that triggers one.
//
// Seam: ordinary JSON-RPC responses are written from the single stdio serve
// goroutine (sendResponse) and notifications in this design are emitted
// synchronously within that same goroutine, so responses never race
// notifications. This mutex additionally protects notification-vs-notification
// writes should a future async source emit from another goroutine.
var notifyWriteMu sync.Mutex

// emitNotification marshals and writes a JSON-RPC 2.0 notification to the
// client. Notifications carry no id and expect no response.
func (s *Server) emitNotification(method vo.MCPMethod, params interface{}) error {
	msg := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  method.String(),
	}
	if params != nil {
		msg["params"] = params
	}

	data, err := encodeJSONLine(msg)
	if err != nil {
		return fmt.Errorf("marshal notification %q: %w", method.String(), err)
	}

	notifyWriteMu.Lock()
	defer notifyWriteMu.Unlock()

	if _, err := s.writer.Write(data); err != nil {
		return fmt.Errorf("write notification %q: %w", method.String(), err)
	}
	s.logger.Debug().Str("notification", method.String()).Msg("Sent notification")
	return nil
}

// NotifyToolsListChanged tells the client the tool list changed. Call this from
// any path that registers or unregisters a tool during a live session.
func (s *Server) NotifyToolsListChanged() error {
	return s.emitNotification(vo.MethodNotificationsToolsListChanged, nil)
}

// NotifyPromptsListChanged tells the client the prompt list changed. Call this
// from any path that registers or unregisters a prompt during a live session.
func (s *Server) NotifyPromptsListChanged() error {
	return s.emitNotification(vo.MethodNotificationsPromptsListChanged, nil)
}

// NotifyResourcesListChanged tells the client the resource list changed. Call
// this from any path that registers or unregisters a resource during a live
// session.
func (s *Server) NotifyResourcesListChanged() error {
	return s.emitNotification(vo.MethodNotificationsResourcesListChanged, nil)
}

// NotifyResourceUpdated emits notifications/resources/updated for a resource,
// but only when the current session is actually subscribed to that URI (per the
// MCP resources.subscribe contract). If there is no session or no subscription
// it is a no-op and returns nil.
func (s *Server) NotifyResourceUpdated(uri string) error {
	s.mu.RLock()
	session := s.currentSession
	s.mu.RUnlock()

	if session == nil || !session.IsSubscribed(uri) {
		return nil
	}

	return s.emitNotification(vo.MethodNotificationsResourcesUpdated, map[string]interface{}{
		"uri": uri,
	})
}
