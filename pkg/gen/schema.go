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

// Package gen provides JSON schema generation from protobuf message descriptors.
// It can be used at code generation time (by the protoc plugin) or at runtime
// (via protoreflect) for dynamic schema generation.
package gen

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"

	"buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go/buf/validate"
	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// SchemaOptions controls JSON schema generation behavior.
type SchemaOptions struct {
	// MaxRecursionDepth controls how many times a recursive message type
	// can be expanded before being replaced with a JSON-string placeholder.
	// Zero uses the default (3). OpenAI documents a 5-level nesting limit
	// (though it's not strictly enforced), so the default keeps total depth
	// manageable while still giving LLMs useful field-level detail.
	MaxRecursionDepth int
	// OmitFiles leaves out the data of mcp.v1.File messages, which a tool
	// result carries as attached files and not in its JSON.
	OmitFiles bool
}

// DiscriminatorKey is the property name of the oneof discriminator emitted in
// the nested wrapper object. It carries the protojson name of the field that is
// set within the oneof. A oneof member field literally named this is rejected
// at generation time (see messageSchema). It mirrors runtime.DiscriminatorKey
// so schema generation and the runtime transform stay in lockstep.
const DiscriminatorKey = runtime.DiscriminatorKey

// MessageSchema generates a JSON schema for a protobuf message descriptor.
// This is the main entry point for schema generation and can be used both
// at codegen time and at runtime with protoreflect.
func MessageSchema(md protoreflect.MessageDescriptor, opts SchemaOptions) map[string]any {
	return messageSchema(md, opts, nil)
}

// defaultMaxRecursionDepth is used when SchemaOptions.MaxRecursionDepth is 0.
// It mirrors runtime.DefaultMaxRecursionDepth so the encode-side stringification
// boundary matches the schema's placeholder boundary.
const defaultMaxRecursionDepth = runtime.DefaultMaxRecursionDepth

// messageSchema is the internal recursive implementation with depth-limited
// expansion. The seen map tracks how many times each message type has been
// expanded on the current recursion path. After MaxRecursionDepth expansions,
// a JSON-string placeholder is emitted instead of a full schema.
func messageSchema(md protoreflect.MessageDescriptor, opts SchemaOptions, seen map[protoreflect.FullName]int) map[string]any {
	if seen == nil {
		seen = make(map[protoreflect.FullName]int)
	}
	maxDepth := opts.MaxRecursionDepth
	if maxDepth <= 0 {
		maxDepth = defaultMaxRecursionDepth
	}
	if seen[md.FullName()] >= maxDepth {
		// Depth limit reached: emit a string placeholder. The runtime transform
		// parses it back to a JSON object before handing it to protojson.
		return map[string]any{
			"type":        "string",
			"description": fmt.Sprintf("JSON-encoded %s. Provide a JSON object as a string.", md.Name()),
		}
	}
	seen[md.FullName()]++
	defer func() { seen[md.FullName()]-- }()

	required := []string{}
	normalFields := map[string]any{}
	// oneofMembers collects member field schemas per oneof, in declaration order.
	oneofMembers := map[string]*orderedMap{}
	omitData := opts.OmitFiles && runtime.IsFile(md)

	for i := 0; i < md.Fields().Len(); i++ {
		nestedFd := md.Fields().Get(i)
		if omitData && nestedFd.Name() == runtime.FileDataField {
			continue
		}
		name := string(nestedFd.Name())

		if oneof := nestedFd.ContainingOneof(); oneof != nil && !oneof.IsSynthetic() {
			// A member literally named "which" would collide with the
			// discriminator key. Fail loudly rather than silently rename.
			if name == DiscriminatorKey {
				panic(fmt.Sprintf(
					"protoc-gen-go-mcp: oneof %q in message %q has a member field named %q, which collides with the discriminator key; rename the field",
					oneof.Name(), md.FullName(), DiscriminatorKey,
				))
			}
			members, ok := oneofMembers[string(oneof.Name())]
			if !ok {
				members = newOrderedMap()
				oneofMembers[string(oneof.Name())] = members
			}
			memberSchema := fieldSchema(nestedFd, opts, seen)
			// Keep the field's own comment (if any) and append the
			// discriminator instruction, which is load-bearing for the model.
			oneofDesc := fmt.Sprintf("The value when %s=%q.", DiscriminatorKey, name)
			if existing, ok := memberSchema["description"].(string); ok && existing != "" {
				oneofDesc = existing + " " + oneofDesc
			}
			memberSchema["description"] = oneofDesc
			members.set(name, memberSchema)
			continue
		}

		normalFields[name] = fieldSchema(nestedFd, opts, seen)
		if IsFieldRequired(nestedFd) {
			required = append(required, name)
		}
	}

	// Emit one discriminated wrapper object per oneof, in declaration order.
	// A oneof renders as a nested object keyed by the oneof name; providers
	// reject a top-level union (anyOf/oneOf) as a tool input_schema.
	for i := 0; i < md.Oneofs().Len(); i++ {
		oo := md.Oneofs().Get(i)
		if oo.IsSynthetic() {
			continue
		}
		members, ok := oneofMembers[string(oo.Name())]
		if !ok {
			continue
		}
		name := string(oo.Name())

		// "which" must be the first property the model reads, so the wrapper's
		// "properties" is an ordered map with the discriminator first.
		props := newOrderedMap()
		props.set(DiscriminatorKey, map[string]any{
			"type":        "string",
			"enum":        members.keys,
			"description": fmt.Sprintf("Which field of the %q oneof is set.", name),
		})
		for _, k := range members.keys {
			props.set(k, members.vals[k])
		}

		normalFields[name] = map[string]any{
			"type": "object",
			"description": fmt.Sprintf(
				"Exactly one of the %q group. Set %q to the chosen field name, then set only that field.",
				name, DiscriminatorKey,
			),
			"properties": props,
			"required":   []string{DiscriminatorKey},
		}
		if oneofRequired(oo) {
			required = append(required, name)
		}
	}

	return map[string]any{
		"type":       "object",
		"properties": normalFields,
		"required":   required,
	}
}

