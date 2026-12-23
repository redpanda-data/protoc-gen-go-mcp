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

package gosdk

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
)

func TestAddToolSendsImages(t *testing.T) {
	ctx := context.Background()
	raw, s := NewServer("test", "0")
	s.AddTool(runtime.Tool{Name: "page", RawInputSchema: []byte(`{"type":"object"}`)},
		func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			return &runtime.CallToolResult{Text: "page 1", Files: []runtime.File{{MIMEType: "image/png", Data: []byte("\x89PNG")}}}, nil
		})

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := raw.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "0"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "page", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 2 {
		t.Fatalf("want text and image content, got %d blocks", len(res.Content))
	}
	img, ok := res.Content[1].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" || string(img.Data) != "\x89PNG" {
		t.Fatalf("second block is not the image: %#v", res.Content[1])
	}
}

func TestToCallToolResultFiles(t *testing.T) {
	res, err := ToCallToolResult(&runtime.CallToolResult{Text: "files", Files: []runtime.File{
		{MIMEType: "image/png", Data: []byte("png")},
		{MIMEType: "audio/wav", Data: []byte("wav")},
		{MIMEType: "application/pdf", Data: []byte("pdf"), URI: "file:///a.pdf"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(res.Content)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"text","text":"files"},` +
		`{"type":"image","mimeType":"image/png","data":"cG5n"},` +
		`{"type":"audio","mimeType":"audio/wav","data":"d2F2"},` +
		`{"type":"resource","resource":{"uri":"file:///a.pdf","mimeType":"application/pdf","blob":"cGRm"}}]`
	assertJSONEqual(t, want, got)
}

func TestAddToolRejectsAFileItCannotSend(t *testing.T) {
	ctx := context.Background()
	raw, s := NewServer("test", "0")
	s.AddTool(runtime.Tool{Name: "report", RawInputSchema: []byte(`{"type":"object"}`)},
		func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			return &runtime.CallToolResult{Text: "report", Files: []runtime.File{{MIMEType: "application/pdf", Data: []byte("%PDF")}}}, nil
		})

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := raw.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "0"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	_, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "report", Arguments: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), `needs a URI`) {
		t.Fatalf("want a missing URI error, got %v", err)
	}
}

func TestToCallToolResultNil(t *testing.T) {
	if res, err := ToCallToolResult(nil); res != nil || err != nil {
		t.Fatalf("want nil, nil, got %v, %v", res, err)
	}
}

func assertJSONEqual(t *testing.T, want string, got []byte) {
	t.Helper()
	var w, g any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(w, g) {
		t.Fatalf("want %s, got %s", want, got)
	}
}
