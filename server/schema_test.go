package server

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// schemaPath is the JSON schema of the configuration file. Editors use it to
// check the file while it is written; the server checks it at startup.
const schemaPath = "../schema/norn-config.schema.json"

func loadSchema(t *testing.T) (*jsonschema.Schema, map[string]any) {
	t.Helper()
	file, err := os.Open(schemaPath)
	require.NoError(t, err)
	defer func() { _ = file.Close() }()
	document, err := jsonschema.UnmarshalJSON(file)
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource(schemaPath, document))
	schema, err := compiler.Compile(schemaPath)
	require.NoError(t, err)
	return schema, document.(map[string]any)
}

// validateYAML checks a YAML document against the schema, the way an editor
// does it: the keys of a mapping are strings, also the channel indices.
func validateYAML(t *testing.T, schema *jsonschema.Schema, data string) error {
	t.Helper()
	var document any
	require.NoError(t, yaml.Unmarshal([]byte(data), &document))
	return schema.Validate(stringKeys(document))
}

func stringKeys(value any) any {
	switch v := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(v))
		for key, item := range v {
			result[key] = stringKeys(item)
		}
		return result
	case map[any]any:
		result := make(map[string]any, len(v))
		for key, item := range v {
			result[fmt.Sprint(key)] = stringKeys(item)
		}
		return result
	case []any:
		result := make([]any, len(v))
		for i, item := range v {
			result[i] = stringKeys(item)
		}
		return result
	default:
		return value
	}
}

// yamlFields returns the YAML keys of the fields of a struct type.
func yamlFields(structType reflect.Type) []string {
	var fields []string
	for i := range structType.NumField() {
		fields = append(fields, strings.Split(structType.Field(i).Tag.Get("yaml"), ",")[0])
	}
	slices.Sort(fields)
	return fields
}

func propertyNames(t *testing.T, schema map[string]any) []string {
	t.Helper()
	properties, ok := schema["properties"].(map[string]any)
	require.True(t, ok, "the schema has no properties")
	var names []string
	for name := range properties {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestTheSchemaKnowsTheFieldsOfTheTags(t *testing.T) {
	_, document := loadSchema(t)
	channel := document["$defs"].(map[string]any)["channel"].(map[string]any)

	require.Equal(t, yamlFields(reflect.TypeFor[Tags]()), propertyNames(t, document))
	require.Equal(t, yamlFields(reflect.TypeFor[ChannelTags]()), propertyNames(t, channel))
}

// The schema and the server agree on what a valid file is, except for what
// only the server can check.
func TestTheSchemaAndTheServerAgree(t *testing.T) {
	schema, _ := loadSchema(t)
	tests := []struct {
		name string
		data string
		// schemaOK and serverOK tell whether the schema and parseTags accept it
		schemaOK, serverOK bool
	}{
		{"example", exampleTags, true, true},
		{"only the location", "location: Lab 2\n", true, true},
		{"misspelt top level key", "locaton: Lab 2\n", false, false},
		{"flow style", "channels:\n  2: { label: x, purpose: power, supply: psu-a }\n", true, true},
		{"misspelt channel key", "channels:\n  1:\n    lable: x\n", false, false},
		{"label is a number", "channels:\n  1:\n    label: \"2\"\n", false, false},
		{"label starts with a number", "channels:\n  1:\n    label: 2a\n", true, true},
		{"label is no string", "channels:\n  1:\n    label: [a, b]\n", false, false},
		{"index is no number", "channels:\n  power:\n    label: x\n", false, false},
		{"boot-mode", "channels:\n  3: { label: dut-boot, purpose: boot-mode }\n", true, true},
		{"boot is no purpose", "channels:\n  3: { purpose: boot }\n", false, false},
		{"unknown purpose", "channels:\n  1:\n    purpose: rest\n", false, false},
		{"purpose is a list", "channels:\n  1:\n    purpose: [power]\n", false, false},
		{"protected", "channels:\n  1: { label: host, protected: true }\n", true, true},
		{"protected is no bool", "channels:\n  1: { protected: yes please }\n", false, false},
		{"written by the server", "channels:\n  1: { updated_at: \"2026-12-04T16:30:00Z\", updated_by: me }\n", true, true},
		{"same supply twice", "channels:\n  1: { supply: a }\n  2: { supply: a }\n", true, true},
		// Channel 0 does not exist on any device: the schema rejects it, the
		// server when it compares the tags with the device.
		{"index 0", "channels:\n  0:\n    label: x\n", false, true},
		// JSON Schema cannot compare the values of different channels
		{"same label twice", "channels:\n  1:\n    label: x\n  2:\n    label: x\n", true, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateYAML(t, schema, test.data)
			require.Equal(t, test.schemaOK, err == nil, "schema: %v", err)
			_, err = parseTags([]byte(test.data))
			require.Equal(t, test.serverOK, err == nil, "server: %v", err)
		})
	}
}

// The purposes the schema allows are the ones the server allows.
func TestTheSchemaKnowsThePurposes(t *testing.T) {
	_, document := loadSchema(t)
	channel := document["$defs"].(map[string]any)["channel"].(map[string]any)
	purpose := channel["properties"].(map[string]any)["purpose"].(map[string]any)
	var allowed []string
	for _, value := range purpose["enum"].([]any) {
		allowed = append(allowed, value.(string))
	}
	require.Equal(t, Purposes, allowed)
}

func TestTheExampleInTheReadmeIsValid(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	match := regexp.MustCompile("(?s)### Tags.*?```yaml\n(.*?)```").FindSubmatch(readme)
	require.NotNil(t, match, "no YAML example in the tags section of the README")

	schema, _ := loadSchema(t)
	require.NoError(t, validateYAML(t, schema, string(match[1])))
	_, err = parseTags(match[1])
	require.NoError(t, err)
}
