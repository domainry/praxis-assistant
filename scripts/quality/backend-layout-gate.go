// Command backend-layout-gate enforces the project backend package topology:
// one server entrypoint, lightweight-DDD technical layers, and business-domain
// ownership inside every behavior-bearing layer.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type diagnostic struct {
	path    string
	code    string
	message string
}

var requiredFiles = []string{
	"go.mod",
	"cmd/runtime/main.go",
	"internal/composition/options.go",
	"internal/httpapi/router.go",
}

var forbiddenPaths = []string{
	"project",
	"httpapi",
	"business",
	"demoruntime",
	"internal/project",
	"internal/handlerbindings",
	"cmd/server",
	"cmd/product-runtime",
	"go.work",
	"go.work.sum",
	"vendor",
}

var businessSlicedRoots = map[string]bool{
	"domain": true, "handlers": true, "runtimebindings": true, "reports": true,
	"workflows": true, "schedules": true, "automations": true,
	"notifications": true, "integrations": true,
	"agents": true, "workspacebootstrap": true,
}

// allowedBackendRootDirectories is a closed whitelist. Source-owned product
// backends keep executable entrypoints in cmd and all implementation packages
// in internal; adding another root directory is an architecture change.
var allowedBackendRootDirectories = map[string]bool{
	"cmd": true, "internal": true,
}

var allowedInternalRoots = map[string]bool{
	"composition": true, "httpapi": true,
	"domain": true, "handlers": true, "runtimebindings": true, "reports": true,
	"workflows": true, "schedules": true, "automations": true,
	"notifications": true, "integrations": true,
	"agents": true, "workspacebootstrap": true,
}

var forbiddenBusinessSegments = map[string]bool{
	"business": true, "common": true, "core": true, "impl": true, "misc": true,
	"operations": true, "project": true, "services": true, "shared": true, "utils": true,
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-layout-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend layout gate: resolve backend directory: %v\n", err)
		os.Exit(2)
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		fmt.Fprintf(os.Stderr, "backend layout gate: backend directory is unavailable: %s\n", root)
		os.Exit(2)
	}
	diagnostics, err := inspect(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend layout gate: %v\n", err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("backend layout gate passed: %s\n", root)
		return
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		if diagnostics[i].path != diagnostics[j].path {
			return diagnostics[i].path < diagnostics[j].path
		}
		return diagnostics[i].code < diagnostics[j].code
	})
	fmt.Fprintf(os.Stderr, "backend layout gate failed: %d finding(s)\n", len(diagnostics))
	for _, item := range diagnostics {
		fmt.Fprintf(os.Stderr, "%s: %s: %s\n", item.path, item.code, item.message)
	}
	os.Exit(1)
}

