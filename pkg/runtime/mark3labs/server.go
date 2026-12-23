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

// Package mark3labs provides an adapter from mark3labs/mcp-go to the
// runtime.MCPServer interface.
package mark3labs

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/internal/filetype"
)

type server struct {
	s *mcpserver.MCPServer
}

// Wrap returns a runtime.MCPServer backed by a mark3labs MCPServer.
func Wrap(s *mcpserver.MCPServer) runtime.MCPServer {
	return &server{s: s}
}

// NewServer creates a new mark3labs MCPServer and returns it alongside
// the runtime.MCPServer adapter. Callers use the raw *mcpserver.MCPServer
// for transport setup (e.g. server.ServeStdio) and the adapter for
// tool registration.
func NewServer(name, version string, opts ...mcpserver.ServerOption) (*mcpserver.MCPServer, runtime.MCPServer) {
	s := mcpserver.NewMCPServer(name, version, opts...)
	return s, Wrap(s)
}

func (w *server) AddTool(tool runtime.Tool, handler runtime.ToolHandler) {
	mcpTool := mcp.Tool{
		Name:            tool.Name,
		Description:     tool.Description,
		RawInputSchema:  json.RawMessage(tool.RawInputSchema),
		RawOutputSchema: json.RawMessage(tool.RawOutputSchema),
	}
	if a := tool.Annotations; a != nil {
		mcpTool.Annotations = mcp.ToolAnnotation{
			Title:           a.Title,
			ReadOnlyHint:    a.ReadOnlyHint,
			DestructiveHint: a.DestructiveHint,
			IdempotentHint:  a.IdempotentHint,
			OpenWorldHint:   a.OpenWorldHint,
		}
	}
	w.s.AddTool(mcpTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		result, err := handler(ctx, &runtime.CallToolRequest{
			Arguments: request.GetArguments(),
		})
		if err != nil {
			return nil, err
		}
		if result == nil {
			return nil, nil
		}
		mcpResult := mcp.NewToolResultText(result.Text)
		if result.IsError {
			mcpResult = mcp.NewToolResultError(result.Text)
		} else {
			mcpResult.StructuredContent = result.StructuredContent
		}
		for _, file := range result.Files {
			block, err := fileContent(file)
			if err != nil {
				return nil, err
			}
			mcpResult.Content = append(mcpResult.Content, block)
		}
		return mcpResult, nil
	})
}

func fileContent(file runtime.File) (mcp.Content, error) {
	kind, mimeType, err := filetype.Classify(file)
	if err != nil {
		return nil, err
	}
	data := base64.StdEncoding.EncodeToString(file.Data)
	switch kind {
	case filetype.Image:
		return mcp.NewImageContent(data, mimeType), nil
	case filetype.Audio:
		return mcp.NewAudioContent(data, mimeType), nil
	default:
		return mcp.NewEmbeddedResource(mcp.BlobResourceContents{URI: file.URI, MIMEType: mimeType, Blob: data}), nil
	}
}
