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

func TestYamlMarshalCommentsNestedPointers(t *testing.T) {
	type child struct {
		Value string `yaml:"value" helptext:"nested value"`
	}
	type config struct {
		Child *child             `yaml:"child" helptext:"optional child"`
		Map   *map[string]string `yaml:"map" helptext:"optional map"`
	}
	values := map[string]string{"key": "value"}
	populated := config{Child: &child{Value: "configured"}, Map: &values}
	want := "# optional child\nchild:\n    # nested value\n    value: configured\n" +
		"# optional map\nmap:\n    key: value\n"
	for name, value := range map[string]any{"literal": populated, "pointer": &populated} {
		t.Run(name, func(t *testing.T) {
			out, err := RenderWorkflowConfig(value)
			assert.NilError(t, err)
			assert.Equal(t, string(out), want)
		})
	}
	t.Run("nil fields", func(t *testing.T) {
		out, err := RenderWorkflowConfig(config{})
		assert.NilError(t, err)
		assert.Equal(t, string(out), "# optional child\nchild: null\n# optional map\nmap: null\n")
	})
}

func TestYamlMarshalCommentsMappingKeysAndTagOptions(t *testing.T) {
	type child struct {
		Value string `yaml:"value,omitempty" helptext:"nested value"`
	}
	type config struct {
		Enabled *bool  `yaml:"enabled" helptext:"optional flag"`
		Child   *child `yaml:"child,omitempty" helptext:"optional child"`
		Flow    child  `yaml:"flow,flow" helptext:"flow child"`
		Hidden  string `yaml:"-" helptext:"hidden field"`
	}
	out, err := RenderWorkflowConfig(config{
		Child: &child{Value: "configured"},
		Flow:  child{Value: "flow value"},
	})
	assert.NilError(t, err)
	// The nullable scalar must not supply the type for the following mapping.
	// Tag options and flow style must still preserve each nested field's comment.
	assert.Equal(t, string(out), `# optional flag
enabled: null
# optional child
child:
    # nested value
    value: configured
# flow child
flow: {
    # nested value
    value: flow value}
`)
}
