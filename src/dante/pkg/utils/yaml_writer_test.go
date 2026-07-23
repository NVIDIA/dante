// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestYamlMarshalCommentsBasics(t *testing.T) {
	type nestStruct struct {
		Baz         bool   `helptext:"inner baz"`
		EmptyString string `helptext:"this is empty"`
	}
	type testStruct struct {
		Foo    int               `yaml:"foo_key" helptext:"foo is an int"`
		Bar    string            // No helptext here - do we get what we expect?
		Nested nestStruct        `helptext:"this is for a field"`
		Map    map[string]string `helptext:"I am a map"`
		Slice  []int             `helptext:"and I am a slice"`
	}
	s := testStruct{
		Foo: 100,
		Bar: "bar",
		Nested: nestStruct{
			Baz: true,
		},
		Map:   map[string]string{"key": "value"},
		Slice: []int{0, 1, 2},
	}
	out, err := RenderWorkflowConfig(s)
	assert.NilError(t, err)
	target := `# foo is an int
foo_key: 100
bar: bar
# this is for a field
nested:
    # inner baz
    baz: true
    # this is empty
    emptystring: ""
# I am a map
map:
    key: value
# and I am a slice
slice:
    - 0
    - 1
    - 2
`

	t.Log("TARGET: \n", target)
	t.Log("GOT: \n", string(out))
	assert.DeepEqual(t, string(out), target)
}
