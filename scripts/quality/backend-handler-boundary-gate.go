// Command backend-handler-boundary-gate keeps application Handler logic on
// typed domain values while confining Runtime records and execution mechanics
// to runtime binding adapters.
package main

import (
	"bufio"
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

const (
	runtimeextImport    = "github.com/domainry/domainry-runtime/pkg/runtimeext"
	runtimeengineImport = "github.com/domainry/domainry-runtime/pkg/runtimeengine"
	encodingJSONImport  = "encoding/json"
)

var safeStandardImports = map[string]bool{
	"bytes": true, "context": true, "crypto/sha256": true, "crypto/sha512": true,
	"encoding/base64": true, "encoding/hex": true, "encoding/json": true,
	"errors": true, "fmt": true, "hash": true, "hash/fnv": true,
	"maps": true, "math": true, "math/big": true, "net/url": true,
	"regexp": true, "slices": true, "sort": true, "strconv": true,
	"strings": true, "time": true, "unicode": true, "unicode/utf8": true,
}

var forbiddenRuntimeCalls = map[string]bool{
	"AcquireSynchronousConnectorCall":        true,
	"ApplyRecordMutation":                    true,
	"ApplyConditionalUpdateMany":             true,
	"ConditionalUpdateMany":                  true,
	"CreateOrganizationUnit":                 true,
	"CreateDerivedFile":                      true,
	"DeliverIdentity":                        true,
	"DisableStoreOrganization":               true,
	"ExecuteCrossWorkspaceAggregate":         true,
	"ExecuteStoreOrganizationCatalog":        true,
	"ExecuteStoreOrganizationCatalogResolve": true,
	"ExecuteWorkspaceIdentityUsage":          true,
	"ExecuteWorkspaceIdentityUsageResolve":   true,
	"GetAccountErasure":                      true,
	"IssueFileDownload":                      true,
	"OpenVerifiedFile":                       true,
	"ProvisionStoreOrganization":             true,
	"QueryRecords":                           true,
	"RenameStoreOrganization":                true,
	"ResolveApplicationTimeZone":             true,
	"ResolveBoundIdentities":                 true,
	"ResolveBoundIdentity":                   true,
	"ResolveBoundIdentityProfile":            true,
	"ResolveOrganizationUnit":                true,
	"ResolveRecordNotificationRecipient":     true,
	"ResolveTargetOrganization":              true,
	"RunBusinessJob":                         true,
	"StageAccountErasure":                    true,
	"StageDurableIntent":                     true,
	"StageNotification":                      true,
	"StageNotificationBatch":                 true,
	"StageWorkflowStart":                     true,
	"StageWorkflowWithdrawal":                true,
	"VerifyFileClean":                        true,
}

type diagnostic struct {
	file    string
	line    int
	column  int
	code    string
	message string
}

type sourceFile struct {
	path               string
	relative           string
	directory          string
	role               string
	imports            []string
	hasActionExecution bool
	hasTypedFactory    bool
}

type packageInfo struct {
	files              []*sourceFile
	hasActionExecution bool
	hasTypedFactory    bool
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-handler-boundary-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend handler boundary gate: resolve project directory: %v\n", err)
		os.Exit(2)
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		fmt.Fprintf(os.Stderr, "backend handler boundary gate: project directory is unavailable: %s\n", root)
		os.Exit(2)
	}
	diagnostics, err := inspectProject(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("backend handler boundary gate passed: %s\n", root)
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
	fmt.Fprintf(os.Stderr, "backend handler boundary gate failed: %d finding(s)\n", len(diagnostics))
	for _, finding := range diagnostics {
		fmt.Fprintf(os.Stderr, "%s:%d:%d: %s: %s\n", finding.file, finding.line, finding.column, finding.code, finding.message)
	}
	os.Exit(1)
}

func inspectProject(root string) ([]diagnostic, error) {
	modulePath, err := readModulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	fileSet := token.NewFileSet()
	packages := map[string]*packageInfo{}
	var diagnostics []diagnostic
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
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
		parsed, parseErr := parser.ParseFile(fileSet, path, nil, parser.AllErrors)
		if parseErr != nil {
			return fmt.Errorf("backend handler boundary gate: parse %s: %w", path, parseErr)
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		file := &sourceFile{
			path:      path,
			relative:  filepath.ToSlash(relative),
			directory: filepath.Dir(path),
			role:      handlerRole(filepath.ToSlash(relative)),
		}
		aliases := map[string]string{}
		for _, imported := range parsed.Imports {
			importPath, unquoteErr := strconv.Unquote(imported.Path.Value)
			if unquoteErr != nil {
				return fmt.Errorf("backend handler boundary gate: decode import in %s: %w", path, unquoteErr)
			}
			file.imports = append(file.imports, importPath)
			if file.role == "binding" && importPath == runtimeengineImport {
				diagnostics = append(diagnostics, at(fileSet, root, path, imported.Pos(), "backend.handler.runtimeengine_forbidden", "runtimeengine.Engine belongs to ProjectHTTP, not Business Handlers; use the injected typed Action capability"))
			}
			alias := filepath.Base(importPath)
			if imported.Name != nil {
				alias = imported.Name.Name
			}
			if alias != "_" && alias != "." {
				aliases[alias] = importPath
			}
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.SelectorExpr:
				identifier, ok := value.X.(*ast.Ident)
				if !ok {
					break
				}
				if file.role == "logic" && aliases[identifier.Name] == encodingJSONImport && value.Sel.Name == "RawMessage" {
					diagnostics = append(diagnostics, at(fileSet, root, path, value.Pos(), "backend.handler.open_raw_json", "json.RawMessage is an open transport shape; Handler logic and capability interfaces must use an explicit typed domain value"))
				}
				if aliases[identifier.Name] != runtimeextImport {
					break
				}
				if value.Sel.Name == "ActionExecution" {
					file.hasActionExecution = true
					if file.role != "binding" {
						diagnostics = append(diagnostics, at(fileSet, root, path, value.Pos(), "backend.handler.raw_action_execution", "runtimeext.ActionExecution is confined to internal/runtimebindings/<business-domain>; Handler logic receives only a typed capability interface"))
					}
				}
				if file.role == "logic" && runtimeDataType(value.Sel.Name) {
					diagnostics = append(diagnostics, at(fileSet, root, path, value.Pos(), "backend.handler.runtime_data_type", fmt.Sprintf("runtimeext.%s belongs to internal/runtimebindings/<business-domain>; convert Runtime records and mutation/query DTOs to typed domain values before calling Handler logic", value.Sel.Name)))
				}
			case *ast.MapType:
				if file.role == "logic" && isOpenStringMap(value) {
					diagnostics = append(diagnostics, at(fileSet, root, path, value.Pos(), "backend.handler.open_data_map", "map[string]any and map[string]interface{} are Runtime/transport shapes; Handler logic and capability interfaces must use typed domain values"))
				}
			case *ast.CallExpr:
				selector, ok := callSelector(value.Fun)
				if !ok {
					break
				}
				if identifier, identifierOK := selector.X.(*ast.Ident); identifierOK && aliases[identifier.Name] == runtimeextImport && selector.Sel.Name == "NewTypedBusinessHandler" {
					file.hasTypedFactory = true
					if file.role != "binding" {
						diagnostics = append(diagnostics, at(fileSet, root, path, value.Pos(), "backend.handler.typed_factory_location", "construct typed Business Handlers only in internal/runtimebindings/<business-domain>"))
					}
				}
				if forbiddenRuntimeCalls[selector.Sel.Name] && file.role != "binding" {
					diagnostics = append(diagnostics, at(fileSet, root, path, value.Pos(), "backend.handler.direct_runtime_execution", fmt.Sprintf("%s may be called only by the Action binding adapter; Handler logic must call its typed capability interface", selector.Sel.Name)))
				}
			case *ast.FuncDecl:
				if value.Recv != nil && value.Name.Name == "Invoke" && fieldListMentionsRuntimeext(value.Type.Params, aliases, "ActionExecution") {
					diagnostics = append(diagnostics, at(fileSet, root, path, value.Pos(), "backend.handler.manual_business_handler", "do not implement BusinessHandler.Invoke directly; use runtimeext.NewTypedBusinessHandler in runtimebindings"))
				}
			}
			return true
		})
		info := packages[file.directory]
		if info == nil {
			info = &packageInfo{}
			packages[file.directory] = info
		}
		info.files = append(info.files, file)
		info.hasActionExecution = info.hasActionExecution || file.hasActionExecution
		info.hasTypedFactory = info.hasTypedFactory || file.hasTypedFactory
		return nil
	})
	if err != nil {
		return nil, err
	}

	queue := make([]string, 0)
	for directory, info := range packages {
		role := ""
		for _, file := range info.files {
			if file.role != "" {
				role = file.role
				break
			}
		}
		if role == "binding" && info.hasActionExecution && !info.hasTypedFactory {
			file := info.files[0]
			diagnostics = append(diagnostics, diagnostic{file: file.relative, line: 1, column: 1, code: "backend.handler.binding_without_typed_factory", message: "a runtimebindings package that receives ActionExecution must construct its Handler with runtimeext.NewTypedBusinessHandler"})
		}
		if role == "logic" {
			queue = append(queue, directory)
		}
	}

	visited := map[string]bool{}
	for len(queue) > 0 {
		directory := queue[0]
		queue = queue[1:]
		if visited[directory] {
			continue
		}
		visited[directory] = true
		info := packages[directory]
		if info == nil {
			continue
		}
		for _, file := range info.files {
			for _, importPath := range file.imports {
				if importPath == runtimeextImport {
					continue
				}
				if localDirectory, ok := resolveLocalImport(root, modulePath, importPath); ok {
					queue = append(queue, localDirectory)
					continue
				}
				if isStandardImport(importPath) && safeStandardImports[importPath] {
					continue
				}
				code := "backend.handler.import_not_allowed"
				message := fmt.Sprintf("Handler-reachable code may not import %q; durable data and side effects must flow through typed Runtime capabilities", importPath)
				if importPath == runtimeengineImport {
					code = "backend.handler.runtimeengine_forbidden"
					message = "runtimeengine.Engine belongs to ProjectHTTP, not Business Handlers; use the injected typed Action capability"
				}
				diagnostics = append(diagnostics, diagnostic{file: file.relative, line: 1, column: 1, code: code, message: message})
			}
		}
	}
	return deduplicate(diagnostics), nil
}

