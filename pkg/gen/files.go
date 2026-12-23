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

package gen

import (
	"fmt"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
)

// ValidateFileFields checks the (mcp.v1.file) fields md reaches: each is one
// bytes field outside a oneof, and names string fields of its own message.
func ValidateFileFields(md protoreflect.MessageDescriptor) error {
	return validateFileFields(md, map[protoreflect.FullName]bool{})
}

func validateFileFields(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool) error {
	if md == nil || seen[md.FullName()] {
		return nil
	}
	seen[md.FullName()] = true
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		opt := runtime.FileOption(fd)
		if opt == nil {
			next := fd.Message()
			if fd.IsMap() {
				next = fd.MapValue().Message()
			}
			if err := validateFileFields(next, seen); err != nil {
				return err
			}
			continue
		}
		if fd.Kind() != protoreflect.BytesKind || fd.IsList() {
			return fmt.Errorf("%s must be a single bytes field; for several files, repeat the message that holds it", fd.FullName())
		}
		if oneof := fd.ContainingOneof(); oneof != nil && !oneof.IsSynthetic() {
			return fmt.Errorf("%s must not be in a oneof", fd.FullName())
		}
		if opt.GetMimeTypeField() == "" {
			return fmt.Errorf("%s: mime_type_field is required", fd.FullName())
		}
		for _, name := range []string{opt.GetMimeTypeField(), opt.GetUriField()} {
			if name == "" {
				continue
			}
			sibling := md.Fields().ByName(protoreflect.Name(name))
			if sibling == nil || sibling.Kind() != protoreflect.StringKind || sibling.IsList() {
				return fmt.Errorf("%s: %q is not a string field of %s", fd.FullName(), name, md.FullName())
			}
		}
	}
	return nil
}
