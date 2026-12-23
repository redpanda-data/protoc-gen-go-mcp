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

// Package filetype decides which files the MCP adapters can send.
package filetype

import (
	"fmt"
	"mime"
	"strings"
)

// Image returns mimeType's normalized form if it is an image type.
func Image(mimeType string) (string, error) {
	normalized, _, err := mime.ParseMediaType(mimeType)
	if err != nil || !strings.HasPrefix(normalized, "image/") {
		return "", fmt.Errorf("tool result has an unsupported file type %.64q", mimeType)
	}
	return normalized, nil
}
