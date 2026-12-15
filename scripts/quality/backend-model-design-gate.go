// Command backend-model-design-gate rejects storage shortcuts that hide
// queryable business structure inside opaque JSON documents.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type projectModel struct {
	Objects map[string]modelObject `json:"objects"`
}

type modelObject struct {
	Fields map[string]json.RawMessage `json:"fields"`
}

type diagnostic struct {
	object  string
	field   string
	code    string
	message string
}

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-model-design-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend model design gate: resolve project directory: %v\n", err)
		os.Exit(2)
	}
	modelPath := filepath.Join(root, "model.json")
	content, err := os.ReadFile(modelPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backend model design gate: read %s: %v\n", modelPath, err)
		os.Exit(2)
	}
	var model projectModel
	if err := json.Unmarshal(content, &model); err != nil {
		fmt.Fprintf(os.Stderr, "backend model design gate: decode %s: %v\n", modelPath, err)
		os.Exit(2)
	}
	diagnostics := inspectModel(model)
	if len(diagnostics) == 0 {
		fmt.Printf("backend model design gate passed: %s\n", root)
		return
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		if diagnostics[i].object != diagnostics[j].object {
			return diagnostics[i].object < diagnostics[j].object
		}
		if diagnostics[i].field != diagnostics[j].field {
			return diagnostics[i].field < diagnostics[j].field
		}
		return diagnostics[i].code < diagnostics[j].code
	})
	fmt.Fprintf(os.Stderr, "backend model design gate failed: %d finding(s)\n", len(diagnostics))
	for _, finding := range diagnostics {
		fmt.Fprintf(os.Stderr, "model.json:1:1: %s: objects.%s.fields.%s: %s\n", finding.code, finding.object, finding.field, finding.message)
	}
	os.Exit(1)
}

func inspectModel(model projectModel) []diagnostic {
	var diagnostics []diagnostic
	for objectKey, object := range model.Objects {
		for fieldKey, raw := range object.Fields {
			var declaration string
			if err := json.Unmarshal(raw, &declaration); err != nil {
				diagnostics = append(diagnostics, diagnostic{
					object: objectKey, field: fieldKey,
					code:    "backend.model.compact_field_required",
					message: "business fields must use Runtime compact string declarations",
				})
				continue
			}
			fieldType := compactFieldType(declaration)
			if fieldType == "json" {
				diagnostics = append(diagnostics, diagnostic{
					object: objectKey, field: fieldKey,
					code:    "backend.model.json_field_forbidden",
					message: "project business objects must expose queryable fields and relations instead of storing an opaque JSON document",
				})
			}
			if isTextField(fieldType) && jsonEncodedFieldName(fieldKey) {
				diagnostics = append(diagnostics, diagnostic{
					object: objectKey, field: fieldKey,
					code:    "backend.model.json_text_laundering",
					message: "do not hide JSON in text/long_text; model the values as fields, relations, or an owning module artifact",
				})
			}
			if (fieldKey == "state" || fieldKey == "status" || fieldKey == "stage") && fieldType != "select" {
				diagnostics = append(diagnostics, diagnostic{
					object: objectKey, field: fieldKey,
					code:    "backend.model.state_field_not_select",
					message: "a finite business state dimension must use a select declaration with stable values",
				})
			}
		}
	}
	return diagnostics
}

func compactFieldType(declaration string) string {
	head := strings.SplitN(strings.TrimSpace(declaration), ";", 2)[0]
	if index := strings.IndexByte(head, '='); index >= 0 {
		head = head[:index]
	}
	head = strings.TrimSuffix(head, "!")
	switch {
	case strings.HasPrefix(head, "relation"):
		return "relation"
	case strings.HasPrefix(head, "select"):
		return "select"
	default:
		return head
	}
}

func isTextField(fieldType string) bool {
	return fieldType == "text" || fieldType == "long_text"
}

func jsonEncodedFieldName(fieldKey string) bool {
	return fieldKey == "json" || strings.HasSuffix(fieldKey, "_json") || strings.HasPrefix(fieldKey, "json_")
}
