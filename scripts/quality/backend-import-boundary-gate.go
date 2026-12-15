// Command backend-import-boundary-gate enforces dependency direction between
// project technical slices and their business-domain packages.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type diagnostic struct {
	file    string
	line    int
	code    string
	message string
}

var implementationSlices = map[string]bool{
	"httpapi": true, "handlers": true, "runtimebindings": true, "reports": true,
	"workflows": true, "schedules": true, "automations": true,
	"notifications": true, "integrations": true,
	"agents": true, "workspacebootstrap": true,
}

var allowedInternalRoots = map[string]bool{
	"composition": true, "domain": true,
	"httpapi": true, "handlers": true, "runtimebindings": true, "reports": true,
	"workflows": true, "schedules": true, "automations": true,
	"notifications": true, "integrations": true,
	"agents": true, "workspacebootstrap": true,
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-import-boundary-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend import boundary gate: %v\n", err)
		os.Exit(2)
	}
	modulePath, err := readModulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	diagnostics, err := inspect(root, modulePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("backend import boundary gate passed: %s\n", root)
		return
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		if diagnostics[i].file != diagnostics[j].file {
			return diagnostics[i].file < diagnostics[j].file
		}
		if diagnostics[i].line != diagnostics[j].line {
			return diagnostics[i].line < diagnostics[j].line
		}
		return diagnostics[i].code < diagnostics[j].code
	})
	fmt.Fprintf(os.Stderr, "backend import boundary gate failed: %d finding(s)\n", len(diagnostics))
	for _, item := range diagnostics {
		fmt.Fprintf(os.Stderr, "%s:%d: %s: %s\n", item.file, item.line, item.code, item.message)
	}
	os.Exit(1)
}

func inspect(root, modulePath string) ([]diagnostic, error) {
	fileSet := token.NewFileSet()
	var diagnostics []diagnostic
	crossOwnerSupport, err := discoverCrossOwnerSupportPackages(root)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "testdata", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fileSet, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("backend import boundary gate: parse %s: %w", path, err)
		}
		relative, _ := filepath.Rel(root, path)
		source := strings.Split(filepath.ToSlash(relative), "/")
		commandEntrypoint := len(source) >= 3 && source[0] == "cmd" && (source[1] == "runtime" || source[1] == "gateway")
		if !commandEntrypoint && (len(source) < 3 || source[0] != "internal") {
			return nil
		}
		if !commandEntrypoint && !allowedInternalRoots[source[1]] {
			diagnostics = append(diagnostics, diagnostic{
				file: filepath.ToSlash(relative), line: 1,
				code: "backend.import.unknown_internal_source", message: "source belongs to an unknown internal root; move it into an allowed technical-layer/business-domain package",
			})
			return nil
		}
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			target, local := localParts(modulePath, importPath)
			if commandEntrypoint {
				allowedTarget := "composition"
				if source[1] == "gateway" {
					allowedTarget = "httpapi"
				}
				if local && (len(target) < 2 || target[0] != "internal" || target[1] != allowedTarget) {
					diagnostics = append(diagnostics, diagnostic{
						file: filepath.ToSlash(relative), line: fileSet.Position(spec.Pos()).Line,
						code: "backend.import.command_entrypoint_dependency", message: fmt.Sprintf("cmd/%s may import only internal/%s from project source", source[1], allowedTarget),
					})
				}
				continue
			}
			if source[1] == "domain" && (local || !isStandardImport(importPath)) {
				diagnostics = append(diagnostics, diagnostic{
					file: filepath.ToSlash(relative), line: fileSet.Position(spec.Pos()).Line,
					code: "backend.import.domain_external_dependency", message: "internal/domain packages contain pure business types and rules and may import only the Go standard library",
				})
				continue
			}
			if !local || len(target) < 2 || target[0] != "internal" {
				continue
			}
			if !allowedInternalRoots[target[1]] {
				diagnostics = append(diagnostics, diagnostic{
					file: filepath.ToSlash(relative), line: fileSet.Position(spec.Pos()).Line,
					code: "backend.import.unknown_internal_target", message: "imports from unknown internal roots bypass the declared architecture; move the target to its real technical layer and business owner",
				})
				continue
			}
			if code, message := forbiddenImport(source, target, crossOwnerSupport[strings.Join(target, "/")]); code != "" {
				diagnostics = append(diagnostics, diagnostic{
					file: filepath.ToSlash(relative), line: fileSet.Position(spec.Pos()).Line,
					code: code, message: message,
				})
			}
		}
		return nil
	})
	return diagnostics, err
}

