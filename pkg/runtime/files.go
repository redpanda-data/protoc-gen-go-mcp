// Copyright 2025 Redpanda Data, Inc.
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
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
)

// EncodeResult builds the tool result of a response: its JSON as EncodeMessage
// writes it, and its (mcp.v1.file) fields as attached files. msg is not changed.
func EncodeResult(msg proto.Message) (*CallToolResult, error) {
	var files []File
	collectFiles(msg.ProtoReflect(), &files)
	if len(files) > 0 {
		msg = withoutFiles(msg.ProtoReflect()).Interface()
	}
	structured, err := EncodeMessage(msg)
	if err != nil {
		return nil, err
	}
	result := NewToolResultJSON(structured)
	result.Files = files
	return result, nil
}

// FileOption returns the (mcp.v1.file) option of a field, or nil.
func FileOption(fd protoreflect.FieldDescriptor) *mcpv1.FileField {
	opts := fd.Options()
	if opts == nil {
		return nil
	}
	var found protoreflect.Message
	opts.ProtoReflect().Range(func(xd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if xd.FullName() == mcpv1.E_File.TypeDescriptor().FullName() {
			found, _ = v.Interface().(protoreflect.Message)
			return false
		}
		return true
	})
	if found == nil {
		return nil
	}
	if f, ok := found.Interface().(*mcpv1.FileField); ok {
		return f
	}
	// Options decoded with a dynamic resolver hold a *dynamicpb.Message.
	b, err := proto.Marshal(found.Interface())
	if err != nil {
		return nil
	}
	f := &mcpv1.FileField{}
	if err := proto.Unmarshal(b, f); err != nil {
		return nil
	}
	return f
}

// collectFiles appends the files of m in field order, then list order, then
// map key order.
func collectFiles(m protoreflect.Message, files *[]File) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if !m.Has(fd) {
			continue
		}
		if opt := FileOption(fd); opt != nil {
			*files = append(*files, File{
				MIMEType: siblingString(m, opt.GetMimeTypeField()),
				Data:     m.Get(fd).Bytes(),
				URI:      siblingString(m, opt.GetUriField()),
			})
			continue
		}
		switch {
		case fd.IsMap():
			if fd.MapValue().Message() == nil {
				continue
			}
			values := m.Get(fd).Map()
			var keys []protoreflect.MapKey
			values.Range(func(k protoreflect.MapKey, _ protoreflect.Value) bool {
				keys = append(keys, k)
				return true
			})
			slices.SortFunc(keys, func(a, b protoreflect.MapKey) int { return strings.Compare(a.String(), b.String()) })
			for _, k := range keys {
				collectFiles(values.Get(k).Message(), files)
			}
		case fd.Message() == nil:
		case fd.IsList():
			list := m.Get(fd).List()
			for j := range list.Len() {
				collectFiles(list.Get(j).Message(), files)
			}
		default:
			collectFiles(m.Get(fd).Message(), files)
		}
	}
}

func siblingString(m protoreflect.Message, name string) string {
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || fd.Kind() != protoreflect.StringKind || fd.IsList() {
		return ""
	}
	return m.Get(fd).String()
}

// withoutFiles copies m without its file fields, sharing the other values, so
// the files are never base64-encoded into the JSON.
func withoutFiles(m protoreflect.Message) protoreflect.Message {
	out := m.New()
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case FileOption(fd) != nil:
		case fd.IsMap() && fd.MapValue().Message() != nil:
			dst := out.Mutable(fd).Map()
			v.Map().Range(func(k protoreflect.MapKey, value protoreflect.Value) bool {
				dst.Set(k, protoreflect.ValueOfMessage(withoutFiles(value.Message())))
				return true
			})
		case fd.IsList() && fd.Message() != nil:
			dst := out.Mutable(fd).List()
			for i := range v.List().Len() {
				dst.Append(protoreflect.ValueOfMessage(withoutFiles(v.List().Get(i).Message())))
			}
		case !fd.IsMap() && !fd.IsList() && fd.Message() != nil:
			out.Set(fd, protoreflect.ValueOfMessage(withoutFiles(v.Message())))
		default:
			out.Set(fd, v)
		}
		return true
	})
	return out
}
