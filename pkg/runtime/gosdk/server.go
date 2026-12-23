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

// Package gosdk provides an adapter from modelcontextprotocol/go-sdk to
// the runtime.MCPServer interface.
package gosdk

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/internal/filetype"
)

type server struct {
	s *mcp.Server
}

// Wrap returns a runtime.MCPServer backed by a go-sdk Server.
func Wrap(s *mcp.Server) runtime.MCPServer {
	return &server{s: s}
}

// NewServer creates a new go-sdk Server and returns it alongside the
// runtime.MCPServer adapter. Callers use the raw *mcp.Server for
// transport setup (e.g. s.Run with mcp.NewStdioTransport()) and the
// adapter for tool registration.
func NewServer(name, version string) (*mcp.Server, runtime.MCPServer) {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    name,
		Version: version,
	}, nil)
	return s, Wrap(s)
}

func (w *server) AddTool(tool runtime.Tool, handler runtime.ToolHandler) {
	mcpTool := &mcp.Tool{
		Name:        tool.Name,
		Description: tool.Description,
		// InputSchema/OutputSchema accept any JSON-marshalable value; json.RawMessage works.
		InputSchema: json.RawMessage(tool.RawInputSchema),
	}
	if len(tool.RawOutputSchema) > 0 {
		mcpTool.OutputSchema = json.RawMessage(tool.RawOutputSchema)
	}
	if a := tool.Annotations; a != nil {
		// go-sdk has plain bools for these two hints, so an explicit false
		// is dropped; that equals the MCP default.
		mcpTool.Annotations = &mcp.ToolAnnotations{
			Title:           a.Title,
			ReadOnlyHint:    a.ReadOnlyHint != nil && *a.ReadOnlyHint,
			DestructiveHint: a.DestructiveHint,
			IdempotentHint:  a.IdempotentHint != nil && *a.IdempotentHint,
			OpenWorldHint:   a.OpenWorldHint,
		}
	}

	w.s.AddTool(mcpTool, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]any
		if len(request.Params.Arguments) > 0 {
			if err := json.Unmarshal(request.Params.Arguments, &args); err != nil {
				return nil, err
			}
		}
		if args == nil {
			args = make(map[string]any)
		}
		result, err := handler(ctx, &runtime.CallToolRequest{
			Arguments: args,
		})
		if err != nil {
			return nil, err
		}
		return ToCallToolResult(result)
	})
}

// ToCallToolResult converts result to its go-sdk form, for callers that run a
// runtime.ToolHandler themselves. It fails on a file that can't be sent,
// and returns nil for a nil result.
func ToCallToolResult(result *runtime.CallToolResult) (*mcp.CallToolResult, error) {
	if result == nil {
		return nil, nil
	}
	content := []mcp.Content{&mcp.TextContent{Text: result.Text}}
	for _, file := range result.Files {
		block, err := fileContent(file)
		if err != nil {
			return nil, err
		}
		content = append(content, block)
	}
	return &mcp.CallToolResult{
		Content:           content,
		StructuredContent: result.StructuredContent,
		IsError:           result.IsError,
	}, nil
}

func fileContent(file runtime.File) (mcp.Content, error) {
	kind, mimeType, err := filetype.Classify(file)
	if err != nil {
		return nil, err
	}
	data := bytes.Clone(file.Data)
	switch kind {
	case filetype.Image:
		return &mcp.ImageContent{MIMEType: mimeType, Data: data}, nil
	case filetype.Audio:
		return &mcp.AudioContent{MIMEType: mimeType, Data: data}, nil
	default:
		return &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: file.URI, MIMEType: mimeType, Blob: data}}, nil
	}
}
