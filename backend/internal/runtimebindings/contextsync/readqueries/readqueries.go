// Package readqueries registers authorized non-analytical ReadQuery definitions
// for the contextsync bounded context.
package readqueries

import (
	_ "embed"

	querymodel "github.com/domainry/domainry-query-sdk/model"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	domainctx "verdent.ai/verdent-recorder/backend/backend/internal/domain/contextsync"
)

//go:embed inbox_list.sql
var inboxListSQL string

func All() []runtimeext.ReadQueryDefinition {
	return []runtimeext.ReadQueryDefinition{
		{
			Key: domainctx.ReadQueryListContexts,
			Query: querymodel.Schema{
				SQL:           inboxListSQL,
				SourceObjects: []string{domainctx.ObjectItem, domainctx.ObjectSource},
				Parameters: []querymodel.Parameter{
					{Key: "status", Type: "text"},
					{Key: "source_id", Type: "text"},
					{Key: "kind", Type: "text"},
					{Key: "search", Type: "text"},
				},
			},
		},
	}
}
