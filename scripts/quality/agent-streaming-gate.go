// Command agent-streaming-gate enforces the product-side Agent streaming
// boundary. The Agent owner supplies transport, durable ordering and
// projection; products supply one serialized queue and presentation only.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type diagnostic struct {
	path    string
	code    string
	message string
}

type sourceFile struct {
	path string
	body string
}

var atomicToolMarker = regexp.MustCompile(`(?m)^\s*//domainry:agent-tool-atomic\s+reason=\S.*$`)
var rawFetchPattern = regexp.MustCompile(`\bfetch\s*\(`)

var frontendForbiddenPatterns = []struct {
	pattern *regexp.Regexp
	code    string
	message string
}{
	{regexp.MustCompile(`\bnew\s+EventSource\s*\(`), "agent.frontend.local_sse_forbidden", "use @domainry/agent-client; do not implement a project-local SSE transport"},
	{regexp.MustCompile(`\buseChat\s*\(`), "agent.frontend.second_chat_state_forbidden", "AI Elements is presentation only; do not add useChat as a second Agent state source"},
	{regexp.MustCompile(`\bDefaultChatTransport\b`), "agent.frontend.second_transport_forbidden", "use the Domainry Agent owner transport, not AI SDK DefaultChatTransport"},
	{regexp.MustCompile(`\brefetchInterval\b`), "agent.frontend.polling_forbidden", "active Agent execution must be driven by one SSE stream, not a refetch interval"},
	{regexp.MustCompile(`\bsetInterval\s*\(`), "agent.frontend.polling_forbidden", "do not drive active Agent execution with a timer"},
	{regexp.MustCompile(`\bDOMAINRY_AGENT_EVENT_TYPES\b`), "agent.frontend.local_protocol_forbidden", "do not declare a project-local Agent event protocol"},
}

func main() {
	project := flag.String("project", "", "product root to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run agent-streaming-gate/main.go --project <project>")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent streaming gate: resolve project: %v\n", err)
		os.Exit(2)
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		fmt.Fprintf(os.Stderr, "agent streaming gate: project directory is unavailable: %s\n", root)
		os.Exit(2)
	}
	diagnostics, activated, err := inspect(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent streaming gate: %v\n", err)
		os.Exit(2)
	}
	if len(diagnostics) == 0 {
		fmt.Printf("agent streaming gate passed: %s (frontend activated=%t)\n", root, activated)
		return
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		if diagnostics[i].path != diagnostics[j].path {
			return diagnostics[i].path < diagnostics[j].path
		}
		return diagnostics[i].code < diagnostics[j].code
	})
	for _, item := range diagnostics {
		fmt.Fprintf(os.Stderr, "%s: %s: %s\n", item.path, item.code, item.message)
	}
	fmt.Fprintf(os.Stderr, "agent streaming gate failed: %d finding(s)\n", len(diagnostics))
	os.Exit(1)
}

func inspect(root string) ([]diagnostic, bool, error) {
	frontend, tests, err := readFrontend(root)
	if err != nil {
		return nil, false, err
	}
	packageBody, _ := os.ReadFile(filepath.Join(root, "frontend", "package.json"))
	packageText := string(packageBody)
	hasRuntimeAgentDependency := hasRuntimeDependency(packageText, "@domainry/agent-client")
	productionText := joinSources(frontend)
	testText := joinSources(tests)
	activated := strings.Contains(packageText, `"@domainry/agent-client"`) ||
		strings.Contains(productionText, "@domainry/agent-client") ||
		strings.Contains(productionText, "/agent/conversations") ||
		(strings.Contains(productionText, "events/stream") && strings.Contains(strings.ToLower(productionText), "run"))

	var diagnostics []diagnostic
	if activated {
		diagnostics = append(diagnostics, inspectFrontend(hasRuntimeAgentDependency, productionText, testText, frontend)...)
	}
	backendDiagnostics, err := inspectBackend(root)
	if err != nil {
		return nil, activated, err
	}
	diagnostics = append(diagnostics, backendDiagnostics...)
	return uniqueDiagnostics(diagnostics), activated, nil
}