func callSelector(expression ast.Expr) (*ast.SelectorExpr, bool) {
	switch value := expression.(type) {
	case *ast.SelectorExpr:
		return value, true
	case *ast.IndexExpr:
		return callSelector(value.X)
	case *ast.IndexListExpr:
		return callSelector(value.X)
	case *ast.ParenExpr:
		return callSelector(value.X)
	default:
		return nil, false
	}
}

func runtimeDataType(name string) bool {
	switch name {
	case "Record", "RecordQuery", "RecordQueryResult", "RecordMutation", "RecordMutationResult":
		return true
	default:
		return false
	}
}

func isOpenStringMap(value *ast.MapType) bool {
	key, ok := value.Key.(*ast.Ident)
	if !ok || key.Name != "string" {
		return false
	}
	switch element := value.Value.(type) {
	case *ast.Ident:
		return element.Name == "any"
	case *ast.InterfaceType:
		return element.Methods == nil || len(element.Methods.List) == 0
	default:
		return false
	}
}

func readModulePath(path string) (string, error) {
	opened, err := os.Open(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("backend handler boundary gate: open go.mod: %w", err)
	}
	defer opened.Close()
	scanner := bufio.NewScanner(opened)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && fields[0] == "module" {
			return strings.TrimSpace(fields[1]), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("backend handler boundary gate: read go.mod: %w", err)
	}
	return "", nil
}

