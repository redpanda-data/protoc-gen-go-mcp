package gen

import (
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
)

// ToolAnnotationsForMethod returns the (mcp.v1.tool_annotations) option on
// the method as MCP tool annotations, or nil when the option is not set.
// Hints left unset in the option stay nil so the client applies the MCP
// defaults.
func ToolAnnotationsForMethod(method protoreflect.MethodDescriptor) *runtime.ToolAnnotations {
	opts, ok := method.Options().(*descriptorpb.MethodOptions)
	if !ok || opts == nil || !proto.HasExtension(opts, mcpv1.E_ToolAnnotations) {
		return nil
	}
	a, _ := proto.GetExtension(opts, mcpv1.E_ToolAnnotations).(*mcpv1.ToolAnnotations)
	if a == nil {
		return nil
	}
	return &runtime.ToolAnnotations{
		Title:           a.GetTitle(),
		ReadOnlyHint:    a.ReadOnly,
		DestructiveHint: a.Destructive,
		IdempotentHint:  a.Idempotent,
		OpenWorldHint:   a.OpenWorld,
	}
}