func inspectFrontend(hasRuntimeAgentDependency bool, productionText, testText string, files []sourceFile) []diagnostic {
	var diagnostics []diagnostic
	add := func(code, message string) {
		diagnostics = append(diagnostics, diagnostic{"frontend", code, message})
	}
	if !hasRuntimeAgentDependency {
		add("agent.frontend.owner_client_dependency_missing", "declare @domainry/agent-client as the single Agent transport/projection dependency")
	}
	for token, item := range map[string]diagnostic{
		"streamRun(":                           {"frontend", "agent.frontend.owner_stream_missing", "consume the published Agent client streamRun contract"},
		"projectAgentRun(":                     {"frontend", "agent.frontend.owner_projection_missing", "derive live and historical state through projectAgentRun"},
		"DOMAINRY_AGENT_STREAM_QUEUE_CONTRACT": {"frontend", "agent.frontend.queue_contract_missing", "declare the serialized Agent queue contract in production source"},
		"serialized-monotonic-cursor-v1":       {"frontend", "agent.frontend.queue_contract_version_missing", "use the serialized-monotonic-cursor-v1 queue contract"},
		"DOMAINRY_AGENT_UI_IMPLEMENTATION":     {"frontend", "agent.frontend.ui_implementation_missing", "declare cline-style or ai-elements presentation ownership"},
	} {
		if !strings.Contains(productionText, token) {
			diagnostics = append(diagnostics, item)
		}
	}
	hasClineUI := strings.Contains(productionText, `DOMAINRY_AGENT_UI_IMPLEMENTATION = "cline-style"`) || strings.Contains(productionText, `DOMAINRY_AGENT_UI_IMPLEMENTATION = 'cline-style'`)
	hasElementsUI := strings.Contains(productionText, `DOMAINRY_AGENT_UI_IMPLEMENTATION = "ai-elements"`) || strings.Contains(productionText, `DOMAINRY_AGENT_UI_IMPLEMENTATION = 'ai-elements'`)
	if strings.Contains(productionText, "DOMAINRY_AGENT_UI_IMPLEMENTATION") && !hasClineUI && !hasElementsUI {
		add("agent.frontend.ui_implementation_invalid", "DOMAINRY_AGENT_UI_IMPLEMENTATION must be exactly cline-style or ai-elements")
	}
	if hasElementsUI && !strings.Contains(productionText, "components/ai-elements/") {
		add("agent.frontend.ai_elements_source_missing", "ai-elements mode must use current source-installed components under components/ai-elements")
	}

	for _, file := range files {
		if !agentRelated(file.body) {
			continue
		}
		for _, item := range frontendForbiddenPatterns {
			if item.pattern.MatchString(file.body) {
				diagnostics = append(diagnostics, diagnostic{file.path, item.code, item.message})
			}
		}
		if strings.Contains(file.body, "events/stream") && (rawFetchPattern.MatchString(file.body) || strings.Contains(file.body, "ReadableStream")) {
			diagnostics = append(diagnostics, diagnostic{file.path, "agent.frontend.raw_stream_forbidden", "raw Agent stream parsing is owner-client behavior"})
		}
	}

	for _, required := range []string{
		"DOMAINRY_AGENT_STREAM_QUEUE_TEST_MATRIX",
		"out_of_order",
		"duplicate",
		"gap_recovery",
		"reconnect_cursor",
		"stale_run",
		"live_history_parity",
		"DOMAINRY_AGENT_STREAM_RUNTIME_CONTRACT",
		"single-sse-no-polling-v1",
	} {
		if !strings.Contains(testText, required) {
			diagnostics = append(diagnostics, diagnostic{"frontend", "agent.frontend.queue_test_contract_missing", fmt.Sprintf("Agent test source must cover %s", required)})
		}
	}
	return diagnostics
}