// oneofRequired reports whether a oneof carries (buf.validate.oneof).required.
func oneofRequired(oo protoreflect.OneofDescriptor) bool {
	opts := oo.Options()
	if opts == nil || !proto.HasExtension(opts, validate.E_Oneof) {
		return false
	}
	rules, _ := proto.GetExtension(opts, validate.E_Oneof).(*validate.OneofRules)
	return rules.GetRequired()
}

// orderedMap is a JSON object that marshals its entries in insertion order.
// It backs oneof wrapper "properties" so the "which" discriminator is always
// serialized first for the model to read top-to-bottom.
type orderedMap struct {
	keys []string
	vals map[string]any
}

func newOrderedMap() *orderedMap { return &orderedMap{vals: map[string]any{}} }

func (o *orderedMap) set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

func (o *orderedMap) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		val, err := json.Marshal(o.vals[k])
		if err != nil {
			return nil, err
		}
		b.Write(val)
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}

// FieldSchema generates a JSON schema for a single protobuf field descriptor.
func FieldSchema(fd protoreflect.FieldDescriptor, opts SchemaOptions) map[string]any {
	return fieldSchema(fd, opts, nil)
}

// fieldSchema is the internal implementation that threads the seen set for cycle detection.
func fieldSchema(fd protoreflect.FieldDescriptor, opts SchemaOptions, seen map[protoreflect.FullName]int) map[string]any {
	if fd.IsMap() {
		schema := mapFieldSchema(fd, opts, seen)
		applyFieldDescription(fd, schema)
		return schema
	}

	var schema map[string]any

	switch fd.Kind() {
	case protoreflect.MessageKind:
		schema = messageFieldSchema(fd, opts, seen)
	case protoreflect.EnumKind:
		schema = enumFieldSchema(fd)
	default:
		schema = scalarFieldSchema(fd)
	}

	constraints := ExtractValidateConstraints(fd)
	for key, value := range constraints {
		schema[key] = value
	}

	if fd.IsList() {
		schema = map[string]any{
			"type":  "array",
			"items": schema,
		}
	}
	applyFieldDescription(fd, schema)
	return schema
}

// applyFieldDescription copies the field's leading proto comment into the
// schema's "description". A generated description already present (well-known
// type hints, recursion placeholders) is kept and appended after the comment,
// since those carry input-format instructions for the model.
func applyFieldDescription(fd protoreflect.FieldDescriptor, schema map[string]any) {
	comment := fieldComment(fd)
	if comment == "" {
		return
	}
	if existing, ok := schema["description"].(string); ok && existing != "" {
		comment = comment + " " + existing
	}
	schema["description"] = comment
}

