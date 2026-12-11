// Package entities contains domain entities for the TelemetryFlow GO MCP service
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

package entities

import (
	"encoding/json"
	"time"

	vo "github.com/telemetryflow/telemetryflow-go-mcp/internal/domain/valueobjects"
)

// Tool represents an MCP tool entity
type Tool struct {
	name         vo.ToolName
	title        string
	description  vo.ToolDescription
	inputSchema  *JSONSchema
	outputSchema *JSONSchema
	annotations  *ToolAnnotations
	meta         map[string]interface{}
	handler      ToolHandler
	category     string
	tags         []string
	isEnabled    bool
	rateLimit    *RateLimit
	timeout      time.Duration
	createdAt    time.Time
	updatedAt    time.Time
	metadata     map[string]interface{}
}

// ToolAnnotations carries MCP tool behavior hints (spec 2025-03-26). The hint
// fields are pointers so an unset hint is omitted rather than sent as false.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// EmbeddedResource is the contents of an embedded resource returned inline in a
// tool result (MCP `type: "resource"`).
type EmbeddedResource struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// ToolHandler is the function signature for tool execution
type ToolHandler func(input map[string]interface{}) (*ToolResult, error)

// JSONSchema represents a JSON Schema for tool input validation
type JSONSchema struct {
	Type                 string                 `json:"type"`
	Properties           map[string]*JSONSchema `json:"properties,omitempty"`
	Required             []string               `json:"required,omitempty"`
	Items                *JSONSchema            `json:"items,omitempty"`
	Description          string                 `json:"description,omitempty"`
	Default              interface{}            `json:"default,omitempty"`
	Enum                 []interface{}          `json:"enum,omitempty"`
	Minimum              *float64               `json:"minimum,omitempty"`
	Maximum              *float64               `json:"maximum,omitempty"`
	MinLength            *int                   `json:"minLength,omitempty"`
	MaxLength            *int                   `json:"maxLength,omitempty"`
	Pattern              string                 `json:"pattern,omitempty"`
	Format               string                 `json:"format,omitempty"`
	AdditionalProperties *bool                  `json:"additionalProperties,omitempty"`
}

// ToolResult represents the result of a tool execution
type ToolResult struct {
	Content []ToolResultContent `json:"content"`
	IsError bool                `json:"isError,omitempty"`
	// StructuredContent is the optional structured (JSON) output validated
	// against the tool's outputSchema (MCP spec 2025-06-18).
	StructuredContent interface{} `json:"structuredContent,omitempty"`
	// Meta is an optional `_meta` passthrough (MCP spec 2025-06-18).
	Meta map[string]interface{} `json:"_meta,omitempty"`
}

// ToolResultContent represents content in a tool result. Valid MCP types are
// "text", "image", "audio", "resource_link" and "resource".
type ToolResultContent struct {
	Type        string                 `json:"type"`
	Text        string                 `json:"text,omitempty"`
	Data        string                 `json:"data,omitempty"`        // base64 for image/audio
	MimeType    string                 `json:"mimeType,omitempty"`    // image/audio/resource_link
	URI         string                 `json:"uri,omitempty"`         // resource_link target
	Name        string                 `json:"name,omitempty"`        // resource_link programmatic name
	Title       string                 `json:"title,omitempty"`       // resource_link display name
	Description string                 `json:"description,omitempty"` // resource_link description
	Resource    *EmbeddedResource      `json:"resource,omitempty"`    // embedded resource contents
	Meta        map[string]interface{} `json:"_meta,omitempty"`
}

// RateLimit represents rate limiting configuration for a tool
type RateLimit struct {
	RequestsPerMinute int
	RequestsPerHour   int
	RequestsPerDay    int
}