func inspectBackend(root string) ([]diagnostic, error) {
	backend := filepath.Join(root, "backend")
	if info, err := os.Stat(backend); err != nil || !info.IsDir() {
		return nil, nil
	}
	type packageState struct {
		path          string
		definitions   int
		planned       int
		hasProgress   bool
		atomicMarkers int
	}
	packages := map[string]*packageState{}
	var diagnostics []diagnostic
	err := filepath.WalkDir(backend, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != backend && ignoredDirectory(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		bodyBytes, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		body := string(bodyBytes)
		relative, _ := filepath.Rel(root, path)
		relative = filepath.ToSlash(relative)
		fileSet := token.NewFileSet()
		parsed, parseErr := parser.ParseFile(fileSet, path, bodyBytes, parser.ParseComments)
		if parseErr != nil {
			return fmt.Errorf("parse %s: %w", path, parseErr)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			value, unquoteErr := strconv.Unquote(literal.Value)
			if unquoteErr == nil && (value == "tool.progress" || value == "tool.output.delta") {
				diagnostics = append(diagnostics, diagnostic{relative, "agent.backend.local_event_protocol_forbidden", "publish through the owner SDK; do not emit raw Agent event names"})
			}
			return true
		})
		if !strings.Contains(body, "domainry-tools-sdk") && !strings.Contains(body, "toolsdk.") {
			return nil
		}
		aliases := toolSDKAliases(parsed)
		if len(aliases) == 0 {
			return nil
		}
		directory := filepath.Dir(path)
		state := packages[directory]
		if state == nil {
			packageRelative, _ := filepath.Rel(root, directory)
			state = &packageState{path: filepath.ToSlash(packageRelative)}
			packages[directory] = state
		}
		state.atomicMarkers += len(atomicToolMarker.FindAllString(body, -1))
		ast.Inspect(parsed, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok || !isToolDefinition(literal.Type, aliases) {
				return true
			}
			state.definitions++
			if compositeHasNonEmptyKey(literal, "ExecutionPlan") {
				state.planned++
			}
			return true
		})
		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if ok && isToolSelector(call.Fun, aliases, "ReportProgress") {
				state.hasProgress = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, state := range packages {
		if state.definitions == 0 {
			continue
		}
		nonAtomic := state.definitions - state.atomicMarkers
		if nonAtomic < 0 {
			nonAtomic = 0
		}
		if state.planned < nonAtomic {
			diagnostics = append(diagnostics, diagnostic{state.path, "agent.backend.execution_plan_missing", "every non-atomic tool Definition must declare ExecutionPlan before its first real stage; use //domainry:agent-tool-atomic reason=<reason> only for a truly indivisible tool"})
		}
		if nonAtomic > 0 && !state.hasProgress {
			diagnostics = append(diagnostics, diagnostic{state.path, "agent.backend.progress_reporting_missing", "non-atomic tools must synchronously call toolsdk.ReportProgress around their real stages"})
		}
	}
	return diagnostics, nil
}

func readFrontend(root string) ([]sourceFile, []sourceFile, error) {
	frontend := filepath.Join(root, "frontend")
	if info, err := os.Stat(frontend); err != nil || !info.IsDir() {
		return nil, nil, nil
	}
	var production, tests []sourceFile
	err := filepath.WalkDir(frontend, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != frontend && ignoredDirectory(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		extension := filepath.Ext(path)
		if extension != ".ts" && extension != ".tsx" && extension != ".js" && extension != ".jsx" && extension != ".mjs" {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		item := sourceFile{filepath.ToSlash(relative), string(body)}
		lower := strings.ToLower(filepath.ToSlash(path))
		if strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") || strings.Contains(lower, ".stories.") || strings.Contains(lower, "/test/") || strings.Contains(lower, "/tests/") || strings.Contains(lower, "/__tests__/") || strings.Contains(lower, "/e2e/") {
			tests = append(tests, item)
		} else {
			production = append(production, item)
		}
		return nil
	})
	return production, tests, err
}

func toolSDKAliases(file *ast.File) map[string]bool {
	aliases := map[string]bool{}
	for _, item := range file.Imports {
		path := strings.Trim(item.Path.Value, `"`)
		if !strings.HasSuffix(path, "/domainry-tools-sdk") {
			continue
		}
		name := "toolsdk"
		if item.Name != nil {
			name = item.Name.Name
		}
		aliases[name] = true
	}
	return aliases
}

func isToolDefinition(expression ast.Expr, aliases map[string]bool) bool {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Definition" {
		return false
	}
	owner, ok := selector.X.(*ast.Ident)
	return ok && aliases[owner.Name]
}

func compositeHasNonEmptyKey(literal *ast.CompositeLit, name string) bool {
	for _, element := range literal.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := pair.Key.(*ast.Ident)
		if !ok || key.Name != name {
			continue
		}
		value, ok := pair.Value.(*ast.CompositeLit)
		if ok && len(value.Elts) > 0 {
			return true
		}
	}
	return false
}

func hasRuntimeDependency(packageText, name string) bool {
	var manifest struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(packageText), &manifest); err != nil {
		return false
	}
	_, ok := manifest.Dependencies[name]
	return ok
}

func isToolSelector(expression ast.Expr, aliases map[string]bool, name string) bool {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != name {
		return false
	}
	owner, ok := selector.X.(*ast.Ident)
	return ok && aliases[owner.Name]
}

func agentRelated(body string) bool {
	return strings.Contains(body, "@domainry/agent-client") || strings.Contains(body, "DOMAINRY_AGENT_") || strings.Contains(body, "/agent/conversations") || strings.Contains(body, "events/stream") || strings.Contains(body, "streamRun(")
}

func ignoredDirectory(name string) bool {
	switch name {
	case ".git", ".build", "build", "coverage", "dist", "node_modules", "vendor":
		return true
	}
	return false
}

func joinSources(files []sourceFile) string {
	var builder strings.Builder
	for _, file := range files {
		builder.WriteString(file.body)
		builder.WriteByte('\n')
	}
	return builder.String()
}

func uniqueDiagnostics(items []diagnostic) []diagnostic {
	seen := map[string]bool{}
	result := make([]diagnostic, 0, len(items))
	for _, item := range items {
		key, _ := json.Marshal([]string{item.path, item.code, item.message})
		if seen[string(key)] {
			continue
		}
		seen[string(key)] = true
		result = append(result, item)
	}
	return result
}
