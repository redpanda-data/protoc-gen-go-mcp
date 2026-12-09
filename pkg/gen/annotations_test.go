package gen

import (
	"testing"

	. "github.com/onsi/gomega"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata"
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
