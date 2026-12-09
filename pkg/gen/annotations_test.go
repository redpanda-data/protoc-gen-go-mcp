package gen

import (
	"testing"

	. "github.com/onsi/gomega"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata"
)

func TestToolAnnotationsForMethod(t *testing.T) {
	g := NewWithT(t)
	methods := testdata.File_testdata_tool_naming_proto.Services().ByName("ToolNamingService").Methods()

	dashboard := methods.ByName("GetDashboard")
	want := &runtime.ToolAnnotations{
		Title:         "Get dashboard",
		ReadOnlyHint:  runtime.Bool(true),
		OpenWorldHint: runtime.Bool(false),
	}
	g.Expect(ToolAnnotationsForMethod(dashboard)).To(Equal(want))
	g.Expect(ToolForMethod(dashboard, "").Annotations).To(Equal(want))

	g.Expect(ToolAnnotationsForMethod(methods.ByName("GetWidget"))).To(BeNil())
}
