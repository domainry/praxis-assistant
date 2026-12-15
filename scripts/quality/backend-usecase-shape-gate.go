// Command backend-usecase-shape-gate keeps application behavior as explicit
// use-case functions instead of dependency-holding Service object graphs.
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

var forbiddenDirectoryNames = map[string]bool{
	"controller": true, "controllers": true,
	"dao":    true,
	"facade": true, "facades": true,
	"impl":    true,
	"manager": true, "managers": true,
	"repository": true, "repositories": true,
	"service": true, "services": true,
}

var forbiddenHandlerTypeSuffixes = []string{
	"Controller", "DAO", "Facade", "Impl", "Manager", "Repository", "Service",
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-usecase-shape-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend use-case shape gate: resolve project directory: %v\n", err)
		os.Exit(2)
	}
	diagnostics, err := inspectProject(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("backend use-case shape gate passed: %s\n", root)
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
	fmt.Fprintf(os.Stderr, "backend use-case shape gate failed: %d finding(s)\n", len(diagnostics))
	for _, finding := range diagnostics {
		fmt.Fprintf(os.Stderr, "%s:%d:%d: %s: %s\n", finding.file, finding.line, finding.column, finding.code, finding.message)
	}
	os.Exit(1)
}

func inspectProject(root string) ([]diagnostic, error) {
	fileSet := token.NewFileSet()
	var diagnostics []diagnostic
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
			if path != internalRoot && forbiddenDirectoryNames[strings.ToLower(entry.Name())] {
				diagnostics = append(diagnostics, diagnostic{
					file: relativePath(root, path), line: 1, column: 1,
					code:    "backend.usecase.architectural_bucket",
					message: fmt.Sprintf("%q is an object-oriented architectural bucket; place behavior in the owning technical slice and business domain", entry.Name()),
				})
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		if !isHandlerSource(internalRoot, path) {
			return nil
		}
		parsed, parseErr := parser.ParseFile(fileSet, path, nil, 0)
		if parseErr != nil {
			return fmt.Errorf("backend use-case shape gate: parse %s: %w", path, parseErr)
		}
		for _, declaration := range parsed.Decls {
			switch value := declaration.(type) {
			case *ast.GenDecl:
				if value.Tok != token.TYPE {
					continue
				}
				for _, specification := range value.Specs {
					typeSpec, ok := specification.(*ast.TypeSpec)
					if !ok {
						continue
					}
					if suffix := forbiddenTypeSuffix(typeSpec.Name.Name); suffix != "" {
						diagnostics = append(diagnostics, at(fileSet, root, path, typeSpec.Name.Pos(), "backend.usecase.layer_type", fmt.Sprintf("%s is a dependency-layer type; expose one named use-case function instead of a %s object", typeSpec.Name.Name, suffix)))
					}
					if interfaceType, ok := typeSpec.Type.(*ast.InterfaceType); ok {
						diagnostics = append(diagnostics, inspectInterface(fileSet, root, path, typeSpec, interfaceType)...)
					}
				}
			case *ast.FuncDecl:
				if value.Recv != nil {
					diagnostics = append(diagnostics, at(fileSet, root, path, value.Name.Pos(), "backend.usecase.receiver_method", "Handler application behavior must be a top-level named use-case function; move state rules to the pure domain model and dependencies to the capability parameter"))
				} else if strings.HasPrefix(value.Name.Name, "New") {
					diagnostics = append(diagnostics, at(fileSet, root, path, value.Name.Pos(), "backend.usecase.constructor", "Handler packages do not construct Service objects; expose a top-level use-case function that receives one action-specific capability interface"))
				}
			}
		}
		return nil
	})
	return diagnostics, err
}

func inspectInterface(fileSet *token.FileSet, root, path string, typeSpec *ast.TypeSpec, interfaceType *ast.InterfaceType) []diagnostic {
	name := typeSpec.Name.Name
	var diagnostics []diagnostic
	if name == "Capabilities" || !strings.HasSuffix(name, "Capabilities") {
		diagnostics = append(diagnostics, at(fileSet, root, path, typeSpec.Name.Pos(), "backend.usecase.generic_interface", fmt.Sprintf("%s must be an action-specific <UseCase>Capabilities interface declared by the consuming Handler", name)))
	}
	for _, method := range interfaceType.Methods.List {
		if len(method.Names) == 0 {
			diagnostics = append(diagnostics, at(fileSet, root, path, method.Pos(), "backend.usecase.interface_embedding", "capability interfaces list their exact authority; do not embed another interface"))
		}
	}
	return diagnostics
}

func forbiddenTypeSuffix(name string) string {
	for _, suffix := range forbiddenHandlerTypeSuffixes {
		if strings.HasSuffix(name, suffix) {
			return suffix
		}
	}
	return ""
}

func isHandlerSource(internalRoot, path string) bool {
	relative, err := filepath.Rel(internalRoot, path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	return len(parts) >= 3 && parts[0] == "handlers"
}

func at(fileSet *token.FileSet, root, path string, position token.Pos, code, message string) diagnostic {
	location := fileSet.Position(position)
	return diagnostic{file: relativePath(root, path), line: location.Line, column: location.Column, code: code, message: message}
}

func relativePath(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(relative)
}
