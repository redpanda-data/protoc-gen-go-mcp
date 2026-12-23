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
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
)

// fileMessage builds a proto2 message M whose data field is marked as a file.
func fileMessage(t *testing.T, dataField string) *dynamicpb.Message {
	t.Helper()
	file := &descriptorpb.FileDescriptorProto{}
	err := prototext.Unmarshal([]byte(`
		name: "m.proto" syntax: "proto2"
		message_type {
			name: "M"
			field { name: "mime_type" number: 1 type: TYPE_STRING label: LABEL_OPTIONAL }
			field { name: "data" number: 2 `+dataField+` }
			field { name: "child" number: 3 type: TYPE_MESSAGE type_name: ".M" label: LABEL_OPTIONAL }
		}`), file)
	if err != nil {
		t.Fatal(err)
	}
	opts := &descriptorpb.FieldOptions{}
	proto.SetExtension(opts, mcpv1.E_File, &mcpv1.FileField{MimeTypeField: "mime_type"})
	file.MessageType[0].Field[1].Options = opts
	fd, err := protodesc.NewFile(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := dynamicpb.NewMessage(fd.Messages().Get(0))
	m.Set(m.Descriptor().Fields().ByName("mime_type"), protoreflect.ValueOfString("image/png"))
	return m
}

func TestEncodeResult_Files(t *testing.T) {
	png := protoreflect.ValueOfBytes([]byte("png"))
	list := func(m *dynamicpb.Message) protoreflect.Value {
		l := m.NewField(m.Descriptor().Fields().ByName("data")).List()
		l.Append(png)
		return protoreflect.ValueOfList(l)
	}
	for name, tc := range map[string]struct {
		field string
		data  func(*dynamicpb.Message) protoreflect.Value
		files int
		json  string
	}{
		"required": {
			field: "type: TYPE_BYTES label: LABEL_REQUIRED",
			data:  func(*dynamicpb.Message) protoreflect.Value { return png },
			files: 1, json: `{"mime_type":"image/png"}`,
		},
		"present but empty": {
			field: "type: TYPE_BYTES label: LABEL_OPTIONAL",
			data:  func(*dynamicpb.Message) protoreflect.Value { return protoreflect.ValueOfBytes([]byte{}) },
			json:  `{"mime_type":"image/png"}`,
		},
		"option on a string": {
			field: "type: TYPE_STRING label: LABEL_OPTIONAL",
			data:  func(*dynamicpb.Message) protoreflect.Value { return protoreflect.ValueOfString("x") },
			json:  `{"mime_type":"image/png","data":"x"}`,
		},
		"option on a list": {
			field: "type: TYPE_BYTES label: LABEL_REPEATED",
			data:  list,
			json:  `{"mime_type":"image/png","data":["cG5n"]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := NewWithT(t)
			m := fileMessage(t, tc.field)
			m.Set(m.Descriptor().Fields().ByName("data"), tc.data(m))
			res, err := EncodeResult(m)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(res.Text).To(MatchJSON(tc.json))
			g.Expect(res.Files).To(HaveLen(tc.files))
		})
	}
}

func TestEncodeResult_FilesBeyondMaxDepth(t *testing.T) {
	g := NewWithT(t)
	root := fileMessage(t, "type: TYPE_BYTES label: LABEL_OPTIONAL")
	fields := root.Descriptor().Fields()
	m := protoreflect.Message(root)
	for range DefaultMaxRecursionDepth + 2 {
		m.Set(fields.ByName("data"), protoreflect.ValueOfBytes([]byte("png")))
		m = m.Mutable(fields.ByName("child")).Message()
	}

	res, err := EncodeResult(root)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res.Files).To(HaveLen(DefaultMaxRecursionDepth + 2))
	g.Expect(res.Text).NotTo(ContainSubstring("data"))

	encoded, err := EncodeMessage(root)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(strings.Count(string(encoded), "cG5n")).To(Equal(DefaultMaxRecursionDepth + 2))
}
