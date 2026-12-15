// Command backend-readquery-pagination-gate rejects pageable ProjectHTTP
// operations that mix a governed ReadQuery path with manual in-memory paging.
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
	code    string
	message string
}

type functionInfo struct {
	file              string
	name              string
	position          token.Pos
	calls             map[string]bool
	handlerFactory    bool
	directReadQuery   bool
	directMemoryPage  bool
	reachesReadQuery  bool
	reachesMemoryPage bool
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-readquery-pagination-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend ReadQuery pagination gate: resolve project directory: %v\n", err)
		os.Exit(2)
	}
	diagnostics, err := inspectProject(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("backend ReadQuery pagination gate passed: %s\n", root)
		return
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		if diagnostics[i].file != diagnostics[j].file {
			return diagnostics[i].file < diagnostics[j].file
		}
		if diagnostics[i].line != diagnostics[j].line {
			return diagnostics[i].line < diagnostics[j].line
		}
		if diagnostics[i].column != diagnostics[j].column {
			return diagnostics[i].column < diagnostics[j].column
		}
		return diagnostics[i].code < diagnostics[j].code
	})
	fmt.Fprintf(os.Stderr, "backend ReadQuery pagination gate failed: %d finding(s)\n", len(diagnostics))
	for _, finding := range diagnostics {
		fmt.Fprintf(
			os.Stderr, "%s:%d:%d: %s: %s\n",
			finding.file, finding.line, finding.column, finding.code, finding.message,
		)
	}
	os.Exit(1)
}

func inspectProject(root string) ([]diagnostic, error) {
	fileSet := token.NewFileSet()
	packages := map[string]map[string]*functionInfo{}
	internalRoot := filepath.Join(root, "internal")
	err := filepath.WalkDir(internalRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) && path == internalRoot {
				return nil
			}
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
			return fmt.Errorf("backend ReadQuery pagination gate: parse %s: %w", path, parseErr)
		}
		directory := filepath.Dir(path)
		functions := packages[directory]
		if functions == nil {
			functions = map[string]*functionInfo{}
			packages[directory] = functions
		}
		for _, declaration := range parsed.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Recv != nil || function.Body == nil {
				continue
			}
			info := &functionInfo{
				file: path, name: function.Name.Name, position: function.Name.Pos(), calls: map[string]bool{},
				handlerFactory: functionReturnsHandler(function),
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				switch value := node.(type) {
				case *ast.CallExpr:
					if selector, ok := value.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "ExecuteReadQuery" {
						info.directReadQuery = true
					}
					if name := localCallName(value.Fun); name != "" {
						info.calls[name] = true
					}
				case *ast.SliceExpr:
					if value.Low != nil && value.High != nil {
						info.directMemoryPage = true
					}
				}
				return true
			})
			info.reachesReadQuery = info.directReadQuery
			info.reachesMemoryPage = info.directMemoryPage
			functions[info.name] = info
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var diagnostics []diagnostic
	for _, functions := range packages {
		propagateReachability(functions)
		for _, info := range functions {
			if !info.reachesReadQuery || !info.reachesMemoryPage || hasMixedCallee(info, functions) {
				continue
			}
			location := fileSet.Position(info.position)
			diagnostics = append(diagnostics, diagnostic{
				file: relativePath(root, info.file), line: location.Line, column: location.Column,
				code: "backend.pagination.readquery_memory_fallback",
				message: fmt.Sprintf(
					"%s can reach both ExecuteReadQuery and manual Go slicing; "+
						"keep every supported filter and sort mode on one governed database-paged plan "+
						"and remove the load-all/filter/slice fallback",
					info.name,
				),
			})
		}
	}
	return diagnostics, nil
}

func localCallName(expression ast.Expr) string {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.IndexExpr:
		return localCallName(value.X)
	case *ast.IndexListExpr:
		return localCallName(value.X)
	default:
		return ""
	}
}

func functionReturnsHandler(function *ast.FuncDecl) bool {
	if function.Type.Results == nil {
		return false
	}
	for _, result := range function.Type.Results.List {
		switch value := result.Type.(type) {
		case *ast.FuncType:
			return true
		case *ast.SelectorExpr:
			if value.Sel.Name == "Handler" || value.Sel.Name == "HandlerFunc" {
				return true
			}
		}
	}
	return false
}

func propagateReachability(functions map[string]*functionInfo) {
	for changed := true; changed; {
		changed = false
		for _, info := range functions {
			for call := range info.calls {
				target := functions[call]
				// Calling an HTTP handler factory only constructs its closure; it
				// does not execute the operation body. Do not merge independent
				// routes into their Mount/Register composition function.
				if target == nil || target.handlerFactory {
					continue
				}
				if target.reachesReadQuery && !info.reachesReadQuery {
					info.reachesReadQuery = true
					changed = true
				}
				if target.reachesMemoryPage && !info.reachesMemoryPage {
					info.reachesMemoryPage = true
					changed = true
				}
			}
		}
	}
}

func hasMixedCallee(info *functionInfo, functions map[string]*functionInfo) bool {
	for call := range info.calls {
		target := functions[call]
		if target != nil && target.reachesReadQuery && target.reachesMemoryPage {
			return true
		}
	}
	return false
}

func relativePath(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(relative)
}
