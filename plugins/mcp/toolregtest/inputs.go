package toolregtest

import (
	"reflect"

	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

// SetArtifacts populates the optional provider without disturbing other tools.
// Tests must compile when pruning removes the entire Artifact field.
func SetArtifacts(inputs any, store toolregistry.ArtifactStore, files toolregistry.ArtifactFiles) {
	field := reflect.ValueOf(inputs).Elem().FieldByName("Artifact")
	if !field.IsValid() {
		return
	}
	if store != nil {
		field.FieldByName("Store").Set(reflect.ValueOf(store))
	}
	if files != nil {
		field.FieldByName("Files").Set(reflect.ValueOf(files))
	}
}

// SetReferences binds only products with the generated Reference field.
func SetReferences(inputs any, reader toolregistry.ReferenceReader) {
	field := reflect.ValueOf(inputs).Elem().FieldByName("Reference")
	if field.IsValid() && reader != nil {
		field.FieldByName("Reader").Set(reflect.ValueOf(reader))
	}
}
