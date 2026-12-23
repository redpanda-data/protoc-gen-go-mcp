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
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	fileMessage protoreflect.FullName = "mcp.v1.File"

	// FileDataField is the field of mcp.v1.File that holds the content.
	FileDataField protoreflect.Name = "data"
)

// EncodeResult builds the tool result of a response: its JSON as EncodeMessage
// writes it, and its mcp.v1.File messages as attached files. msg is not changed.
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
		msg = withoutFileData(m).Interface()
	}
	structured, err := encodeJSON(msg, true)
	if err != nil {
		return nil, err
	}
	result := NewToolResultJSON(structured)
	result.Files = files
	return result, nil
}

// IsFile reports whether md is mcp.v1.File. It matches by name and shape, so it
// holds for dynamic messages and not for another message of that name.
func IsFile(md protoreflect.MessageDescriptor) bool {
	if md == nil || md.FullName() != fileMessage {
		return false
	}
	for i := range md.Fields().Len() {
		if fd := md.Fields().Get(i); fd.Message() != nil || fd.Cardinality() == protoreflect.Required {
			return false
		}
	}
	has := func(name protoreflect.Name, kind protoreflect.Kind) bool {
		fd := md.Fields().ByName(name)
		return fd != nil && fd.Kind() == kind && !fd.IsList()
	}
	return has("mime_type", protoreflect.StringKind) && has(FileDataField, protoreflect.BytesKind) && has("uri", protoreflect.StringKind)
}

// messageType returns the message a field, list element or map value holds, or
// nil.
func messageType(fd protoreflect.FieldDescriptor) protoreflect.MessageDescriptor {
	if fd.IsMap() {
		return fd.MapValue().Message()
	}
	return fd.Message()
}

// reachesFile reports whether md is a file or contains one.
func reachesFile(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool) bool {
	if md == nil || seen[md.FullName()] {
		return false
	}
	if IsFile(md) {
		return true
	}
	seen[md.FullName()] = true
	for i := range md.Fields().Len() {
		if reachesFile(messageType(md.Fields().Get(i)), seen) {
			return true
		}
	}
	return false
}

// collectFiles appends the files of m in field order, then list order, then
// the order of the map keys as strings.
func collectFiles(m protoreflect.Message, files *[]File) {
	fields := m.Descriptor().Fields()
	if IsFile(m.Descriptor()) {
		if data := m.Get(fields.ByName(FileDataField)).Bytes(); len(data) > 0 {
			*files = append(*files, File{
				MIMEType: m.Get(fields.ByName("mime_type")).String(),
				Data:     data,
				URI:      m.Get(fields.ByName("uri")).String(),
			})
		}
		return
	}
	for i := range fields.Len() {
		fd := fields.Get(i)
		if messageType(fd) == nil || !m.Has(fd) {
			continue
		}
		switch {
		case fd.IsMap():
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

// withoutFileData copies m without the data of its files, sharing the other
// values, so the data is never base64-encoded into the JSON.
func withoutFileData(m protoreflect.Message) protoreflect.Message {
	out := m.New()
	isFile := IsFile(m.Descriptor())
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case isFile && fd.Name() == FileDataField:
		case messageType(fd) == nil || fd.IsExtension():
			out.Set(fd, v)
		case fd.IsMap():
			dst := out.Mutable(fd).Map()
			v.Map().Range(func(k protoreflect.MapKey, value protoreflect.Value) bool {
				dst.Set(k, protoreflect.ValueOfMessage(withoutFileData(value.Message())))
				return true
			})
		case fd.IsList():
			dst := out.Mutable(fd).List()
			for i := range v.List().Len() {
				dst.Append(protoreflect.ValueOfMessage(withoutFileData(v.List().Get(i).Message())))
			}
		default:
			out.Set(fd, protoreflect.ValueOfMessage(withoutFileData(v.Message())))
		}
		return true
	})
	return out
}

// dropFileData deletes the data of files from obj, the protojson encoding of
// md: protojson writes an empty field too.
func dropFileData(md protoreflect.MessageDescriptor, obj map[string]any) {
	if IsFile(md) {
		delete(obj, string(FileDataField))
		return
	}
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		next := messageType(fd)
		if next == nil || isWellKnown(next) {
			continue
		}
		var children []any
		switch value := obj[string(fd.Name())].(type) {
		case []any:
			children = value
		case map[string]any:
			if !fd.IsMap() {
				children = []any{value}
				break
			}
			for _, item := range value {
				children = append(children, item)
			}
		}
		for _, item := range children {
			if child, ok := item.(map[string]any); ok {
				dropFileData(next, child)
			}
		}
	}
}
