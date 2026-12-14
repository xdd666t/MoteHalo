package contract

import (
	"testing"
)

type sampleChild struct {
	Code string `json:"code" desc:"子编码"`
}

type samplePayload struct {
	Name  string       `json:"name" desc:"名称"`
	Count int          `json:"count,omitempty"`
	Child *sampleChild `json:"child,omitempty"`
	Tags  []string     `json:"tags,omitempty"`
	Skip  string       `json:"-"`
}

func TestSchemaOfReflectsStructTagsAndRequired(t *testing.T) {
	s := SchemaOf(samplePayload{})
	if s["type"] != "object" {
		t.Fatalf("expected object schema, got %+v", s)
	}
	props, ok := s["properties"].(map[string]any)
	if !ok {
		t.Fatalf("expected properties map, got %T", s["properties"])
	}
	if _, skipped := props["Skip"]; skipped {
		t.Fatalf("expected json:\"-\" field to be omitted")
	}
	nameSchema, _ := props["name"].(map[string]any)
	if nameSchema["type"] != "string" || nameSchema["description"] != "名称" {
		t.Fatalf("unexpected name schema: %+v", nameSchema)
	}
	req, _ := s["required"].([]string)
	if len(req) != 1 || req[0] != "name" {
		t.Fatalf("expected required=[name], got %+v", req)
	}
}
