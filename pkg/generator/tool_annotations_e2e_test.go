package generator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/gomega"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/gen"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/gosdk"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/mark3labs"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata/testdatamcp"
)

// TestListToolsAnnotations checks that (mcp.v1.tool_annotations) reaches the
// tools/list wire response for both MCP libraries, through both the
// generated and the dynamic registration path.
func TestListToolsAnnotations(t *testing.T) {
	t.Parallel()

	register := map[string]func(runtime.MCPServer){
		"generated": func(s runtime.MCPServer) {
			testdatamcp.RegisterToolNamingServiceHandler(s, testdata.UnimplementedToolNamingServiceServer{})
		},
		"dynamic": func(s runtime.MCPServer) {
			service := testdata.File_testdata_tool_naming_proto.Services().ByName("ToolNamingService")
			gen.RegisterService(s, service, nil, gen.RegisterServiceOptions{})
		},
	}
	handlers := map[string]func(func(runtime.MCPServer)) http.Handler{
		"mark3labs": func(reg func(runtime.MCPServer)) http.Handler {
			raw, s := mark3labs.NewServer("test", "1")
			reg(s)
			return server.NewStreamableHTTPServer(raw, server.WithStateLess(true))
		},
		"gosdk": func(reg func(runtime.MCPServer)) http.Handler {
			raw, s := gosdk.NewServer("test", "1")
			reg(s)
			return mcp.NewStreamableHTTPHandler(
				func(*http.Request) *mcp.Server { return raw },
				&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
			)
		},
	}

	for regName, reg := range register {
		for libName, newHandler := range handlers {
			t.Run(regName+"/"+libName, func(t *testing.T) {
				t.Parallel()
				g := NewWithT(t)

				annotations := listToolAnnotations(t, newHandler(reg))

				g.Expect(annotations).To(HaveKey("get_dashboard"))
				g.Expect(annotations["get_dashboard"]).To(Equal(map[string]any{
					"title":         "Get dashboard",
					"readOnlyHint":  true,
					"openWorldHint": false,
				}))
				g.Expect(annotations).To(HaveKey("testdata_ToolNamingService_GetWidget"))
				g.Expect(annotations["testdata_ToolNamingService_GetWidget"]).To(BeEmpty())
			})
		}
	}
}

// TestListToolsAnnotations_AllHints pins how each adapter writes every hint.
// go-sdk models readOnlyHint and idempotentHint as plain bools, so an explicit
// false for those two is dropped; that equals the MCP default.
func TestListToolsAnnotations_AllHints(t *testing.T) {
	t.Parallel()

	tools := map[string]*runtime.ToolAnnotations{
		"all_true": {
			ReadOnlyHint:    runtime.Bool(true),
			DestructiveHint: runtime.Bool(true),
			IdempotentHint:  runtime.Bool(true),
			OpenWorldHint:   runtime.Bool(true),
		},
		"all_false": {
			ReadOnlyHint:    runtime.Bool(false),
			DestructiveHint: runtime.Bool(false),
			IdempotentHint:  runtime.Bool(false),
			OpenWorldHint:   runtime.Bool(false),
		},
	}
	register := func(s runtime.MCPServer) {
		for name, a := range tools {
			s.AddTool(runtime.Tool{
				Name:           name,
				RawInputSchema: json.RawMessage(`{"type":"object"}`),
				Annotations:    a,
			}, func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
				return runtime.NewToolResultText("ok"), nil
			})
		}
	}
	allTrue := map[string]any{"readOnlyHint": true, "destructiveHint": true, "idempotentHint": true, "openWorldHint": true}

	t.Run("mark3labs", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)
		raw, s := mark3labs.NewServer("test", "1")
		register(s)
		got := listToolAnnotations(t, server.NewStreamableHTTPServer(raw, server.WithStateLess(true)))
		g.Expect(got["all_true"]).To(Equal(allTrue))
		g.Expect(got["all_false"]).To(Equal(map[string]any{
			"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false,
		}))
	})
	t.Run("gosdk", func(t *testing.T) {
		t.Parallel()
		g := NewWithT(t)
		raw, s := gosdk.NewServer("test", "1")
		register(s)
		got := listToolAnnotations(t, mcp.NewStreamableHTTPHandler(
			func(*http.Request) *mcp.Server { return raw },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
		))
		g.Expect(got["all_true"]).To(Equal(allTrue))
		g.Expect(got["all_false"]).To(Equal(map[string]any{"destructiveHint": false, "openWorldHint": false}))
	})
}

func listToolAnnotations(t *testing.T, handler http.Handler) map[string]map[string]any {
	t.Helper()
	g := NewWithT(t)

	body := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	req := httptest.NewRequest(http.MethodPost, "/mcp", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	g.Expect(resp.Code).To(Equal(http.StatusOK), "%s", resp.Body)

	var list struct {
		Result struct {
			Tools []struct {
				Name        string         `json:"name"`
				Annotations map[string]any `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	g.Expect(json.Unmarshal(resp.Body.Bytes(), &list)).To(Succeed(), "%s", resp.Body)

	out := make(map[string]map[string]any, len(list.Result.Tools))
	for _, tool := range list.Result.Tools {
		out[tool.Name] = tool.Annotations
	}
	return out
}