// NewTool creates a new Tool entity
func NewTool(name vo.ToolName, description vo.ToolDescription, inputSchema *JSONSchema) (*Tool, error) {
	now := time.Now().UTC()
	return &Tool{
		name:        name,
		description: description,
		inputSchema: inputSchema,
		isEnabled:   true,
		timeout:     30 * time.Second, // Default timeout
		createdAt:   now,
		updatedAt:   now,
		meta:        make(map[string]interface{}),
		metadata:    make(map[string]interface{}),
	}, nil
}

// Title returns the human-facing display title (falls back to name when unset).
func (t *Tool) Title() string {
	return t.title
}

// SetTitle sets the human-facing display title.
func (t *Tool) SetTitle(title string) {
	t.title = title
	t.updatedAt = time.Now().UTC()
}

// OutputSchema returns the tool output schema (may be nil).
func (t *Tool) OutputSchema() *JSONSchema {
	return t.outputSchema
}

// SetOutputSchema sets the tool output schema.
func (t *Tool) SetOutputSchema(schema *JSONSchema) {
	t.outputSchema = schema
	t.updatedAt = time.Now().UTC()
}

// Annotations returns the tool behavior annotations (may be nil).
func (t *Tool) Annotations() *ToolAnnotations {
	return t.annotations
}

// SetAnnotations sets the tool behavior annotations.
func (t *Tool) SetAnnotations(annotations *ToolAnnotations) {
	t.annotations = annotations
	t.updatedAt = time.Now().UTC()
}

// Meta returns the `_meta` passthrough map.
func (t *Tool) Meta() map[string]interface{} {
	return t.meta
}

// SetMeta sets a `_meta` key/value.
func (t *Tool) SetMeta(key string, value interface{}) {
	if t.meta == nil {
		t.meta = make(map[string]interface{})
	}
	t.meta[key] = value
	t.updatedAt = time.Now().UTC()
}

// Name returns the tool name
func (t *Tool) Name() vo.ToolName {
	return t.name
}

// Description returns the tool description
func (t *Tool) Description() vo.ToolDescription {
	return t.description
}

// InputSchema returns the tool input schema
func (t *Tool) InputSchema() *JSONSchema {
	return t.inputSchema
}

// Handler returns the tool handler
func (t *Tool) Handler() ToolHandler {
	return t.handler
}

// SetHandler sets the tool handler
func (t *Tool) SetHandler(handler ToolHandler) {
	t.handler = handler
	t.updatedAt = time.Now().UTC()
}

// Category returns the tool category
func (t *Tool) Category() string {
	return t.category
}

// SetCategory sets the tool category
func (t *Tool) SetCategory(category string) {
	t.category = category
	t.updatedAt = time.Now().UTC()
}

// Tags returns the tool tags
func (t *Tool) Tags() []string {
	return t.tags
}

// SetTags sets the tool tags
func (t *Tool) SetTags(tags []string) {
	t.tags = tags
	t.updatedAt = time.Now().UTC()
}

// AddTag adds a tag to the tool
func (t *Tool) AddTag(tag string) {
	t.tags = append(t.tags, tag)
	t.updatedAt = time.Now().UTC()
}

// IsEnabled returns whether the tool is enabled
func (t *Tool) IsEnabled() bool {
	return t.isEnabled
}

// Enable enables the tool
func (t *Tool) Enable() {
	t.isEnabled = true
	t.updatedAt = time.Now().UTC()
}

// Disable disables the tool
func (t *Tool) Disable() {
	t.isEnabled = false
	t.updatedAt = time.Now().UTC()
}

// RateLimitConfig returns the rate limit configuration
func (t *Tool) RateLimitConfig() *RateLimit {
	return t.rateLimit
}

// SetRateLimit sets the rate limit configuration
func (t *Tool) SetRateLimit(limit *RateLimit) {
	t.rateLimit = limit
	t.updatedAt = time.Now().UTC()
}

// Timeout returns the tool timeout
func (t *Tool) Timeout() time.Duration {
	return t.timeout
}

// SetTimeout sets the tool timeout
func (t *Tool) SetTimeout(timeout time.Duration) {
	t.timeout = timeout
	t.updatedAt = time.Now().UTC()
}

