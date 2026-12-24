package main

import (
	"fmt"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Connect joins already constructed capabilities. Unlike Register it cannot
// publish a new output, so even mutual bindings cannot create a provider cycle.
func (e *entry) readConnect(pkg *packages.Package) error {
	scope := pkg.Types.Scope()
	in := scope.Lookup("Bindings")
	out := scope.Lookup("Outputs")
	fn, _, _ := types.LookupFieldOrMethod(out.Type(), true, pkg.Types, "Connect")
	if fn == nil && in == nil {
		return nil
	}
	if method, ok := fn.(*types.Func); ok && in != nil {
		sig := method.Signature()
		// A pointer receiver could replace an already validated output, so
		// constructors and late consumers would see different capabilities.
		if types.Identical(sig.Recv().Type(), out.Type()) && !sig.Variadic() &&
			sig.Params().Len() == 1 && types.Identical(sig.Params().At(0).Type(), in.Type()) &&
			sig.Results().Len() == 1 && types.Identical(sig.Results().At(0).Type(), types.Universe.Lookup("error").Type()) {
			fields, err := readFields(pkg, "Bindings")
			if err != nil {
				return err
			}
			e.connect = &entry{inputs: fields}
			return nil
		}
	}
	return fmt.Errorf("%s: expected func (Outputs) Connect(Bindings) error", pkg.PkgPath)
}

func (e *entry) renderConnect(body *strings.Builder, name, variable string) {
	if e == nil || e.connect == nil {
		return
	}
	fmt.Fprintf(body, "if err:=%s.Connect(%s.Bindings{%s});err!=nil{return fmt.Errorf(%q,err)}\n", variable, e.alias, e.connect.argumentsFor(e.alias+".Bindings"), "connect "+name+": %w")
}