func inspect(root string) ([]diagnostic, error) {
	var diagnostics []diagnostic
	behaviorDomains := map[string]bool{}
	domainPackages := map[string]bool{}
	reportOwners := map[string]bool{}
	unknownInternalRoots := map[string]bool{}
	for _, relative := range requiredFiles {
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); err != nil || !info.Mode().IsRegular() {
			diagnostics = append(diagnostics, diagnostic{relative, "backend.layout.required_file_missing", "required foundation file is missing"})
		}
	}
	for _, relative := range forbiddenPaths {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(relative))); err == nil {
			diagnostics = append(diagnostics, diagnostic{relative, "backend.layout.legacy_path", "remove the legacy package; use cmd/runtime and internal/<technical-layer>/<business-domain>"})
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	rootDirectoryDiagnostics, err := inspectBackendRootDirectories(root)
	if err != nil {
		return nil, err
	}
	diagnostics = append(diagnostics, rootDirectoryDiagnostics...)
	commandDiagnostics, err := inspectCommandDirectories(root)
	if err != nil {
		return nil, err
	}
	diagnostics = append(diagnostics, commandDiagnostics...)
	internalRootDiagnostics, err := inspectInternalRootDirectories(root)
	if err != nil {
		return nil, err
	}
	diagnostics = append(diagnostics, internalRootDiagnostics...)
	moduleDiagnostics, err := inspectModuleGraphs(root)
	if err != nil {
		return nil, err
	}
	diagnostics = append(diagnostics, moduleDiagnostics...)
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			return nil
		}
		relative, relErr := filepath.Rel(filepath.Join(root, "internal"), path)
		if relErr != nil {
			return relErr
		}
		parts := strings.Split(filepath.ToSlash(relative), "/")
		if len(parts) < 2 {
			diagnostics = append(diagnostics, diagnostic{
				filepath.ToSlash(filepath.Join("internal", relative)),
				"backend.layout.internal_root_file",
				"files below internal must belong to an allowed technical layer and business owner",
			})
			return nil
		}
		technical := parts[0]
		if !allowedInternalRoots[technical] {
			if !unknownInternalRoots[technical] {
				unknownInternalRoots[technical] = true
				diagnostics = append(diagnostics, diagnostic{
					filepath.ToSlash(filepath.Join("internal", technical)),
					"backend.layout.unknown_internal_root",
					"move source into an allowed internal/<technical-layer>/<business-domain> package; unknown top-level packages are not architecture exceptions",
				})
			}
			return nil
		}
		if technical == "reports" && len(parts) > 2 && (strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), ".sql")) {
			reportOwners[parts[1]] = true
			if strings.HasSuffix(entry.Name(), ".sql") && !hasProductionGoFile(filepath.Dir(path)) {
				diagnostics = append(diagnostics, diagnostic{
					filepath.ToSlash(filepath.Join("internal", relative)),
					"backend.layout.report_definition_missing",
					"embedded Report SQL must sit beside a production Go definition in the same owner package",
				})
			}
		}
		if !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		if len(parts) > 2 && technical == "domain" {
			domainPackages[parts[1]] = true
		}
		if len(parts) > 2 && (technical == "handlers" || technical == "runtimebindings") {
			behaviorDomains[parts[1]] = true
		}
		if technical == "httpapi" {
			if len(parts) == 2 && parts[1] != "router.go" && parts[1] != "router_test.go" {
				diagnostics = append(diagnostics, diagnostic{filepath.ToSlash(filepath.Join("internal", relative)), "backend.layout.http_business_at_root", "HTTP business DTOs, projections, and routes belong under internal/httpapi/<business-domain>"})
			}
			return nil
		}
		if !businessSlicedRoots[technical] {
			return nil
		}
		if len(parts) == 2 {
			diagnostics = append(diagnostics, diagnostic{filepath.ToSlash(filepath.Join("internal", relative)), "backend.layout.business_slice_missing", "implementation must be nested under a business-domain package"})
			return nil
		}
		if forbiddenBusinessSegments[parts[1]] {
			diagnostics = append(diagnostics, diagnostic{filepath.ToSlash(filepath.Join("internal", relative)), "backend.layout.generic_business_package", "replace the generic package with the business domain that owns this behavior"})
		}
		return nil
	})
	for domain := range behaviorDomains {
		if !domainPackages[domain] {
			diagnostics = append(diagnostics, diagnostic{
				path:    filepath.ToSlash(filepath.Join("internal", "domain", domain)),
				code:    "backend.layout.domain_model_missing",
				message: "a Handler or Runtime binding requires an owning internal/domain/<business-domain> package for typed domain values and pure business rules",
			})
		}
	}
	for owner := range reportOwners {
		if !domainPackages[owner] {
			diagnostics = append(diagnostics, diagnostic{
				path:    filepath.ToSlash(filepath.Join("internal", "reports", owner)),
				code:    "backend.layout.report_owner_missing",
				message: "the second Report path segment must be an existing internal/domain/<owner> bounded context; put narrower capabilities below that owner",
			})
		}
	}
	return diagnostics, err
}