func isStandardImport(importPath string) bool {
	first := importPath
	if slash := strings.IndexByte(first, '/'); slash >= 0 {
		first = first[:slash]
	}
	return !strings.Contains(first, ".")
}

func forbiddenImport(source, target []string, targetPublishesCrossOwnerSupport bool) (string, string) {
	sourceSlice, targetSlice := source[1], target[1]
	if sourceSlice == "composition" {
		return "", ""
	}
	if targetSlice == "composition" {
		return "backend.import.composition_reverse_dependency", "only cmd/runtime may depend on internal/composition"
	}
	if sourceSlice == "domain" {
		return "backend.import.domain_dependency", "internal/domain packages own dependency-free semantic identities and may not import another internal package"
	}
	if sourceSlice == "httpapi" {
		if targetSlice == "httpapi" {
			if len(source) == 3 {
				return "", ""
			}
			if len(target) > 2 && target[2] == "middleware" {
				return "", ""
			}
			if len(source) > 3 && len(target) > 2 && source[2] != target[2] {
				return "backend.import.http_domain_crossing", "an HTTP business package may not import another HTTP business package; compose both in router.go"
			}
			return "", ""
		}
		if targetSlice != "domain" {
			return "backend.import.http_implementation_dependency", "ProjectHTTP may depend on domain identities and Runtime Engine, not Handler, Binding, Report, or another implementation slice"
		}
		return "", ""
	}
	if implementationSlices[sourceSlice] && implementationSlices[targetSlice] {
		sourceOwner, targetOwner := businessOwner(source), businessOwner(target)
		if sourceSlice == targetSlice && sourceOwner != "" && sourceOwner == targetOwner {
			return "", ""
		}
		if sourceSlice == targetSlice && sourceOwner != "" && targetOwner != "" && targetPublishesCrossOwnerSupport {
			return "", ""
		}
		if sourceSlice == "runtimebindings" && targetSlice == "handlers" && sourceOwner != "" && sourceOwner == targetOwner {
			return "", ""
		}
		return "backend.import.technical_slice_crossing", fmt.Sprintf("internal/%s/%s must not depend on internal/%s/%s implementation; keep same-owner helpers below one owner or compose cross-owner behavior in internal/composition", sourceSlice, sourceOwner, targetSlice, targetOwner)
	}
	return "", ""
}

func discoverCrossOwnerSupportPackages(root string) (map[string]bool, error) {
	const directive = "domainry:cross-owner-support"
	result := map[string]bool{}
	internalRoot := filepath.Join(root, "internal")
	fileSet := token.NewFileSet()
	err := filepath.WalkDir(internalRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fileSet, path, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("backend import boundary gate: parse support directive in %s: %w", path, err)
		}
		published := false
		for _, group := range parsed.Comments {
			for _, comment := range group.List {
				text := strings.TrimSpace(strings.TrimPrefix(comment.Text, "//"))
				if text == directive {
					published = true
					break
				}
			}
			if published {
				break
			}
		}
		if !published {
			return nil
		}
		directory, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(directory), "/")
		if len(parts) < 4 || parts[0] != "internal" || !implementationSlices[parts[1]] || strings.TrimSpace(parts[2]) == "" {
			return fmt.Errorf("backend import boundary gate: %s may appear only in an internal/<technical-layer>/<business-owner>/<published-support-package>", directive)
		}
		result[strings.Join(parts, "/")] = true
		return nil
	})
	return result, err
}

func businessOwner(parts []string) string {
	if len(parts) < 3 || parts[0] != "internal" {
		return ""
	}
	return strings.TrimSpace(parts[2])
}

func localParts(modulePath, importPath string) ([]string, bool) {
	if importPath == modulePath {
		return nil, true
	}
	prefix := modulePath + "/"
	if !strings.HasPrefix(importPath, prefix) {
		return nil, false
	}
	return strings.Split(strings.TrimPrefix(importPath, prefix), "/"), true
}

func readModulePath(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("backend import boundary gate: read go.mod: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && fields[0] == "module" {
			return fields[1], nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("backend import boundary gate: read go.mod: %w", err)
	}
	return "", fmt.Errorf("backend import boundary gate: go.mod has no module directive")
}
