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
	"context"
	"encoding/json"

	vo "github.com/telemetryflow/telemetryflow-go-mcp/internal/domain/valueobjects"
)

// ResourceSubscribeParams represents resources/subscribe and
// resources/unsubscribe request parameters.
type ResourceSubscribeParams struct {
	URI string `json:"uri"`
}

// handleResourcesSubscribe handles the resources/subscribe request. On success
// the client will receive notifications/resources/updated for this URI whenever
// the server calls NotifyResourceUpdated for it.
func (s *Server) handleResourcesSubscribe(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var p ResourceSubscribeParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &MCPError{Code: vo.ErrorCodeInvalidParams, Message: "Invalid params"}
	}
	if p.URI == "" {
		return nil, &MCPError{Code: vo.ErrorCodeInvalidParams, Message: "uri is required"}
	}

	s.mu.RLock()
	session := s.currentSession
	s.mu.RUnlock()

	if session == nil {
		return nil, &MCPError{Code: vo.ErrorCodeInternalError, Message: "Session not initialized"}
	}

	if err := session.SubscribeResource(p.URI); err != nil {
		return nil, &MCPError{Code: vo.ErrorCodeInvalidRequest, Message: err.Error()}
	}

	return map[string]interface{}{}, nil
}

// handleResourcesUnsubscribe handles the resources/unsubscribe request.
func (s *Server) handleResourcesUnsubscribe(ctx context.Context, params json.RawMessage) (interface{}, error) {
	var p ResourceSubscribeParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &MCPError{Code: vo.ErrorCodeInvalidParams, Message: "Invalid params"}
	}
	if p.URI == "" {
		return nil, &MCPError{Code: vo.ErrorCodeInvalidParams, Message: "uri is required"}
	}

	s.mu.RLock()
	session := s.currentSession
	s.mu.RUnlock()

	if session == nil {
		return nil, &MCPError{Code: vo.ErrorCodeInternalError, Message: "Session not initialized"}
	}

	session.UnsubscribeResource(p.URI)

	return map[string]interface{}{}, nil
}