// fieldComment returns the field's leading comment, cleaned and trimmed.
// Descriptors without source info (e.g. compiled Go descriptors at runtime)
// yield "".
func fieldComment(fd protoreflect.FieldDescriptor) string {
	loc := fd.ParentFile().SourceLocations().ByDescriptor(fd)
	return strings.TrimSpace(CleanComment(loc.LeadingComments))
}

func mapFieldSchema(fd protoreflect.FieldDescriptor, opts SchemaOptions, seen map[protoreflect.FullName]int) map[string]any {
	keyType := fd.MapKey().Kind()
	keyConstraints := map[string]any{"type": "string"}

	switch keyType {
	case protoreflect.BoolKind:
		keyConstraints["enum"] = []string{"true", "false"}
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		keyConstraints["pattern"] = "^(0|[1-9]\\d*)$"
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		keyConstraints["pattern"] = "^-?(0|[1-9]\\d*)$"
	}

	return map[string]any{
		"type":                 "object",
		"propertyNames":        keyConstraints,
		"additionalProperties": fieldSchema(fd.MapValue(), opts, seen),
	}
}

func messageFieldSchema(fd protoreflect.FieldDescriptor, opts SchemaOptions, seen map[protoreflect.FullName]int) map[string]any {
	fullName := string(fd.Message().FullName())
	switch fullName {
	case "google.protobuf.Timestamp":
		return map[string]any{"type": []string{"string", "null"}, "format": "date-time"}
	case "google.protobuf.Duration":
		return map[string]any{"type": []string{"string", "null"}, "pattern": `^-?[0-9]+(\.[0-9]+)?s$`}
	case "google.protobuf.Struct":
		return map[string]any{
			"type":                 "object",
			"additionalProperties": true,
		}
	case "google.protobuf.Value":
		return map[string]any{
			"description": "represents a google.protobuf.Value, a dynamic JSON value (string, number, boolean, array, object).",
		}
	case "google.protobuf.ListValue":
		return map[string]any{
			"type":        "array",
			"description": "represents a google.protobuf.ListValue, a JSON array of values.",
			"items":       map[string]any{},
		}
	case "google.protobuf.FieldMask":
		return map[string]any{"type": "string"}
	case "google.protobuf.Any":
		return map[string]any{
			"type": []string{"object", "null"},
			"properties": map[string]any{
				"@type": map[string]any{"type": "string"},
				"value": map[string]any{},
			},
			"required": []string{"@type"},
		}
	case "google.protobuf.DoubleValue", "google.protobuf.FloatValue",
		"google.protobuf.Int32Value", "google.protobuf.UInt32Value":
		return map[string]any{"type": []string{"number", "null"}}
	case "google.protobuf.Int64Value", "google.protobuf.UInt64Value":
		return map[string]any{"type": []string{"string", "null"}}
	case "google.protobuf.StringValue":
		return map[string]any{"type": []string{"string", "null"}}
	case "google.protobuf.BoolValue":
		return map[string]any{"type": []string{"boolean", "null"}}
	case "google.protobuf.BytesValue":
		return map[string]any{"type": []string{"string", "null"}, "format": "byte"}
	default:
		return messageSchema(fd.Message(), opts, seen)
	}
}

func enumFieldSchema(fd protoreflect.FieldDescriptor) map[string]any {
	var values []string
	for i := 0; i < fd.Enum().Values().Len(); i++ {
		values = append(values, string(fd.Enum().Values().Get(i).Name()))
	}
	return map[string]any{
		"type": "string",
		"enum": values,
	}
}

func scalarFieldSchema(fd protoreflect.FieldDescriptor) map[string]any {
	schema := map[string]any{
		"type": KindToType(fd.Kind()),
	}
	if fd.Kind() == protoreflect.BytesKind {
		schema["contentEncoding"] = "base64"
		schema["format"] = "byte"
	}
	return schema
}

// KindToType converts a protobuf field kind to a JSON Schema type string.
func KindToType(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return "boolean"
	case protoreflect.StringKind:
		return "string"
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return "integer"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "string"
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return "number"
	case protoreflect.BytesKind:
		return "string"
	case protoreflect.EnumKind:
		return "string"
	default:
		return "string"
	}
}

