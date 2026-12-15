// Command backend-semantic-constant-gate rejects raw string literals at
// identity-sensitive Runtime and project-backend boundaries.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type diagnostic struct {
	file    string
	line    int
	column  int
	message string
}

var semanticFieldsByType = map[string]map[string]bool{
	"HandlerDescriptor": {
		"ActionKey": true, "ObjectKey": true, "Kind": true, "RiskLevel": true,
		"AuditEvent": true, "HandlerRevision": true, "InputType": true, "OutputType": true,
	},
	"ActionObjectCapability": {"ObjectKey": true, "Operations": true},
	"RecordQuery":            {"ObjectKey": true},
	"RecordMutation":         {"ObjectKey": true},
	"ActionRequest":          {"ActionKey": true, "ObjectKey": true},
	"ExecutionIdentity":      {"ActionKey": true, "ObjectKey": true},
	"BusinessError":          {"Code": true},
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-semantic-constant-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend semantic constant gate: resolve project directory: %v\n", err)
		os.Exit(2)
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		fmt.Fprintf(os.Stderr, "backend semantic constant gate: project directory is unavailable: %s\n", root)
		os.Exit(2)
	}
	diagnostics, err := inspectProject(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("backend semantic constant gate passed: %s\n", root)
		return
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		if diagnostics[i].file != diagnostics[j].file {
			return diagnostics[i].file < diagnostics[j].file
		}
		if diagnostics[i].line != diagnostics[j].line {
			return diagnostics[i].line < diagnostics[j].line
		}
		return diagnostics[i].column < diagnostics[j].column
	})
	fmt.Fprintf(os.Stderr, "backend semantic constant gate failed: %d finding(s)\n", len(diagnostics))
	for _, finding := range diagnostics {
		fmt.Fprintf(os.Stderr, "%s:%d:%d: backend.contract.semantic_literal: %s\n", finding.file, finding.line, finding.column, finding.message)
	}
	os.Exit(1)
}

func inspectProject(root string) ([]diagnostic, error) {
	fileSet := token.NewFileSet()
	var diagnostics []diagnostic
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "generated", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		parsed, parseErr := parser.ParseFile(fileSet, path, nil, 0)
		if parseErr != nil {
			return fmt.Errorf("backend semantic constant gate: parse %s: %w", path, parseErr)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.CompositeLit:
				diagnostics = append(diagnostics, inspectComposite(fileSet, root, path, value)...)
			case *ast.CallExpr:
				diagnostics = append(diagnostics, inspectCall(fileSet, root, path, value)...)
			}
			return true
		})
		return nil
	})
	return diagnostics, err
}

func inspectComposite(fileSet *token.FileSet, root, path string, literal *ast.CompositeLit) []diagnostic {
	typeName := expressionTypeName(literal.Type)
	fields, tracked := semanticFieldsByType[typeName]
	if !tracked {
		return nil
	}
	var diagnostics []diagnostic
	for _, element := range literal.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := pair.Key.(*ast.Ident)
		if !ok || !fields[key.Name] {
			continue
		}
		if key.Name == "Operations" {
			ast.Inspect(pair.Value, func(node ast.Node) bool {
				if isStringLiteral(node) {
					diagnostics = append(diagnostics, newDiagnostic(fileSet, root, path, node.Pos(), "declare capability operations with runtimeext.ObjectCapability* constants"))
				}
				return true
			})
			continue
		}
		if isStringLiteral(pair.Value) {
			diagnostics = append(diagnostics, newDiagnostic(fileSet, root, path, pair.Value.Pos(), fmt.Sprintf("%s.%s must reference its owning Runtime or project-domain constant", typeName, key.Name)))
		}
	}
	return diagnostics
}

func inspectCall(fileSet *token.FileSet, root, path string, call *ast.CallExpr) []diagnostic {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	if selector.Sel.Name == "NewError" && len(call.Args) >= 2 && isStringLiteral(call.Args[1]) {
		return []diagnostic{newDiagnostic(fileSet, root, path, call.Args[1].Pos(), "NewError code must reference a Runtime or project-domain constant")}
	}
	if !runtimeEngineReceiver(selector.X) || len(call.Args) < 2 {
		return nil
	}
	switch selector.Sel.Name {
	case "List", "Get", "Create", "Update", "Delete":
		if isStringLiteral(call.Args[1]) {
			return []diagnostic{newDiagnostic(fileSet, root, path, call.Args[1].Pos(), fmt.Sprintf("Engine.%s object key must reference the project-domain constant", selector.Sel.Name))}
		}
	}
	return nil
}

func runtimeEngineReceiver(expression ast.Expr) bool {
	switch value := expression.(type) {
	case *ast.Ident:
		return strings.Contains(strings.ToLower(value.Name), "engine")
	case *ast.SelectorExpr:
		return strings.Contains(strings.ToLower(value.Sel.Name), "engine")
	case *ast.ParenExpr:
		return runtimeEngineReceiver(value.X)
	}
	return false
}

func expressionTypeName(expression ast.Expr) string {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.SelectorExpr:
		return value.Sel.Name
	case *ast.IndexExpr:
		return expressionTypeName(value.X)
	case *ast.IndexListExpr:
		return expressionTypeName(value.X)
	}
	return ""
}

func isStringLiteral(node ast.Node) bool {
	literal, ok := node.(*ast.BasicLit)
	return ok && literal.Kind == token.STRING
}

func newDiagnostic(fileSet *token.FileSet, root, path string, position token.Pos, message string) diagnostic {
	location := fileSet.Position(position)
	relative, err := filepath.Rel(root, path)
	if err != nil {
		relative = path
	}
	return diagnostic{file: filepath.ToSlash(relative), line: location.Line, column: location.Column, message: message}
}
