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

package mark3labs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
)

func TestAddToolSendsImagesOnSuccessAndError(t *testing.T) {
	for _, isError := range []bool{false, true} {
		raw, s := NewServer("test", "0")
		s.AddTool(runtime.Tool{Name: "page", RawInputSchema: []byte(`{"type":"object"}`)},
			func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
				return &runtime.CallToolResult{Text: "page 1", IsError: isError, Files: []runtime.File{{MIMEType: "image/png", Data: []byte("\x89PNG")}}}, nil
			})
		reply := raw.HandleMessage(context.Background(), json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"page","arguments":{}}}`))
		out, err := json.Marshal(reply)
		if err != nil {
			t.Fatal(err)
		}
		var msg struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Type     string `json:"type"`
					MIMEType string `json:"mimeType"`
					Data     []byte `json:"data"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal(out, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Result.IsError != isError || len(msg.Result.Content) != 2 || msg.Result.Content[1].Type != "image" || msg.Result.Content[1].MIMEType != "image/png" || string(msg.Result.Content[1].Data) != "\x89PNG" {
			t.Fatalf("isError=%v: want text then the image, got %s", isError, out)
		}
	}
}

func TestFileContent(t *testing.T) {
	for _, tc := range []struct {
		file runtime.File
		want string
	}{
		{runtime.File{MIMEType: "image/png", Data: []byte("png")}, `{"type":"image","data":"cG5n","mimeType":"image/png"}`},
		{runtime.File{MIMEType: "audio/wav", Data: []byte("wav")}, `{"type":"audio","data":"d2F2","mimeType":"audio/wav"}`},
		{runtime.File{MIMEType: "application/pdf", Data: []byte("pdf"), URI: "file:///a.pdf"}, `{"type":"resource","resource":{"uri":"file:///a.pdf","mimeType":"application/pdf","blob":"cGRm"}}`},
	} {
		block, err := fileContent(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(block)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("want %s, got %s", tc.want, got)
		}
	}
}

func TestAddToolRejectsAFileItCannotSend(t *testing.T) {
	raw, s := NewServer("test", "0")
	s.AddTool(runtime.Tool{Name: "report", RawInputSchema: []byte(`{"type":"object"}`)},
		func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			return &runtime.CallToolResult{Text: "report", Files: []runtime.File{{MIMEType: "application/pdf", Data: []byte("%PDF")}}}, nil
		})
	reply := raw.HandleMessage(context.Background(), json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"report","arguments":{}}}`))
	out, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(out, &msg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Error.Message, `needs a URI`) {
		t.Fatalf("want a missing URI error, got %s", out)
	}
}
