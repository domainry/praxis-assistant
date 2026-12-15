package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type diagnostic struct {
	path    string
	line    int
	column  int
	code    string
	message string
}

var aggregateNameFragments = []string{
	"count", "total", "sum", "amount", "average", "avg", "metric", "stat",
	"balance", "revenue", "pipeline", "quantity", "volume", "rate", "ratio",
}

var analyticalFunctionFragments = []string{
	"dashboard", "summary", "stat", "metric", "analytics", "overview", "report",
}

func main() {
	project := flag.String("project", "", "project backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-aggregation-gate/main.go --project <project>/backend")
		os.Exit(2)
	}

	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		fmt.Fprintf(os.Stderr, "backend aggregation gate: project directory is unavailable: %s\n", root)
		os.Exit(2)
	}

	diagnostics, err := inspectProject(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("backend aggregation gate passed: %s\n", root)
		return
	}
	for _, item := range diagnostics {
		fmt.Fprintf(os.Stderr, "%s:%d:%d: %s: %s\n", item.path, item.line, item.column, item.code, item.message)
	}
	fmt.Fprintf(os.Stderr, "backend aggregation gate failed: %d finding(s)\n", len(diagnostics))
	os.Exit(1)
}

func inspectProject(root string) ([]diagnostic, error) {
	var diagnostics []diagnostic
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".build", "dist", "node_modules", "vendor":
				if path != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		fileSet := token.NewFileSet()
		file, parseErr := parser.ParseFile(fileSet, path, nil, 0)
		if parseErr != nil {
			return fmt.Errorf("backend aggregation gate: parse %s: %w", path, parseErr)
		}
		parents := parentNodes(file)
		ast.Inspect(file, func(node ast.Node) bool {
			function, ok := node.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				return true
			}
			functionName := function.Name.Name
			if analyticalName(functionName) {
				ast.Inspect(function.Body, func(child ast.Node) bool {
					call, callOK := child.(*ast.CallExpr)
					if callOK && selectorName(call.Fun) == "List" {
						diagnostics = append(diagnostics, newDiagnostic(fileSet, root, path, call.Pos(), "backend.statistics.list_query_for_aggregation", "analytical handlers must query a Report/Object SQL aggregate; do not call List and aggregate records in Go"))
					}
					return true
				})
			}
			ast.Inspect(function.Body, func(child ast.Node) bool {
				switch value := child.(type) {
				case *ast.RangeStmt:
					if rangesPageItems(value.X) && hasAggregateMutation(value.Body) {
						diagnostics = append(diagnostics, newDiagnostic(fileSet, root, path, value.Pos(), "backend.statistics.in_memory_page_aggregation", "do not count or sum Runtime page Items in Go; define a database aggregate and GROUP BY the status/state dimension in Object SQL"))
					}
				case *ast.CallExpr:
					if isLenOfPageItems(value) && metricUse(value, functionName, parents) {
						diagnostics = append(diagnostics, newDiagnostic(fileSet, root, path, value.Pos(), "backend.statistics.page_length_as_total", "len(page.Items) is a page length, not an authoritative total; use COUNT in Report/Object SQL"))
					}
				}
				return true
			})
			return false
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	unique := map[string]diagnostic{}
	for _, item := range diagnostics {
		key := fmt.Sprintf("%s:%d:%d:%s", item.path, item.line, item.column, item.code)
		unique[key] = item
	}
	diagnostics = diagnostics[:0]
	for _, item := range unique {
		diagnostics = append(diagnostics, item)
	}
	sort.Slice(diagnostics, func(left, right int) bool {
		if diagnostics[left].path != diagnostics[right].path {
			return diagnostics[left].path < diagnostics[right].path
		}
		if diagnostics[left].line != diagnostics[right].line {
			return diagnostics[left].line < diagnostics[right].line
		}
		if diagnostics[left].column != diagnostics[right].column {
			return diagnostics[left].column < diagnostics[right].column
		}
		return diagnostics[left].code < diagnostics[right].code
	})
	return diagnostics, nil
}

func newDiagnostic(fileSet *token.FileSet, root, path string, position token.Pos, code, message string) diagnostic {
	location := fileSet.Position(position)
	relative, err := filepath.Rel(root, path)
	if err != nil {
		relative = path
	}
	return diagnostic{path: filepath.ToSlash(relative), line: location.Line, column: location.Column, code: code, message: message}
}

func parentNodes(root ast.Node) map[ast.Node]ast.Node {
	parents := map[ast.Node]ast.Node{}
	stack := []ast.Node{}
	ast.Inspect(root, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return false
		}
		if len(stack) > 0 {
			parents[node] = stack[len(stack)-1]
		}
		stack = append(stack, node)
		return true
	})
	return parents
}

func analyticalName(name string) bool {
	normalized := strings.ToLower(name)
	for _, fragment := range analyticalFunctionFragments {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	return false
}

func aggregateName(name string) bool {
	normalized := strings.ToLower(name)
	for _, fragment := range aggregateNameFragments {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	return false
}

func selectorName(expression ast.Expr) string {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	return selector.Sel.Name
}

func rangesPageItems(expression ast.Expr) bool {
	selector, ok := expression.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "Items"
}

func hasAggregateMutation(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}
		switch value := node.(type) {
		case *ast.IncDecStmt:
			found = aggregateTarget(value.X)
		case *ast.AssignStmt:
			switch value.Tok {
			case token.ADD_ASSIGN, token.SUB_ASSIGN, token.MUL_ASSIGN, token.QUO_ASSIGN:
				for _, target := range value.Lhs {
					if aggregateTarget(target) {
						found = true
						break
					}
				}
			}
		}
		return !found
	})
	return found
}

func aggregateTarget(expression ast.Expr) bool {
	switch value := expression.(type) {
	case *ast.Ident:
		return aggregateName(value.Name)
	case *ast.SelectorExpr:
		return aggregateName(value.Sel.Name)
	case *ast.IndexExpr:
		return aggregateTarget(value.X)
	case *ast.IndexListExpr:
		return aggregateTarget(value.X)
	case *ast.ParenExpr:
		return aggregateTarget(value.X)
	}
	return false
}

func isLenOfPageItems(call *ast.CallExpr) bool {
	name, ok := call.Fun.(*ast.Ident)
	return ok && name.Name == "len" && len(call.Args) == 1 && rangesPageItems(call.Args[0])
}

func metricUse(call *ast.CallExpr, functionName string, parents map[ast.Node]ast.Node) bool {
	for current := ast.Node(call); current != nil; current = parents[current] {
		parent := parents[current]
		switch value := parent.(type) {
		case *ast.CallExpr:
			if name, ok := value.Fun.(*ast.Ident); ok && name.Name == "make" {
				return false
			}
		case *ast.KeyValueExpr:
			if identifier, ok := value.Key.(*ast.Ident); ok && aggregateName(identifier.Name) {
				return true
			}
		case *ast.AssignStmt:
			for _, target := range value.Lhs {
				if aggregateTarget(target) {
					return true
				}
			}
		case *ast.ValueSpec:
			for _, target := range value.Names {
				if aggregateName(target.Name) {
					return true
				}
			}
		case *ast.ReturnStmt:
			return analyticalName(functionName)
		case *ast.ExprStmt, *ast.BlockStmt:
			return false
		}
	}
	return false
}
