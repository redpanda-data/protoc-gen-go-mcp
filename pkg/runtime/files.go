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
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
)

// EncodeResult builds the tool result of a response: its JSON as EncodeMessage
// writes it, and its (mcp.v1.file) fields as attached files. msg is not changed.
func EncodeResult(msg proto.Message) (*CallToolResult, error) {
	m := msg.ProtoReflect()
	if !reachesFile(m.Descriptor(), map[protoreflect.FullName]bool{}) {
		structured, err := EncodeMessage(msg)
		if err != nil {
			return nil, err
		}
		return NewToolResultJSON(structured), nil
	}
	var files []File
	collectFiles(m, &files)
	if len(files) > 0 {
		msg = withoutFiles(m).Interface()
	}
	structured, err := encodeJSON(msg, true)
	if err != nil {
		return nil, err
	}
	result := NewToolResultJSON(structured)
	result.Files = files
	return result, nil
}

// FileOption returns the (mcp.v1.file) option of a field, or nil if it has none.
// It returns an error, and no option, for a field that can't be a file.
func FileOption(fd protoreflect.FieldDescriptor) (*mcpv1.FileField, error) {
	opt := rawFileOption(fd)
	if opt == nil {
		return nil, nil
	}
	if fd.IsExtension() {
		return nil, fmt.Errorf("%s must not be an extension field", fd.FullName())
	}
	if fd.Kind() != protoreflect.BytesKind || fd.IsList() {
		return nil, fmt.Errorf("%s must be a single bytes field; for several files, repeat the message that holds it", fd.FullName())
	}
	if oneof := fd.ContainingOneof(); oneof != nil && !oneof.IsSynthetic() {
		return nil, fmt.Errorf("%s must not be in a oneof", fd.FullName())
	}
	if opt.GetMimeTypeField() == "" {
		return nil, fmt.Errorf("%s: mime_type_field is required", fd.FullName())
	}
	for _, name := range []string{opt.GetMimeTypeField(), opt.GetUriField()} {
		if name == "" {
			continue
		}
		sibling := fd.ContainingMessage().Fields().ByName(protoreflect.Name(name))
		if sibling == nil || sibling.Kind() != protoreflect.StringKind || sibling.IsList() {
			return nil, fmt.Errorf("%s: %q is not a string field of %s", fd.FullName(), name, fd.ContainingMessage().FullName())
		}
	}
	return opt, nil
}

// IsFile reports whether a field has a usable (mcp.v1.file) option.
func IsFile(fd protoreflect.FieldDescriptor) bool {
	opt, err := FileOption(fd)
	return err == nil && opt != nil
}

func rawFileOption(fd protoreflect.FieldDescriptor) *mcpv1.FileField {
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

// reachesFile reports whether md or a message it contains has a file field.
func reachesFile(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool) bool {
	if md == nil || seen[md.FullName()] {
		return false
	}
	seen[md.FullName()] = true
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		next := fd.Message()
		if fd.IsMap() {
			next = fd.MapValue().Message()
		}
		if IsFile(fd) || reachesFile(next, seen) {
			return true
		}
	}
	return false
}

// collectFiles appends the files of m in field order, then list order, then
// the order of the map keys as strings.
func collectFiles(m protoreflect.Message, files *[]File) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if !m.Has(fd) {
			continue
		}
		if opt, err := FileOption(fd); err == nil && opt != nil {
			if data := m.Get(fd).Bytes(); len(data) > 0 {
				*files = append(*files, File{
					MIMEType: siblingString(m, opt.GetMimeTypeField()),
					Data:     data,
					URI:      siblingString(m, opt.GetUriField()),
				})
			}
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
	if fd == nil {
		return ""
	}
	return m.Get(fd).String()
}

// withoutFiles copies m with its file fields emptied, sharing the other values,
// so the files are never base64-encoded into the JSON.
func withoutFiles(m protoreflect.Message) protoreflect.Message {
	out := m.New()
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsExtension():
			out.Set(fd, v)
		case IsFile(fd):
			// Empty and not unset: a proto2 required field must be set to marshal.
			out.Set(fd, protoreflect.ValueOfBytes([]byte{}))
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

// dropFileKeys deletes the file fields from obj, the protojson encoding of md.
func dropFileKeys(md protoreflect.MessageDescriptor, obj map[string]any) {
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		name := string(fd.Name())
		if IsFile(fd) {
			delete(obj, name)
			continue
		}
		next := fd.Message()
		if fd.IsMap() {
			next = fd.MapValue().Message()
		}
		if next == nil || isWellKnown(next) {
			continue
		}
		switch value := obj[name].(type) {
		case []any:
			for _, item := range value {
				if child, ok := item.(map[string]any); ok {
					dropFileKeys(next, child)
				}
			}
		case map[string]any:
			if !fd.IsMap() {
				dropFileKeys(next, value)
				continue
			}
			for _, item := range value {
				if child, ok := item.(map[string]any); ok {
					dropFileKeys(next, child)
				}
			}
		}
	}
}
