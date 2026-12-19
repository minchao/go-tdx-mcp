package mcpserver

import (
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

func mustSchemaFor[T any](customize func(*jsonschema.Schema)) *jsonschema.Schema {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("build jsonschema for %T: %v", *new(T), err))
	}
	if customize != nil {
		customize(s)
	}
	return s
}

func setEnum(s *jsonschema.Schema, prop string, values ...string) {
	p := s.Properties[prop]
	if p == nil {
		panic(fmt.Sprintf("schema property %q not found", prop))
	}
	enum := make([]any, len(values))
	for i, v := range values {
		enum[i] = v
	}
	p.Enum = enum
}

// setItemsEnum restricts the items of an array property.
func setItemsEnum(s *jsonschema.Schema, prop string, values ...string) {
	p := s.Properties[prop]
	if p == nil || p.Items == nil {
		panic(fmt.Sprintf("schema array property %q not found", prop))
	}
	enum := make([]any, len(values))
	for i, v := range values {
		enum[i] = v
	}
	p.Items.Enum = enum
}

func setDefault(s *jsonschema.Schema, prop string, val any) {
	p := s.Properties[prop]
	if p == nil {
		panic(fmt.Sprintf("schema property %q not found", prop))
	}
	b, err := json.Marshal(val)
	if err != nil {
		panic(fmt.Sprintf("marshal default for %q: %v", prop, err))
	}
	p.Default = json.RawMessage(b)
}

func setIntRange(s *jsonschema.Schema, prop string, minVal, maxVal float64, def int) {
	p := s.Properties[prop]
	if p == nil {
		panic(fmt.Sprintf("schema property %q not found", prop))
	}
	p.Minimum = &minVal
	p.Maximum = &maxVal
	setDefault(s, prop, def)
}

func setIntEnum(s *jsonschema.Schema, prop string, values ...int) {
	p := s.Properties[prop]
	if p == nil {
		panic(fmt.Sprintf("schema property %q not found", prop))
	}
	enum := make([]any, len(values))
	for i, v := range values {
		enum[i] = v
	}
	p.Enum = enum
}