// IsFieldRequired checks if a field is marked required, either via the
// (google.api.field_behavior) = REQUIRED annotation or via
// (buf.validate.field).required = true.
func IsFieldRequired(fd protoreflect.FieldDescriptor) bool {
	if proto.HasExtension(fd.Options(), annotations.E_FieldBehavior) {
		behaviors := proto.GetExtension(fd.Options(), annotations.E_FieldBehavior).([]annotations.FieldBehavior)
		for _, behavior := range behaviors {
			if behavior == annotations.FieldBehavior_REQUIRED {
				return true
			}
		}
	}
	if proto.HasExtension(fd.Options(), validate.E_Field) {
		if rules, ok := proto.GetExtension(fd.Options(), validate.E_Field).(*validate.FieldRules); ok && rules.GetRequired() {
			return true
		}
	}
	return false
}

// ExtractValidateConstraints reads buf.validate constraints from a field
// and returns corresponding JSON Schema constraint keywords.
func ExtractValidateConstraints(fd protoreflect.FieldDescriptor) map[string]any {
	constraints := make(map[string]any)

	if !proto.HasExtension(fd.Options(), validate.E_Field) {
		return constraints
	}

	fieldConstraints := proto.GetExtension(fd.Options(), validate.E_Field).(*validate.FieldRules)
	if fieldConstraints == nil {
		return constraints
	}

	if stringRules := fieldConstraints.GetString(); stringRules != nil {
		if stringRules.GetUuid() {
			constraints["format"] = "uuid"
		}
		if stringRules.GetEmail() {
			constraints["format"] = "email"
		}
		if pattern := stringRules.GetPattern(); pattern != "" {
			constraints["pattern"] = pattern
		}
		if stringRules.HasMinLen() {
			constraints["minLength"] = int(stringRules.GetMinLen())
		}
		if stringRules.HasMaxLen() {
			constraints["maxLength"] = int(stringRules.GetMaxLen())
		}
		if in := stringRules.GetIn(); len(in) > 0 {
			constraints["enum"] = in
		}
	}

	if int32Rules := fieldConstraints.GetInt32(); int32Rules != nil {
		if int32Rules.HasGt() {
			constraints["minimum"] = int(int32Rules.GetGt()) + 1
		} else if int32Rules.HasGte() {
			constraints["minimum"] = int(int32Rules.GetGte())
		}
		if int32Rules.HasLt() {
			constraints["maximum"] = int(int32Rules.GetLt()) - 1
		} else if int32Rules.HasLte() {
			constraints["maximum"] = int(int32Rules.GetLte())
		}
	}

	if int64Rules := fieldConstraints.GetInt64(); int64Rules != nil {
		if int64Rules.HasGt() {
			constraints["minimum"] = int(int64Rules.GetGt()) + 1
		} else if int64Rules.HasGte() {
			constraints["minimum"] = int(int64Rules.GetGte())
		}
		if int64Rules.HasLt() {
			constraints["maximum"] = int(int64Rules.GetLt()) - 1
		} else if int64Rules.HasLte() {
			constraints["maximum"] = int(int64Rules.GetLte())
		}
	}

	if uint32Rules := fieldConstraints.GetUint32(); uint32Rules != nil {
		if uint32Rules.HasGt() {
			constraints["minimum"] = int(uint32Rules.GetGt()) + 1
		} else if uint32Rules.HasGte() {
			constraints["minimum"] = int(uint32Rules.GetGte())
		}
		if uint32Rules.HasLt() {
			constraints["maximum"] = int(uint32Rules.GetLt()) - 1
		} else if uint32Rules.HasLte() {
			constraints["maximum"] = int(uint32Rules.GetLte())
		}
	}

	if uint64Rules := fieldConstraints.GetUint64(); uint64Rules != nil {
		if uint64Rules.HasGt() {
			constraints["minimum"] = int(uint64Rules.GetGt()) + 1
		} else if uint64Rules.HasGte() {
			constraints["minimum"] = int(uint64Rules.GetGte())
		}
		if uint64Rules.HasLt() {
			constraints["maximum"] = int(uint64Rules.GetLt()) - 1
		} else if uint64Rules.HasLte() {
			constraints["maximum"] = int(uint64Rules.GetLte())
		}
	}

	if floatRules := fieldConstraints.GetFloat(); floatRules != nil {
		if floatRules.HasGt() {
			constraints["exclusiveMinimum"] = float64(floatRules.GetGt())
		} else if floatRules.HasGte() {
			constraints["minimum"] = float64(floatRules.GetGte())
		}
		if floatRules.HasLt() {
			constraints["exclusiveMaximum"] = float64(floatRules.GetLt())
		} else if floatRules.HasLte() {
			constraints["maximum"] = float64(floatRules.GetLte())
		}
	}

	if doubleRules := fieldConstraints.GetDouble(); doubleRules != nil {
		if doubleRules.HasGt() {
			constraints["exclusiveMinimum"] = doubleRules.GetGt()
		} else if doubleRules.HasGte() {
			constraints["minimum"] = doubleRules.GetGte()
		}
		if doubleRules.HasLt() {
			constraints["exclusiveMaximum"] = doubleRules.GetLt()
		} else if doubleRules.HasLte() {
			constraints["maximum"] = doubleRules.GetLte()
		}
	}

	return constraints
}

