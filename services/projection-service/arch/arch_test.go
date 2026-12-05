// Package arch checks the service's import graph against its ports-and-adapters layering.
package arch

import "testing"

var (
	httpLibs  = []string{"net/http", "github.com/gin-gonic/gin", "go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin"}
	dbLibs    = []string{"github.com/jackc/pgx", "database/sql"}
	kafkaLibs = []string{"github.com/twmb/franz-go"}
)

func concat(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

var rules = map[string]rule{
	"internal/domain": {
		externalOnly: []string{"github.com/google/uuid", "github.com/shopspring/decimal"},
	},
	"internal/service": {
		internal:  []string{"internal/domain", "internal/metrics"},
		forbidden: concat(httpLibs, dbLibs, kafkaLibs),
	},

	// Driving adapters. pgxpool is allowed in handler only for the /ready probe.
	"internal/handler": {
		internal:  []string{"internal/domain", "internal/service"},
		forbidden: concat(kafkaLibs, []string{"github.com/jackc/pgx/v5/pgconn", "github.com/jackc/pgx/v5/pgtype", "database/sql"}),
	},
	"internal/consumer": {
		internal:  []string{"internal/config", "internal/domain", "internal/metrics", "internal/sequence"},
		forbidden: httpLibs,
	},

	"internal/repository": {
		internal:  []string{"internal/domain", "internal/sequence"},
		forbidden: concat(httpLibs, kafkaLibs),
	},
	"internal/sequence": {
		forbidden: concat(httpLibs, kafkaLibs),
	},

	// Cross-cutting leaves: they import no other package of the service.
	"internal/config":        {forbidden: concat(httpLibs, dbLibs, kafkaLibs)},
	"internal/logging":       {forbidden: concat(httpLibs, dbLibs, kafkaLibs)},
	"internal/metrics":       {forbidden: concat(httpLibs, dbLibs, kafkaLibs)},
	"internal/observability": {forbidden: concat(httpLibs, dbLibs, kafkaLibs)},

	"cmd/server": {
		internal: []string{
			"internal/config", "internal/consumer", "internal/handler", "internal/logging",
			"internal/observability", "internal/repository", "internal/service",
		},
	},
}

func TestArchitecture(t *testing.T) {
	checkRules(t, rules)
}
