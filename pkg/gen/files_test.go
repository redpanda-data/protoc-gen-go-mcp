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

package gen

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"

	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
)

func TestValidateFileExtensions(t *testing.T) {
	byt, one := descriptorpb.FieldDescriptorProto_TYPE_BYTES, descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
	for name, tc := range map[string]struct {
		nested, marked bool
	}{
		"top level":     {marked: true},
		"nested":        {marked: true, nested: true},
		"without files": {},
	} {
		t.Run(name, func(t *testing.T) {
			ext := &descriptorpb.FieldDescriptorProto{Name: proto.String("data"), Number: proto.Int32(100), Type: &byt, Label: &one, Extendee: proto.String(".M")}
			if tc.marked {
				ext.Options = &descriptorpb.FieldOptions{}
				proto.SetExtension(ext.Options, mcpv1.E_File, &mcpv1.FileField{MimeTypeField: "mime_type"})
			}
			msg := &descriptorpb.DescriptorProto{Name: proto.String("M"), ExtensionRange: []*descriptorpb.DescriptorProto_ExtensionRange{{Start: proto.Int32(100), End: proto.Int32(101)}}}
			file := &descriptorpb.FileDescriptorProto{Name: proto.String("m.proto"), Syntax: proto.String("proto2"), MessageType: []*descriptorpb.DescriptorProto{msg}}
			if tc.nested {
				msg.NestedType = []*descriptorpb.DescriptorProto{{Name: proto.String("N"), Extension: []*descriptorpb.FieldDescriptorProto{ext}}}
			} else {
				file.Extension = []*descriptorpb.FieldDescriptorProto{ext}
			}
			fd, err := protodesc.NewFile(file, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateFileExtensions(fd); (err != nil) != tc.marked {
				t.Fatalf("err = %v, want an error = %v", err, tc.marked)
			}
		})
	}
}

func TestValidateFileFields(t *testing.T) {
	str, byt := descriptorpb.FieldDescriptorProto_TYPE_STRING, descriptorpb.FieldDescriptorProto_TYPE_BYTES
	one, many := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL, descriptorpb.FieldDescriptorProto_LABEL_REPEATED
	for name, tc := range map[string]struct {
		typ   descriptorpb.FieldDescriptorProto_Type
		label descriptorpb.FieldDescriptorProto_Label
		opt   *mcpv1.FileField
		oneof bool
		ok    bool
	}{
		"valid":             {typ: byt, label: one, opt: &mcpv1.FileField{MimeTypeField: "mime_type"}, ok: true},
		"string field":      {typ: str, label: one, opt: &mcpv1.FileField{MimeTypeField: "mime_type"}},
		"repeated bytes":    {typ: byt, label: many, opt: &mcpv1.FileField{MimeTypeField: "mime_type"}},
		"no mime type":      {typ: byt, label: one, opt: &mcpv1.FileField{}},
		"unknown mime type": {typ: byt, label: one, opt: &mcpv1.FileField{MimeTypeField: "nope"}},
		"unknown uri":       {typ: byt, label: one, opt: &mcpv1.FileField{MimeTypeField: "mime_type", UriField: "nope"}},
		"in a oneof":        {typ: byt, label: one, opt: &mcpv1.FileField{MimeTypeField: "mime_type"}, oneof: true},
	} {
		t.Run(name, func(t *testing.T) {
			opts := &descriptorpb.FieldOptions{}
			proto.SetExtension(opts, mcpv1.E_File, tc.opt)
			data := &descriptorpb.FieldDescriptorProto{Name: proto.String("data"), Number: proto.Int32(2), Type: &tc.typ, Label: &tc.label, Options: opts}
			msg := &descriptorpb.DescriptorProto{Name: proto.String("M"), Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("mime_type"), Number: proto.Int32(1), Type: &str, Label: &one}, data,
			}}
			if tc.oneof {
				data.OneofIndex = proto.Int32(0)
				msg.OneofDecl = []*descriptorpb.OneofDescriptorProto{{Name: proto.String("o")}}
			}
			fd, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{Name: proto.String("m.proto"), Syntax: proto.String("proto3"), MessageType: []*descriptorpb.DescriptorProto{msg}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateFileFields(fd.Messages().Get(0)); (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok = %v", err, tc.ok)
			}
		})
	}
}
