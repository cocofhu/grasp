package app

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workflow/internal/fixture"
)

func TestGraphsEqual_nilVsEmpty(t *testing.T) {
	a := models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input", Config: nil}},
		Edges: nil,
	}
	b := models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input", Config: map[string]any{}}},
		Edges: []models.Edge{},
	}
	if !GraphsEqual(a, b) {
		t.Fatal("nil config/edges should equal empty")
	}
}

func TestGraphsEqual_detectsNodeChange(t *testing.T) {
	a := fixture.ValidGraph()
	b := fixture.ValidGraph()
	b.Nodes[0].Label = "Renamed"
	if GraphsEqual(a, b) {
		t.Fatal("label change should differ")
	}
}

func TestGraphsEqual_detectsConfigChange(t *testing.T) {
	a := fixture.ValidGraph()
	b := fixture.ValidGraph()
	b.Nodes[1].Config = map[string]any{"results": []any{"{{artifact(\"x.md\")}}"}}
	if GraphsEqual(a, b) {
		t.Fatal("config change should differ")
	}
}

func TestGraphsEqual_missingOutputResultsEqualsEmpty(t *testing.T) {
	missing := fixture.ValidGraph()
	missing.Nodes[1].Config = map[string]any{}
	empty := fixture.ValidGraph()
	empty.Nodes[1].Config = map[string]any{"results": []any{}}
	if !GraphsEqual(missing, empty) {
		t.Fatal("missing results should equal empty results")
	}
	singular := fixture.ValidGraph()
	singular.Nodes[1].Config = map[string]any{"result": "{{artifact(\"x.md\")}}"}
	plural := fixture.ValidGraph()
	plural.Nodes[1].Config = map[string]any{"results": []any{"{{artifact(\"x.md\")}}"}}
	if GraphsEqual(singular, plural) {
		t.Fatal("singular result is not an alias of results")
	}
}

func TestGraphsEqual_variablesOrderAndLiftShape(t *testing.T) {
	a := fixture.ValidGraph()
	a.Variables = []models.Variable{{Name: "x", Type: "string", Value: "1"}}
	b := fixture.ValidGraph()
	b.Variables = []models.Variable{{Name: "x", Type: "string", Value: "1"}}
	if !GraphsEqual(a, b) {
		t.Fatal("same variables should equal")
	}
	b.Variables[0].Value = "2"
	if GraphsEqual(a, b) {
		t.Fatal("variable value change should differ")
	}
}

func TestGraphsEqual_positionMatters(t *testing.T) {
	a := fixture.ValidGraph()
	b := fixture.ValidGraph()
	b.Nodes[0].Position = models.Position{X: 10, Y: 20}
	if GraphsEqual(a, b) {
		t.Fatal("position change should differ")
	}
}
