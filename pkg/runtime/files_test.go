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

package runtime

import (
	"strings"
	"testing"

	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
)

func dynamicMessage(t *testing.T, file string) *dynamicpb.Message {
	t.Helper()
	fdp := &descriptorpb.FileDescriptorProto{}
	if err := prototext.Unmarshal([]byte(file), fdp); err != nil {
		t.Fatal(err)
	}
	fd, err := protodesc.NewFile(fdp, protoregistry.GlobalFiles)
	if err != nil {
		t.Fatal(err)
	}
	return dynamicpb.NewMessage(fd.Messages().Get(0))
}

func TestEncodeResult_FileAsResponse(t *testing.T) {
	g := NewWithT(t)
	res, err := EncodeResult(&mcpv1.File{MimeType: "image/png", Data: []byte("png")})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res.Text).To(MatchJSON(`{"mime_type":"image/png","uri":""}`))
	g.Expect(res.Files).To(Equal([]File{{MIMEType: "image/png", Data: []byte("png")}}))
}

func TestEncodeResult_FileInOneof(t *testing.T) {
	g := NewWithT(t)
	m := dynamicMessage(t, `
		name: "o.proto" package: "o" syntax: "proto3" dependency: "mcp/v1/file.proto"
		message_type {
			name: "M"
			field { name: "text" number: 1 type: TYPE_STRING label: LABEL_OPTIONAL oneof_index: 0 }
			field { name: "file" number: 2 type: TYPE_MESSAGE type_name: ".mcp.v1.File" label: LABEL_OPTIONAL oneof_index: 0 }
			oneof_decl { name: "content" }
		}`)
	file := &mcpv1.File{MimeType: "image/png", Data: []byte("png")}
	m.Set(m.Descriptor().Fields().ByName("file"), protoreflect.ValueOfMessage(file.ProtoReflect()))

	res, err := EncodeResult(m)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res.Text).To(MatchJSON(`{"content":{"which":"file","file":{"mime_type":"image/png","uri":""}}}`))
	g.Expect(res.Files).To(HaveLen(1))
}

func TestEncodeResult_FileOfAnotherShape(t *testing.T) {
	const labels = `
		field { name: "mime_type" number: 1 type: TYPE_STRING label: LABEL_OPTIONAL }
		field { name: "uri" number: 3 type: TYPE_STRING label: LABEL_OPTIONAL }`
	for name, tc := range map[string]struct {
		fields string
		data   protoreflect.Value
		want   string
	}{
		"text data": {
			fields: labels + `field { name: "data" number: 2 type: TYPE_STRING label: LABEL_OPTIONAL }`,
			data:   protoreflect.ValueOfString("x"),
			want:   `{"data":"x"}`,
		},
		"no uri": {
			fields: `field { name: "data" number: 2 type: TYPE_BYTES label: LABEL_OPTIONAL }`,
			data:   protoreflect.ValueOfBytes([]byte("png")),
			want:   `{"data":"cG5n"}`,
		},
		"required data": {
			fields: labels + `field { name: "data" number: 2 type: TYPE_BYTES label: LABEL_REQUIRED }`,
			data:   protoreflect.ValueOfBytes([]byte("png")),
			want:   `{"data":"cG5n"}`,
		},
		"nested file": {
			fields: labels + `
				field { name: "data" number: 2 type: TYPE_BYTES label: LABEL_OPTIONAL }
				field { name: "inner" number: 4 type: TYPE_MESSAGE type_name: ".mcp.v1.File" label: LABEL_OPTIONAL }`,
			data: protoreflect.ValueOfBytes([]byte("png")),
			want: `{"data":"cG5n"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := NewWithT(t)
			m := dynamicMessage(t, `name: "other.proto" package: "mcp.v1" syntax: "proto2" message_type { name: "File" `+tc.fields+` }`)
			m.Set(m.Descriptor().Fields().ByName("data"), tc.data)

			res, err := EncodeResult(m)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(res.Text).To(MatchJSON(tc.want))
			g.Expect(res.Files).To(BeEmpty())
		})
	}
}

func TestEncodeResult_FilesBeyondMaxDepth(t *testing.T) {
	g := NewWithT(t)
	const depth = DefaultMaxRecursionDepth + 2
	root := dynamicMessage(t, `
		name: "d.proto" package: "d" syntax: "proto3" dependency: "mcp/v1/file.proto"
		message_type {
			name: "M"
			field { name: "file" number: 1 type: TYPE_MESSAGE type_name: ".mcp.v1.File" label: LABEL_OPTIONAL }
			field { name: "child" number: 2 type: TYPE_MESSAGE type_name: ".d.M" label: LABEL_OPTIONAL }
		}`)
	fields := root.Descriptor().Fields()
	m := protoreflect.Message(root)
	for range depth {
		file := &mcpv1.File{MimeType: "image/png", Data: []byte("png")}
		m.Set(fields.ByName("file"), protoreflect.ValueOfMessage(file.ProtoReflect()))
		m = m.Mutable(fields.ByName("child")).Message()
	}

	res, err := EncodeResult(root)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res.Files).To(HaveLen(depth))
	g.Expect(res.Text).NotTo(ContainSubstring("data"))

	encoded, err := EncodeMessage(root)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(strings.Count(string(encoded), "cG5n")).To(Equal(depth))
}
