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

// Package filetype picks the MCP content block each file is sent as.
package filetype

import (
	"errors"
	"fmt"
	"mime"
	"strings"

	"github.com/redpanda-data/protoc-gen-go-mcp/pkg/runtime"
)

// Kind is the MCP content block a file is sent as.
type Kind int

const (
	Resource Kind = iota
	Image
	Audio
)

// Classify returns file's kind and normalized media type. It fails on a file
// that no block can carry: an invalid type, no data, or a resource without a URI.
func Classify(file runtime.File) (Kind, string, error) {
	mimeType, _, err := mime.ParseMediaType(file.MIMEType)
	if err != nil || !strings.Contains(mimeType, "/") {
		return 0, "", fmt.Errorf("tool result file has an invalid type %.64q", file.MIMEType)
	}
	if len(file.Data) == 0 {
		return 0, "", errors.New("tool result file is empty")
	}
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return Image, mimeType, nil
	case strings.HasPrefix(mimeType, "audio/"):
		return Audio, mimeType, nil
	case file.URI == "":
		return 0, "", fmt.Errorf("tool result file of type %.64q needs a URI", mimeType)
	default:
		return Resource, mimeType, nil
	}
}
