package feature

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// constructorNames reads the exported functions of constructors.go.
func constructorNames(t *testing.T) []string {
	f, err := parser.ParseFile(token.NewFileSet(), "constructors.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.IsExported() {
			out = append(out, fn.Name.Name)
		}
	}
	if len(out) < 40 {
		t.Fatalf("found only %d constructors", len(out))
	}
	return out
}