func handlerRole(relative string) string {
	parts := strings.Split(relative, "/")
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "runtimebindings":
			return "binding"
		case "handlers":
			return "logic"
		}
	}
	return ""
}

func fieldListMentionsRuntimeext(fields *ast.FieldList, aliases map[string]string, name string) bool {
	if fields == nil {
		return false
	}
	found := false
	for _, field := range fields.List {
		ast.Inspect(field.Type, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != name {
				return true
			}
			identifier, ok := selector.X.(*ast.Ident)
			if ok && aliases[identifier.Name] == runtimeextImport {
				found = true
				return false
			}
			return true
		})
	}
	return found
}

func resolveLocalImport(root, modulePath, importPath string) (string, bool) {
	if modulePath == "" || (importPath != modulePath && !strings.HasPrefix(importPath, modulePath+"/")) {
		return "", false
	}
	relative := strings.TrimPrefix(strings.TrimPrefix(importPath, modulePath), "/")
	return filepath.Join(root, filepath.FromSlash(relative)), true
}

func isStandardImport(importPath string) bool {
	first := importPath
	if slash := strings.IndexByte(first, '/'); slash >= 0 {
		first = first[:slash]
	}
	return !strings.Contains(first, ".")
}

func at(fileSet *token.FileSet, root, path string, position token.Pos, code, message string) diagnostic {
	location := fileSet.Position(position)
	relative, err := filepath.Rel(root, path)
	if err != nil {
		relative = path
	}
	return diagnostic{file: filepath.ToSlash(relative), line: location.Line, column: location.Column, code: code, message: message}
}

func deduplicate(values []diagnostic) []diagnostic {
	seen := map[string]bool{}
	result := make([]diagnostic, 0, len(values))
	for _, value := range values {
		key := fmt.Sprintf("%s:%d:%d:%s:%s", value.file, value.line, value.column, value.code, value.message)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, value)
	}
	return result
}
