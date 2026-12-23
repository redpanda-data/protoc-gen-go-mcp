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
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
)

// ValidateFileFields checks the (mcp.v1.file) options of the fields md reaches.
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
		if _, err := runtime.FileOption(fd); err != nil {
			return err
		}
		next := fd.Message()
		if fd.IsMap() {
			next = fd.MapValue().Message()
		}
		if err := validateFileFields(next, seen); err != nil {
			return err
		}
	}
	return nil
}

// ValidateFileExtensions rejects (mcp.v1.file) on the extension fields fd
// declares, which ValidateFileFields can't reach from a message.
func ValidateFileExtensions(fd protoreflect.FileDescriptor) error {
	if err := validateExtensions(fd.Extensions()); err != nil {
		return err
	}
	return validateNestedExtensions(fd.Messages())
}

func validateNestedExtensions(messages protoreflect.MessageDescriptors) error {
	for i := range messages.Len() {
		md := messages.Get(i)
		if err := validateExtensions(md.Extensions()); err != nil {
			return err
		}
		if err := validateNestedExtensions(md.Messages()); err != nil {
			return err
		}
	}
	return nil
}

func validateExtensions(extensions protoreflect.ExtensionDescriptors) error {
	for i := range extensions.Len() {
		if _, err := runtime.FileOption(extensions.Get(i)); err != nil {
			return err
		}
	}
	return nil
}
