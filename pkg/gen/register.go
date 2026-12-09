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

package gen

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Handler is a function that handles an MCP tool call for a specific RPC method.
// It receives the unmarshaled proto request and returns a proto response.
// This is the interface users implement to handle tool calls dynamically.
type Handler func(ctx context.Context, method protoreflect.MethodDescriptor, req proto.Message) (proto.Message, error)

// NewMessage creates a new empty proto message for the given descriptor.
// Users must provide this because protoreflect descriptors alone can't instantiate messages.
type NewMessage func(descriptor protoreflect.MessageDescriptor) proto.Message

// DynamicNewMessage creates proto messages using dynamicpb. This is the default
// NewMessage implementation when none is provided. It works with any descriptor
// but the resulting messages are dynamic (not concrete Go types).
func DynamicNewMessage(md protoreflect.MessageDescriptor) proto.Message {
	return dynamicpb.NewMessage(md)
}

// RegisterServiceOptions controls how a service is registered as MCP tools.
type RegisterServiceOptions struct {
	// NamePrefix prepends prefix + "_" to every tool name.
	NamePrefix string

	// ExtraProperties adds additional properties to all tool schemas.
	ExtraProperties []runtime.ExtraProperty

	// ToolFilter, when non-nil, is consulted with the final tool name
	// (after NamePrefix is applied) and only tools for which it returns
	// true are registered.
	ToolFilter func(toolName string) bool

	// NewMessage creates new proto message instances from descriptors.
	// If nil, defaults to DynamicNewMessage (uses dynamicpb).
	NewMessage NewMessage

	// CommentProvider optionally returns the leading comment for an RPC method.
	// If nil, the tool description will be empty.
	CommentProvider func(method protoreflect.MethodDescriptor) string
}

// RegisterService dynamically registers all unary RPCs from a protobuf service
// descriptor as MCP tools. This is the reflection-based alternative to the
// static code generation approach.
//
// Unlike the generated code, this works at runtime with any service descriptor,
// making it suitable for proxy/gateway scenarios where you don't have the
// generated types at compile time.
func RegisterService(s runtime.MCPServer, sd protoreflect.ServiceDescriptor, handler Handler, opts RegisterServiceOptions) {
	if opts.NewMessage == nil {
		opts.NewMessage = DynamicNewMessage
	}
	schemaOpts := SchemaOptions{}
	seenNames := map[string]bool{}

	for i := 0; i < sd.Methods().Len(); i++ {
		method := sd.Methods().Get(i)

		// Skip streaming methods
		if method.IsStreamingClient() || method.IsStreamingServer() {
			continue
		}

		comment := ""
		if opts.CommentProvider != nil {
			comment = opts.CommentProvider(method)
		}

		// Resolve the tool name: the (mcp.v1.tool_name) option when set
		// and valid, else the derived form. A configured name that
		// collides with one already registered for this service falls
		// back to the derived form, and if a configured name on an
		// earlier method squatted on THIS method's derived name, a
		// numeric suffix de-collides — AddTool is never called twice
		// with the same name and nothing is silently dropped.
		toolName := ToolNameForMethod(method)
		if seenNames[toolName] {
			toolName = MangleHeadIfTooLong(
				strings.ReplaceAll(string(method.FullName()), ".", "_"),
				64,
			)
			for base, i := toolName, 2; seenNames[toolName]; i++ {
				toolName = MangleHeadIfTooLong(fmt.Sprintf("%s_%d", base, i), 64)
			}
		}
		seenNames[toolName] = true

		tool := runtime.Tool{
			Name:            toolName,
			Description:     CleanComment(comment),
			RawInputSchema:  marshalTopLevelSchema(method.Input(), schemaOpts),
			RawOutputSchema: marshalTopLevelSchema(method.Output(), schemaOpts),
			Annotations:     ToolAnnotationsForMethod(method),
		}

		// Apply name prefix and extra properties
		if opts.NamePrefix != "" {
			tool.Name = opts.NamePrefix + "_" + tool.Name
		}
		if opts.ToolFilter != nil && !opts.ToolFilter(tool.Name) {
			continue
		}
		if len(opts.ExtraProperties) > 0 {
			tool = runtime.AddExtraPropertiesToTool(tool, opts.ExtraProperties)
		}

		// Capture loop variable
		md := method
		newMsg := opts.NewMessage

		s.AddTool(tool, func(ctx context.Context, request *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			message := request.Arguments

			// Extract extra properties into context and remove them from
			// the arguments map so they don't leak into proto unmarshaling.
			for _, prop := range opts.ExtraProperties {
				if propVal, ok := message[prop.Name]; ok {
					ctx = context.WithValue(ctx, prop.ContextKey, propVal)
					delete(message, prop.Name)
				}
			}

			// Rewrite oneof discriminated wrappers and recursion placeholders
			// into the protojson-native shape. Errors are model-readable.
			if err := runtime.DecodeArguments(md.Input(), message); err != nil {
				return runtime.NewToolResultError(err.Error()), nil
			}

			// Marshal to JSON, then unmarshal into proto
			marshaled, err := json.Marshal(message)
			if err != nil {
				return nil, err
			}

			req := newMsg(md.Input())
			if req == nil {
				return nil, fmt.Errorf("NewMessage returned nil for %s", md.Input().FullName())
			}
			if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(marshaled, req); err != nil {
				return nil, err
			}

			// Call handler
			resp, err := handler(ctx, md, req)
			if err != nil {
				return runtime.HandleError(err)
			}

			structured, err := runtime.EncodeMessage(resp)
			if err != nil {
				return nil, err
			}

			return runtime.NewToolResultJSON(structured), nil
		})
	}
}
