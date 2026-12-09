package gen

import (
	"testing"

	. "github.com/onsi/gomega"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

var dashboardAnnotations = &runtime.ToolAnnotations{
	Title:         "Get dashboard",
	ReadOnlyHint:  runtime.Bool(true),
	OpenWorldHint: runtime.Bool(false),
}

func TestToolAnnotationsForMethod(t *testing.T) {
	g := NewWithT(t)
	methods := testdata.File_testdata_tool_naming_proto.Services().ByName("ToolNamingService").Methods()

	dashboard := methods.ByName("GetDashboard")
	g.Expect(ToolAnnotationsForMethod(dashboard)).To(Equal(dashboardAnnotations))
	g.Expect(ToolForMethod(dashboard, "").Annotations).To(Equal(dashboardAnnotations))

	g.Expect(ToolAnnotationsForMethod(methods.ByName("GetWidget"))).To(BeNil())
}

func TestToolAnnotationsForMethod_DoesNotAliasOptions(t *testing.T) {
	g := NewWithT(t)
	dashboard := testdata.File_testdata_tool_naming_proto.Services().ByName("ToolNamingService").Methods().ByName("GetDashboard")

	*ToolAnnotationsForMethod(dashboard).ReadOnlyHint = false
	g.Expect(ToolAnnotationsForMethod(dashboard)).To(Equal(dashboardAnnotations))
}

// A gateway that loads a FileDescriptorSet with a dynamic extension resolver
// gets *dynamicpb.Message option values, which proto.GetExtension rejects
// with a panic.
func TestToolAnnotationsForMethod_DynamicResolver(t *testing.T) {
	g := NewWithT(t)

	fds := &descriptorpb.FileDescriptorSet{}
	seen := map[string]bool{}
	var add func(protoreflect.FileDescriptor)
	add = func(fd protoreflect.FileDescriptor) {
		if seen[fd.Path()] {
			return
		}
		seen[fd.Path()] = true
		for i := 0; i < fd.Imports().Len(); i++ {
			add(fd.Imports().Get(i).FileDescriptor)
		}
		fds.File = append(fds.File, protodesc.ToFileDescriptorProto(fd))
	}
	add(testdata.File_testdata_tool_naming_proto)
	raw, err := proto.Marshal(fds)
	g.Expect(err).NotTo(HaveOccurred())

	files, err := protodesc.NewFiles(fds)
	g.Expect(err).NotTo(HaveOccurred())
	dynamicSet := &descriptorpb.FileDescriptorSet{}
	g.Expect(proto.UnmarshalOptions{Resolver: dynamicpb.NewTypes(files)}.Unmarshal(raw, dynamicSet)).To(Succeed())
	dynamicFiles, err := protodesc.NewFiles(dynamicSet)
	g.Expect(err).NotTo(HaveOccurred())

	d, err := dynamicFiles.FindDescriptorByName("testdata.ToolNamingService")
	g.Expect(err).NotTo(HaveOccurred())
	sd := d.(protoreflect.ServiceDescriptor)

	g.Expect(ToolAnnotationsForMethod(sd.Methods().ByName("GetDashboard"))).To(Equal(dashboardAnnotations))

	rec := &recordingMCPServer{}
	g.Expect(func() { RegisterService(rec, sd, nil, RegisterServiceOptions{}) }).NotTo(Panic())
	g.Expect(rec.annotations["get_dashboard"]).To(Equal(dashboardAnnotations))
}

type recordingMCPServer struct {
	annotations map[string]*runtime.ToolAnnotations
}

func (r *recordingMCPServer) AddTool(tool runtime.Tool, _ runtime.ToolHandler) {
	if r.annotations == nil {
		r.annotations = map[string]*runtime.ToolAnnotations{}
	}
	r.annotations[tool.Name] = tool.Annotations
}

// Another extension at field 58801, decoded with a dynamic resolver, must
// not be read as (mcp.v1.tool_annotations): PR #56 used 58801 for a bool,
// and a private extension may reuse the ToolAnnotations message type.
func TestToolAnnotationsForMethod_ForeignExtensionAtSameNumber(t *testing.T) {
	annotationsMsg := protodesc.ToDescriptorProto((*mcpv1.ToolAnnotations)(nil).ProtoReflect().Descriptor())
	payload, err := proto.Marshal(&mcpv1.ToolAnnotations{ReadOnly: proto.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct {
		extType     descriptorpb.FieldDescriptorProto_Type
		extTypeName string
		raw         []byte
	}{
		"bool from PR 56": {
			extType: descriptorpb.FieldDescriptorProto_TYPE_BOOL,
			raw:     protowire.AppendVarint(protowire.AppendTag(nil, 58801, protowire.VarintType), 1),
		},
		"same message type, other extension": {
			extType:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE,
			extTypeName: ".mcp.v1.ToolAnnotations",
			raw:         protowire.AppendBytes(protowire.AppendTag(nil, 58801, protowire.BytesType), payload),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := NewWithT(t)

			opts := &descriptorpb.MethodOptions{}
			opts.ProtoReflect().SetUnknown(tc.raw)
			fds := &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
				protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto),
				{
					Name:        proto.String("fake/types.proto"),
					Package:     proto.String("mcp.v1"),
					Syntax:      proto.String("proto3"),
					MessageType: []*descriptorpb.DescriptorProto{annotationsMsg},
				},
				{
					Name:       proto.String("acme/ext.proto"),
					Package:    proto.String("acme"),
					Syntax:     proto.String("proto3"),
					Dependency: []string{"google/protobuf/descriptor.proto", "fake/types.proto"},
					Extension: []*descriptorpb.FieldDescriptorProto{{
						Name:     proto.String("audit_hints"),
						Number:   proto.Int32(58801),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     tc.extType.Enum(),
						TypeName: optionalString(tc.extTypeName),
						Extendee: proto.String(".google.protobuf.MethodOptions"),
						JsonName: proto.String("auditHints"),
					}},
				},
				{
					Name:        proto.String("acme/svc.proto"),
					Package:     proto.String("acme"),
					Syntax:      proto.String("proto3"),
					Dependency:  []string{"acme/ext.proto"},
					MessageType: []*descriptorpb.DescriptorProto{{Name: proto.String("R")}},
					Service: []*descriptorpb.ServiceDescriptorProto{{
						Name: proto.String("S"),
						Method: []*descriptorpb.MethodDescriptorProto{{
							Name:       proto.String("M"),
							InputType:  proto.String(".acme.R"),
							OutputType: proto.String(".acme.R"),
							Options:    opts,
						}},
					}},
				},
			}}
			raw, err := proto.Marshal(fds)
			g.Expect(err).NotTo(HaveOccurred())
			files, err := protodesc.NewFiles(fds)
			g.Expect(err).NotTo(HaveOccurred())
			dynamicSet := &descriptorpb.FileDescriptorSet{}
			g.Expect(proto.UnmarshalOptions{Resolver: dynamicpb.NewTypes(files)}.Unmarshal(raw, dynamicSet)).To(Succeed())
			dynamicFiles, err := protodesc.NewFiles(dynamicSet)
			g.Expect(err).NotTo(HaveOccurred())

			d, err := dynamicFiles.FindDescriptorByName("acme.S.M")
			g.Expect(err).NotTo(HaveOccurred())
			md := d.(protoreflect.MethodDescriptor)
			g.Expect(proto.HasExtension(md.Options(), mcpv1.E_ToolAnnotations)).To(BeTrue(), "the case must put a value at 58801")
			g.Expect(ToolAnnotationsForMethod(md)).To(BeNil())
		})
	}
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
