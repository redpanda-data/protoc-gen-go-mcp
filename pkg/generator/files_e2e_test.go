// Copyright 2026 Redpanda Data, Inc.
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

package generator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mark3labs/mcp-go/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/gen"
	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/gosdk"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime/mark3labs"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata/testdatamcp"
)

type fileServer struct {
	testdata.UnimplementedFileServiceServer
	resp *testdata.ReadPageResponse
}

func (f fileServer) ReadPage(context.Context, *testdata.ReadPageRequest) (*testdata.ReadPageResponse, error) {
	return f.resp, nil
}

// TestFileFields_EndToEnd calls a tool whose response holds mcp.v1.File
// messages over HTTP, through both registration paths and MCP libraries.
func TestFileFields_EndToEnd(t *testing.T) {
	t.Parallel()

	resp := &testdata.ReadPageResponse{
		Text: "page text",
		Pictures: []*mcpv1.File{
			{MimeType: "image/png", Data: []byte("png")},
			{MimeType: "image/jpeg"},
			{MimeType: "audio/wav", Data: []byte("wav")},
		},
		Source: &mcpv1.File{MimeType: "application/pdf", Uri: "file:///a.pdf", Data: []byte("pdf")},
		Extras: map[string]*mcpv1.File{
			"b": {MimeType: "image/png", Data: []byte("b")},
			"a": {MimeType: "image/png", Data: []byte("a")},
		},
	}
	before := proto.Clone(resp)

	register := map[string]func(runtime.MCPServer){
		"generated": func(s runtime.MCPServer) { testdatamcp.RegisterFileServiceHandler(s, fileServer{resp: resp}) },
		"dynamic": func(s runtime.MCPServer) {
			gen.RegisterService(s, testdata.File_testdata_files_proto.Services().ByName("FileService"),
				func(context.Context, protoreflect.MethodDescriptor, proto.Message) (proto.Message, error) {
					return resp, nil
				},
				gen.RegisterServiceOptions{})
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
			return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return raw }, &mcp.StreamableHTTPOptions{Stateless: true})
		},
	}
	for regName, reg := range register {
		for libName, handler := range handlers {
			t.Run(regName+"/"+libName, func(t *testing.T) {
				t.Parallel()
				g := NewWithT(t)
				srv := httptest.NewServer(handler(reg))
				t.Cleanup(srv.Close)
				session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).
					Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: srv.URL, DisableStandaloneSSE: true}, nil)
				g.Expect(err).NotTo(HaveOccurred())
				t.Cleanup(func() { _ = session.Close() })

				tools, err := session.ListTools(t.Context(), nil)
				g.Expect(err).NotTo(HaveOccurred())
				schema, err := json.Marshal(tools.Tools[0].OutputSchema)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(string(schema)).To(ContainSubstring(`"mime_type"`))
				g.Expect(string(schema)).NotTo(ContainSubstring(`"data"`))

				res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "read_page", Arguments: map[string]any{"page": 1}})
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(res.IsError).To(BeFalse())
				g.Expect(res.Content).To(HaveLen(6))
				g.Expect(res.Content[0].(*mcp.TextContent).Text).To(MatchJSON(`{
					"text": "page text",
					"pictures": [{"mime_type":"image/png","uri":""},{"mime_type":"image/jpeg","uri":""},{"mime_type":"audio/wav","uri":""}],
					"source": {"mime_type":"application/pdf","uri":"file:///a.pdf"},
					"extras": {"a":{"mime_type":"image/png","uri":""},"b":{"mime_type":"image/png","uri":""}}
				}`))
				g.Expect(res.Content[1].(*mcp.ImageContent).Data).To(Equal([]byte("png")))
				g.Expect(res.Content[2].(*mcp.AudioContent).Data).To(Equal([]byte("wav")))
				g.Expect(res.Content[3].(*mcp.EmbeddedResource).Resource.Blob).To(Equal([]byte("pdf")))
				g.Expect(res.Content[4].(*mcp.ImageContent).Data).To(Equal([]byte("a")))
				g.Expect(res.Content[5].(*mcp.ImageContent).Data).To(Equal([]byte("b")))
			})
		}
	}
	t.Cleanup(func() {
		NewWithT(t).Expect(proto.Equal(before, resp)).To(BeTrue(), "the handler's response is unchanged")
	})
}