// CreatedAt returns the creation timestamp
func (t *Tool) CreatedAt() time.Time {
	return t.createdAt
}

// UpdatedAt returns the last update timestamp
func (t *Tool) UpdatedAt() time.Time {
	return t.updatedAt
}

// Metadata returns the tool metadata
func (t *Tool) Metadata() map[string]interface{} {
	return t.metadata
}

// SetMetadata sets a metadata value
func (t *Tool) SetMetadata(key string, value interface{}) {
	t.metadata[key] = value
	t.updatedAt = time.Now().UTC()
}

// Execute executes the tool with the given input
func (t *Tool) Execute(input map[string]interface{}) (*ToolResult, error) {
	if t.handler == nil {
		return &ToolResult{
			Content: []ToolResultContent{{Type: "text", Text: "Tool handler not configured"}},
			IsError: true,
		}, nil
	}
	return t.handler(input)
}

// ToMCPTool converts the tool to MCP format
func (t *Tool) ToMCPTool() map[string]interface{} {
	result := map[string]interface{}{
		"name":        t.name.String(),
		"description": t.description.String(),
	}
	if t.title != "" {
		result["title"] = t.title
	}
	if t.inputSchema != nil {
		result["inputSchema"] = t.inputSchema
	}
	if t.outputSchema != nil {
		result["outputSchema"] = t.outputSchema
	}
	if t.annotations != nil {
		result["annotations"] = t.annotations
	}
	if len(t.meta) > 0 {
		result["_meta"] = t.meta
	}
	return result
}

// ToJSON returns the tool as JSON bytes
func (t *Tool) ToJSON() ([]byte, error) {
	return json.Marshal(t.ToMCPTool())
}

// NewTextToolResult creates a text tool result
func NewTextToolResult(text string) *ToolResult {
	return &ToolResult{
		Content: []ToolResultContent{
			{Type: "text", Text: text},
		},
	}
}

// NewErrorToolResult creates an error tool result
func NewErrorToolResult(err error) *ToolResult {
	return &ToolResult{
		Content: []ToolResultContent{
			{Type: "text", Text: err.Error()},
		},
		IsError: true,
	}
}

// NewImageToolResult creates an image tool result
func NewImageToolResult(data, mimeType string) *ToolResult {
	return &ToolResult{
		Content: []ToolResultContent{
			{Type: "image", Data: data, MimeType: mimeType},
		},
	}
}

// NewResourceToolResult creates an embedded-resource tool result (MCP
// `type: "resource"` with nested resource contents).
func NewResourceToolResult(uri, text, mimeType string) *ToolResult {
	return &ToolResult{
		Content: []ToolResultContent{
			{Type: "resource", Resource: &EmbeddedResource{URI: uri, Text: text, MimeType: mimeType}},
		},
	}
}

// NewAudioToolResult creates an audio tool result (MCP spec 2025-03-26).
func NewAudioToolResult(data, mimeType string) *ToolResult {
	return &ToolResult{
		Content: []ToolResultContent{
			{Type: "audio", Data: data, MimeType: mimeType},
		},
	}
}

// NewResourceLinkToolResult creates a resource_link tool result (MCP spec
// 2025-06-18) that references a resource by URI without inlining its contents.
func NewResourceLinkToolResult(uri, name, mimeType string) *ToolResult {
	return &ToolResult{
		Content: []ToolResultContent{
			{Type: "resource_link", URI: uri, Name: name, MimeType: mimeType},
		},
	}
}

// NewStructuredToolResult creates a tool result carrying both a human-readable
// text block and machine-readable structured content (MCP spec 2025-06-18).
func NewStructuredToolResult(text string, structured interface{}) *ToolResult {
	return &ToolResult{
		Content: []ToolResultContent{
			{Type: "text", Text: text},
		},
		StructuredContent: structured,
	}
}
