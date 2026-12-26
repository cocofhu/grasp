package toolregtest

import (
	"reflect"

	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

// InstallArtifacts fills the generated provider inputs when selected. Tests in
// other plugins must also compile when the entire Artifact field is absent.
func InstallArtifacts[I any](host interface {
	ToolInputs() I
	InstallTools(I) error
}, store toolregistry.ArtifactStore, files toolregistry.ArtifactFiles) {
	inputs := host.ToolInputs()
	field := reflect.ValueOf(&inputs).Elem().FieldByName("Artifact")
	if field.IsValid() {
		if store != nil {
			field.FieldByName("Store").Set(reflect.ValueOf(store))
		}
		if files != nil {
			field.FieldByName("Files").Set(reflect.ValueOf(files))
		}
	}
	if err := host.InstallTools(inputs); err != nil {
		panic(err)
	}
}
