// Package arch holds architecture tests: they read the import graph of the service and fail when a
// package depends on something its layer must not see.
//
// The service follows ports and adapters in the usual Go form:
//   - domain is pure (stdlib, uuid, decimal).
//   - service holds the use cases and declares the ports it needs as interfaces (RebuildRepository).
//     It never imports an adapter or a driver.
//   - repository and sequence (driven adapters), consumer (Kafka driving adapter) and handler (HTTP
//     driving adapter) implement or call those ports.
//   - cmd/server is the only composition root that wires adapters together.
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
	// Core.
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

	// Driven adapters.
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

	// Composition root.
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
