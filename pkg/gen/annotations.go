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
	if !ok || opts == nil {
		return nil
	}
	a := toolAnnotationsOption(opts)
	if a == nil {
		return nil
	}
	return &runtime.ToolAnnotations{
		Title:           a.GetTitle(),
		ReadOnlyHint:    copyBool(a.ReadOnly),
		DestructiveHint: copyBool(a.Destructive),
		IdempotentHint:  copyBool(a.Idempotent),
		OpenWorldHint:   copyBool(a.OpenWorld),
	}
}

// toolAnnotationsOption reads the option without proto.GetExtension, which
// panics when the options were decoded with a dynamic resolver (e.g.
// dynamicpb.NewTypes in a gateway): the stored value is then a
// *dynamicpb.Message, so it is re-encoded into the generated type.
func toolAnnotationsOption(opts *descriptorpb.MethodOptions) *mcpv1.ToolAnnotations {
	xd := mcpv1.E_ToolAnnotations.TypeDescriptor()
	m := opts.ProtoReflect()
	if !m.Has(xd) {
		return nil
	}
	// Extensions are stored by field number, so another extension that a
	// custom resolver placed at the same number must not be read as ours.
	var msg protoreflect.Message
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Number() != xd.Number() {
			return true
		}
		if fd.FullName() == xd.FullName() {
			msg, _ = v.Interface().(protoreflect.Message)
		}
		return false
	})
	if msg == nil || msg.Descriptor().FullName() != (*mcpv1.ToolAnnotations)(nil).ProtoReflect().Descriptor().FullName() {
		return nil
	}
	if a, ok := msg.Interface().(*mcpv1.ToolAnnotations); ok {
		return a
	}
	b, err := proto.Marshal(msg.Interface())
	if err != nil {
		return nil
	}
	a := &mcpv1.ToolAnnotations{}
	if err := proto.Unmarshal(b, a); err != nil {
		return nil
	}
	return a
}

func copyBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	return runtime.Bool(*b)
}
