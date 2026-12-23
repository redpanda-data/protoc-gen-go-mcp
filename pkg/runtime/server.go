// Copyright 2025 Redpanda Data, Inc.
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

package runtime

import (
	"context"
	"encoding/json"
)

// MCPServer is the abstraction that both mark3labs/mcp-go and
// modelcontextprotocol/go-sdk satisfy through thin adapter packages.
// Generated code and the dynamic registration path (gen.RegisterService)
// program against this interface so users can swap MCP libraries without
// regenerating.
type MCPServer interface {
	AddTool(tool Tool, handler ToolHandler)
}

// Tool describes an MCP tool independent of any MCP library.
type Tool struct {
	Name            string
	Description     string
	RawInputSchema  json.RawMessage
	RawOutputSchema json.RawMessage
	Annotations     *ToolAnnotations
}

// ToolAnnotations are hints about a tool's behavior, matching the MCP
// ToolAnnotations object. A nil hint is unset, so the client applies the
// MCP default (readOnly false, destructive true, idempotent false,
// openWorld true).
type ToolAnnotations struct {
	Title           string
	ReadOnlyHint    *bool
	DestructiveHint *bool
	IdempotentHint  *bool
	OpenWorldHint   *bool
}

// Bool returns a pointer to b, for setting ToolAnnotations hints.
func Bool(b bool) *bool {
	return &b
}

// ToolHandler is the callback invoked when an MCP client calls a tool.
type ToolHandler func(ctx context.Context, request *CallToolRequest) (*CallToolResult, error)

// CallToolRequest carries the decoded arguments from an MCP tool call.
type CallToolRequest struct {
	Arguments map[string]any
}

// CallToolResult is the response from a tool handler.
type CallToolResult struct {
	Text              string
	StructuredContent any
	IsError           bool
	// Files are sent after Text: images and audio as their own content blocks,
	// any other type as an embedded resource. A file that can't be sent fails the call.
	Files []File
}

// File is one file attached to a tool result.
type File struct {
	MIMEType string
	// Data is the raw file, not base64; the adapters encode it.
	Data []byte
	// URI identifies the file. MCP requires it unless the file is image or audio.
	URI string
}

// NewToolResultText creates a successful text result.
func NewToolResultText(text string) *CallToolResult {
	return &CallToolResult{Text: text}
}

// NewToolResultJSON creates a successful result that carries the same JSON
// payload as both unstructured text content (for backward compatibility) and
// structured content (matching the tool's output schema). The caller is
// responsible for passing JSON-encoded bytes; no validation is performed.
// The slice is copied into StructuredContent so callers may safely reuse
// the buffer afterwards.
func NewToolResultJSON(jsonBytes []byte) *CallToolResult {
	structured := append(json.RawMessage(nil), jsonBytes...)
	return &CallToolResult{
		Text:              string(jsonBytes),
		StructuredContent: structured,
	}
}

// NewToolResultError creates an error text result.
func NewToolResultError(text string) *CallToolResult {
	return &CallToolResult{Text: text, IsError: true}
}
