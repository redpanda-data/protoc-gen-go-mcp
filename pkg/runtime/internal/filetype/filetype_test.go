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

package filetype

import (
	"strings"
	"testing"
)

func TestImage(t *testing.T) {
	for in, want := range map[string]string{
		"image/png":              "image/png",
		"Image/PNG":              "image/png",
		"image/png; charset=bin": "image/png",
		"image/":                 "",
		"":                       "",
		"application/pdf":        "",
	} {
		got, err := Image(in)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("Image(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestImageCapsTheTypeInItsError(t *testing.T) {
	_, err := Image(strings.Repeat("x", 10_000))
	if err == nil || len(err.Error()) > 200 {
		t.Fatalf("want a short error, got %v", err)
	}
}
