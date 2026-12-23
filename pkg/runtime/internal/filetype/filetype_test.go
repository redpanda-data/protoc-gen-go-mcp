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

package filetype

import (
	"strings"
	"testing"

	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
)

func TestClassify(t *testing.T) {
	data := []byte("x")
	for name, tc := range map[string]struct {
		file     runtime.File
		kind     Kind
		mimeType string
		err      string
	}{
		"image":                {file: runtime.File{MIMEType: "image/png", Data: data}, kind: Image, mimeType: "image/png"},
		"upper case":           {file: runtime.File{MIMEType: "Image/PNG", Data: data}, kind: Image, mimeType: "image/png"},
		"parameters":           {file: runtime.File{MIMEType: "image/png; charset=bin", Data: data}, kind: Image, mimeType: "image/png"},
		"audio":                {file: runtime.File{MIMEType: "audio/wav", Data: data}, kind: Audio, mimeType: "audio/wav"},
		"resource":             {file: runtime.File{MIMEType: "application/pdf", Data: data, URI: "file:///a.pdf"}, kind: Resource, mimeType: "application/pdf"},
		"resource without URI": {file: runtime.File{MIMEType: "application/pdf", Data: data}, err: "needs a URI"},
		"no data":              {file: runtime.File{MIMEType: "image/png"}, err: "is empty"},
		"no type":              {file: runtime.File{Data: data}, err: "invalid type"},
		"no subtype":           {file: runtime.File{MIMEType: "image/", Data: data}, err: "invalid type"},
		"no slash":             {file: runtime.File{MIMEType: "png", Data: data, URI: "file:///a"}, err: "invalid type"},
	} {
		kind, mimeType, err := Classify(tc.file)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: want error %q, got %v", name, tc.err, err)
			}
			continue
		}
		if err != nil || kind != tc.kind || mimeType != tc.mimeType {
			t.Errorf("%s: got %v, %q, %v", name, kind, mimeType, err)
		}
	}
}

func TestClassifyCapsTheTypeInItsError(t *testing.T) {
	_, _, err := Classify(runtime.File{MIMEType: strings.Repeat("x", 10_000), Data: []byte("x")})
	if err == nil || len(err.Error()) > 200 {
		t.Fatalf("want a short error, got %v", err)
	}
}