// CleanComment removes tool-specific comment prefixes (buf:lint, @ignore-comment).
func CleanComment(comment string) string {
	var cleanedLines []string
	strippedPrefixes := []string{"buf:lint:", "@ignore-comment"}
outer:
	for _, line := range strings.Split(comment, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, strip := range strippedPrefixes {
			if strings.HasPrefix(trimmed, strip) {
				continue outer
			}
		}
		cleanedLines = append(cleanedLines, trimmed)
	}
	return strings.Join(cleanedLines, "\n")
}

// Base36String encodes a byte slice as a base-36 string.
func Base36String(b []byte) string {
	n := new(big.Int).SetBytes(b)
	return n.Text(36)
}

// MangleHeadIfTooLong truncates a tool name if it exceeds maxLen,
// using a hash prefix + the tail of the name (most specific part).
func MangleHeadIfTooLong(name string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if len(name) <= maxLen {
		return name
	}
	hash := sha256.Sum256([]byte(name))
	fullHash := Base36String(hash[:])
	hashPrefix := fullHash
	if len(hashPrefix) > 10 {
		hashPrefix = hashPrefix[:10]
	}
	// Providers disagree on the leading character of a tool name: Gemini
	// requires a letter or underscore, while OpenAI and Anthropic also
	// accept digits. A base-36 hash can start with a digit, and a mangled
	// name leads with the hash -- Gemini then rejects the entire request
	// with "Invalid function name". Map a leading digit onto 'g'..'p' so
	// the name is valid on every provider; hashes that already start with
	// a letter are unchanged, keeping existing tool names stable.
	if c := hashPrefix[0]; c >= '0' && c <= '9' {
		hashPrefix = string('g'+(c-'0')) + hashPrefix[1:]
	}
	if maxLen <= len(hashPrefix) {
		return hashPrefix[:maxLen]
	}
	available := maxLen - len(hashPrefix) - 1
	if available <= 0 {
		return hashPrefix
	}
	tail := name[len(name)-available:]
	return hashPrefix + "_" + tail
}

// ToolForMethod generates the MCP tool definition for a given RPC method
// descriptor (input and output JSON schemas, name, description and
// annotations).
func ToolForMethod(method protoreflect.MethodDescriptor, comment string) runtime.Tool {
	toolName := ToolNameForMethod(method)
	description := CleanComment(comment)

	return runtime.Tool{
		Name:            toolName,
		Description:     description,
		RawInputSchema:  marshalTopLevelSchema(method.Input(), SchemaOptions{}),
		RawOutputSchema: marshalTopLevelSchema(method.Output(), SchemaOptions{OmitFiles: true}),
		Annotations:     ToolAnnotationsForMethod(method),
	}
}

// marshalTopLevelSchema generates and marshals a JSON schema for a top-level
// message (RPC input or output). It forces the top-level "type" to plain
// "object" so the schema satisfies MCP's requirement even when the underlying
// MessageSchema would emit a nullable type.
func marshalTopLevelSchema(md protoreflect.MessageDescriptor, opts SchemaOptions) json.RawMessage {
	schema := MessageSchema(md, opts)
	schema["type"] = "object"
	marshaled, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	return json.RawMessage(marshaled)
}
