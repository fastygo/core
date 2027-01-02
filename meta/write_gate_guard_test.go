package meta

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMetaWritesUseWriteGate(t *testing.T) {
	allowed := map[string]bool{
		"exec":       true,
		"beginTx":    true,
		"execDB":     true,
		"Open":       true,
		"openPostgres": true,
		"migrate":    true,
		"renameLegacyPrefix": true,
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if sel.Sel.Name != "ExecContext" && sel.Sel.Name != "BeginTx" {
					return true
				}
				if allowed[fn.Name.Name] {
					return true
				}
				// Writes inside an already gated transaction use the transaction handle.
				if sel.Sel.Name == "ExecContext" {
					if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "Tx" {
						return true
					}
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "tx" {
						return true
					}
				}
				t.Errorf("%s: %s calls %s outside the write gate", name, fn.Name.Name, sel.Sel.Name)
				return true
			})
		}
	}
}