func inspectCommandDirectories(root string) ([]diagnostic, error) {
	commandRoot := filepath.Join(root, "cmd")
	entries, err := os.ReadDir(commandRoot)
	if err != nil {
		return nil, err
	}
	var diagnostics []diagnostic
	for _, entry := range entries {
		if entry.IsDir() && (entry.Name() == "runtime" || entry.Name() == "gateway") {
			continue
		}
		path := filepath.ToSlash(filepath.Join("cmd", entry.Name()))
		if entry.IsDir() {
			diagnostics = append(diagnostics, diagnostic{
				path:    path,
				code:    "backend.layout.extra_command_entrypoint",
				message: "cmd/runtime and cmd/gateway are the only product commands; compose background and module behavior into the Runtime instead of adding another command",
			})
			continue
		}
		diagnostics = append(diagnostics, diagnostic{
			path:    path,
			code:    "backend.layout.command_root_file",
			message: "command source belongs in cmd/runtime or cmd/gateway",
		})
	}
	return diagnostics, nil
}

func inspectBackendRootDirectories(root string) ([]diagnostic, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var diagnostics []diagnostic
	for _, entry := range entries {
		if !entry.IsDir() || allowedBackendRootDirectories[entry.Name()] {
			continue
		}
		diagnostics = append(diagnostics, diagnostic{
			path:    entry.Name(),
			code:    "backend.layout.unknown_backend_root_directory",
			message: "backend root directories are a closed set: keep entrypoints in cmd and implementation packages in internal",
		})
	}
	return diagnostics, nil
}

func inspectInternalRootDirectories(root string) ([]diagnostic, error) {
	internalRoot := filepath.Join(root, "internal")
	entries, err := os.ReadDir(internalRoot)
	if err != nil {
		return nil, err
	}
	var diagnostics []diagnostic
	for _, entry := range entries {
		if !entry.IsDir() || allowedInternalRoots[entry.Name()] {
			continue
		}
		diagnostics = append(diagnostics, diagnostic{
			path:    filepath.ToSlash(filepath.Join("internal", entry.Name())),
			code:    "backend.layout.unknown_internal_root",
			message: "internal root directories are a closed technical-layer set; move the package to its real layer and business owner",
		})
	}
	return diagnostics, nil
}

func inspectModuleGraphs(root string) ([]diagnostic, error) {
	var diagnostics []diagnostic
	rootModule := filepath.Clean(filepath.Join(root, "go.mod"))
	rootSum := filepath.Clean(filepath.Join(root, "go.sum"))
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		cleanPath := filepath.Clean(path)
		name := entry.Name()
		relative, relErr := filepath.Rel(root, cleanPath)
		if relErr != nil {
			return relErr
		}
		switch {
		case strings.HasSuffix(name, ".mod") && cleanPath != rootModule:
			diagnostics = append(diagnostics, diagnostic{
				path:    filepath.ToSlash(relative),
				code:    "backend.layout.alternate_module_graph",
				message: "backend/go.mod is the only module graph; remove nested or alternate -modfile modules",
			})
		case name == "go.sum" && cleanPath != rootSum:
			diagnostics = append(diagnostics, diagnostic{
				path:    filepath.ToSlash(relative),
				code:    "backend.layout.alternate_module_graph",
				message: "backend/go.sum is the only module checksum graph; remove the nested module",
			})
		case strings.HasPrefix(name, "go.") && strings.HasSuffix(name, ".sum") && cleanPath != rootSum:
			diagnostics = append(diagnostics, diagnostic{
				path:    filepath.ToSlash(relative),
				code:    "backend.layout.alternate_module_graph",
				message: "backend/go.sum is the only module checksum graph; remove the alternate -modfile checksum",
			})
		}
		return nil
	})
	return diagnostics, err
}

func hasProductionGoFile(directory string) bool {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") && !strings.HasSuffix(entry.Name(), "_test.go") {
			return true
		}
	}
	return false
}
