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

	. "github.com/onsi/gomega"

	mcpv1 "github.com/redpanda-data/protoc-gen-go-mcp/pkg/mcpv1"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/testdata/gen/go/testdata"
)

func TestMessageSchema_File(t *testing.T) {
	g := NewWithT(t)
	properties := func(schema any) map[string]any {
		return schema.(map[string]any)["properties"].(map[string]any)
	}
	file := (&mcpv1.File{}).ProtoReflect().Descriptor()
	page := (&testdata.ReadPageResponse{}).ProtoReflect().Descriptor()

	response := properties(MessageSchema(page, SchemaOptions{OmitFiles: true}))
	for name, schema := range map[string]any{
		"root":  MessageSchema(file, SchemaOptions{OmitFiles: true}),
		"field": response["source"],
		"list":  response["pictures"].(map[string]any)["items"],
		"map":   response["extras"].(map[string]any)["additionalProperties"],
	} {
		g.Expect(properties(schema)).To(And(HaveLen(2), HaveKey("mime_type"), HaveKey("uri")), name)
	}

	request := properties(MessageSchema(file, SchemaOptions{}))
	g.Expect(request).To(HaveKey("data"), "a request sends the data as an argument")
}
