// Command backend-http-response-gate keeps project HTTP failures on the
// framework-owned canonical response contract.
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
	"strconv"
	"strings"
)

type diagnostic struct {
	file          string
	line, column  int
	code, message string
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-http-response-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend HTTP response gate: resolve project directory: %v\n", err)
		os.Exit(2)
	}
	findings, err := inspect(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(findings) == 0 {
		fmt.Printf("backend HTTP response gate passed: %s\n", root)
		return
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].file != findings[j].file {
			return findings[i].file < findings[j].file
		}
		if findings[i].line != findings[j].line {
			return findings[i].line < findings[j].line
		}
		return findings[i].column < findings[j].column
	})
	fmt.Fprintf(os.Stderr, "backend HTTP response gate failed: %d finding(s)\n", len(findings))
	for _, finding := range findings {
		fmt.Fprintf(os.Stderr, "%s:%d:%d: %s: %s\n", finding.file, finding.line, finding.column, finding.code, finding.message)
	}
	os.Exit(1)
}

func inspect(root string) ([]diagnostic, error) {
	fileSet := token.NewFileSet()
	var findings []diagnostic
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", "testdata", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fileSet, path, nil, parser.AllErrors)
		if err != nil {
			return fmt.Errorf("backend HTTP response gate: parse %s: %w", path, err)
		}
		aliases := map[string]string{}
		for _, imported := range parsed.Imports {
			importPath, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				return err
			}
			alias := filepath.Base(importPath)
			if imported.Name != nil {
				alias = imported.Name.Name
			}
			aliases[alias] = importPath
		}
		add := func(node ast.Node, code, message string) {
			position := fileSet.Position(node.Pos())
			relative, _ := filepath.Rel(root, path)
			findings = append(findings, diagnostic{file: filepath.ToSlash(relative), line: position.Line, column: position.Column, code: code, message: message})
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.TypeSpec:
				if value.Name.Name == "ErrorResponse" {
					add(value, "backend.http.custom_error_response", "do not define a project ErrorResponse; use foundation/httpresponse or runtimegin.WriteError")
				}
			case *ast.CallExpr:
				if selector, ok := value.Fun.(*ast.SelectorExpr); ok {
					if identifier, ok := selector.X.(*ast.Ident); ok && aliases[identifier.Name] == "net/http" && (selector.Sel.Name == "Error" || selector.Sel.Name == "NotFound") {
						add(value, "backend.http.raw_http_error", "net/http error helpers bypass the canonical JSON error contract")
					}
					if selector.Sel.Name == "Encode" && len(value.Args) == 1 {
						if identifier, ok := value.Args[0].(*ast.Ident); ok && strings.Contains(strings.ToLower(identifier.Name), "error") {
							add(value, "backend.http.encoded_error_value", "do not encode an ad hoc error value; use foundation/httpresponse or runtimegin.WriteError")
						}
					}
					if selector.Sel.Name == "WriteHeader" && len(value.Args) == 1 && errorHTTPStatus(value.Args[0], aliases) {
						add(value, "backend.http.raw_error_status", "writing an HTTP error status without the canonical JSON body is forbidden; use foundation/httpresponse or runtimegin.WriteError")
					}
				}
			case *ast.CompositeLit:
				if !stringMap(value.Type) {
					break
				}
				for _, element := range value.Elts {
					pair, ok := element.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := pair.Key.(*ast.BasicLit)
					if !ok || key.Kind != token.STRING {
						continue
					}
					decoded, _ := strconv.Unquote(key.Value)
					if decoded == "error" || decoded == "code" {
						add(value, "backend.http.ad_hoc_error_map", "do not hand-write error/code maps; use foundation/httpresponse or runtimegin.WriteError")
						break
					}
				}
			}
			return true
		})
		return nil
	})
	return findings, err
}

func errorHTTPStatus(expression ast.Expr, aliases map[string]string) bool {
	if literal, ok := expression.(*ast.BasicLit); ok && literal.Kind == token.INT {
		status, err := strconv.Atoi(literal.Value)
		return err == nil && status >= 400 && status <= 599
	}
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	identifier, ok := selector.X.(*ast.Ident)
	if !ok || aliases[identifier.Name] != "net/http" {
		return false
	}
	_, found := map[string]struct{}{
		"StatusBadRequest": {}, "StatusUnauthorized": {}, "StatusPaymentRequired": {}, "StatusForbidden": {},
		"StatusNotFound": {}, "StatusMethodNotAllowed": {}, "StatusNotAcceptable": {}, "StatusProxyAuthRequired": {},
		"StatusRequestTimeout": {}, "StatusConflict": {}, "StatusGone": {}, "StatusLengthRequired": {},
		"StatusPreconditionFailed": {}, "StatusRequestEntityTooLarge": {}, "StatusRequestURITooLong": {},
		"StatusUnsupportedMediaType": {}, "StatusRequestedRangeNotSatisfiable": {}, "StatusExpectationFailed": {},
		"StatusTeapot": {}, "StatusMisdirectedRequest": {}, "StatusUnprocessableEntity": {}, "StatusLocked": {},
		"StatusFailedDependency": {}, "StatusTooEarly": {}, "StatusUpgradeRequired": {}, "StatusPreconditionRequired": {},
		"StatusTooManyRequests": {}, "StatusRequestHeaderFieldsTooLarge": {}, "StatusUnavailableForLegalReasons": {},
		"StatusInternalServerError": {}, "StatusNotImplemented": {}, "StatusBadGateway": {}, "StatusServiceUnavailable": {},
		"StatusGatewayTimeout": {}, "StatusHTTPVersionNotSupported": {}, "StatusVariantAlsoNegotiates": {},
		"StatusInsufficientStorage": {}, "StatusLoopDetected": {}, "StatusNotExtended": {},
		"StatusNetworkAuthenticationRequired": {},
	}[selector.Sel.Name]
	return found
}

func stringMap(expression ast.Expr) bool {
	mapType, ok := expression.(*ast.MapType)
	if !ok {
		return false
	}
	key, ok := mapType.Key.(*ast.Ident)
	return ok && key.Name == "string"
}
