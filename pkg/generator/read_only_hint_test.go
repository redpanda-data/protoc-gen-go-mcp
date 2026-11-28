package generator

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/gomega"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/gen"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/gosdk"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/mark3labs"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata/testdatamcp"
)

func TestListToolsReadOnlyHint(t *testing.T) {
	t.Parallel()

	markServer, generated := mark3labs.NewServer("test", "1")
	testdatamcp.RegisterToolNamingServiceHandler(generated, testdata.UnimplementedToolNamingServiceServer{})

	goServer, dynamic := gosdk.NewServer("test", "1")
	service := testdata.File_testdata_tool_naming_proto.Services().ByName("ToolNamingService")
	gen.RegisterService(dynamic, service, nil, gen.RegisterServiceOptions{})

	handlers := map[string]http.Handler{
		"generated/mark3labs": server.NewStreamableHTTPServer(markServer, server.WithStateLess(true)),
		"dynamic/gosdk": mcp.NewStreamableHTTPHandler(
			func(*http.Request) *mcp.Server { return goServer },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
		),
	}
	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			hints := listToolReadOnlyHints(t, handler)
			g.Expect(hints).To(HaveKeyWithValue("get_dashboard", json.RawMessage("true")))
			g.Expect(hints).To(HaveKeyWithValue("testdata_ToolNamingService_GetWidget", BeNil()))
		})
	}
}

func listToolReadOnlyHints(t *testing.T, handler http.Handler) map[string]json.RawMessage {
	t.Helper()

	g := NewWithT(t)
	r := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	req := httptest.NewRequest(http.MethodPost, "/mcp", r)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	g.Expect(resp.Code).To(Equal(http.StatusOK), "%s", resp.Body)

	var list struct {
		Result struct {
			Tools []struct {
				Name        string                     `json:"name"`
				Annotations map[string]json.RawMessage `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	g.Expect(json.Unmarshal(resp.Body.Bytes(), &list)).To(Succeed())

	hints := make(map[string]json.RawMessage)
	for _, tool := range list.Result.Tools {
		hints[tool.Name] = tool.Annotations["readOnlyHint"]
	}
	return hints
}
