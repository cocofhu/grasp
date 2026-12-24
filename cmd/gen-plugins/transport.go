package main

import (
	"fmt"
	"go/types"
)

// Reuse the type universe of the selected plugins. Loading the generated
// transport packages as additional roots would require the previous product's
// removed adapters to still exist during regeneration.
type packageTypes map[string]*types.Package

func (pkgs packageTypes) transportType(path, name string) (types.Type, error) {
	if pkg := pkgs[modulePath+"plugins/"+path]; pkg != nil {
		if obj, ok := pkg.Scope().Lookup(name).(*types.TypeName); ok {
			return obj.Type(), nil
		}
	}
	return nil, fmt.Errorf("missing transport type %s.%s", path, name)
}

// Test the same assignments the generated calls make. An adapter may take a
// narrower interface, but the actual host must implement every required method.
func (pkgs packageTypes) validate(path, name string, sig *types.Signature, takesHost bool) error {
	hostPath, hostName, hostIndex := "mcp/host", "Host", 0
	if name == "Mount" {
		groups, err := pkgs.transportType("http/mount", "Groups")
		if err != nil {
			return err
		}
		if err := checkAdapterArgument(path, name, sig, 0, groups); err != nil {
			return err
		}
		hostPath, hostName, hostIndex = "http/handlers", "Handlers", 1
	} else {
		tool, err := pkgs.transportType("agent/api/tool", "Tool")
		if err != nil {
			return fmt.Errorf("%s.%s result: %w", path, name, err)
		}
		if got := sig.Results().At(0).Type(); !types.AssignableTo(got, types.NewSlice(tool)) {
			return fmt.Errorf("%s.%s result must be assignable to []%s, got %s", path, name, tool, got)
		}
	}
	if !takesHost {
		return nil
	}
	host, err := pkgs.transportType(hostPath, hostName)
	if err != nil {
		return err
	}
	return checkAdapterArgument(path, name, sig, hostIndex, types.NewPointer(host))
}

func checkAdapterArgument(path, name string, sig *types.Signature, i int, actual types.Type) error {
	want := sig.Params().At(i).Type()
	if !types.AssignableTo(actual, want) {
		return fmt.Errorf("%s.%s argument %d expects %s, cannot accept %s", path, name, i+1, want, actual)
	}
	return nil
}
