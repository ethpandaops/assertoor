package web

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/ethpandaops/assertoor/pkg/db"
	"github.com/ethpandaops/assertoor/pkg/events"
	coordinator_types "github.com/ethpandaops/assertoor/pkg/types"
	"github.com/ethpandaops/assertoor/pkg/web/types"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"
)

var routeParamPattern = regexp.MustCompile(`\{([^{}:]+):[^{}]*\}`)

var openAPIMethods = map[string]bool{
	"get":     true,
	"put":     true,
	"post":    true,
	"delete":  true,
	"options": true,
	"head":    true,
	"patch":   true,
	"trace":   true,
}

type routeCoverageCoordinator struct {
	coordinator_types.Coordinator
}

func (routeCoverageCoordinator) Database() *db.Database {
	return nil
}

// TestOpenAPIRouteCoverage checks that api/openapi.yaml documents exactly the
// API routes ConfigureRoutes registers, each with a unique operationId.
func TestOpenAPIRouteCoverage(t *testing.T) {
	registered := registeredAPIRoutes(t)
	documented := documentedAPIOperations(t)

	for _, route := range sortedKeys(registered) {
		if _, ok := documented[route]; !ok {
			t.Errorf("route %s is registered by ConfigureRoutes but missing from api/openapi.yaml; update api/openapi.yaml", route)
		}
	}

	operationRoutes := make(map[string]string, len(documented))

	for _, route := range sortedKeys(documented) {
		if !registered[route] {
			t.Errorf("api/openapi.yaml documents %s, which is not a registered route; update api/openapi.yaml", route)
		}

		operationID := documented[route]
		if operationID == "" {
			t.Errorf("operation %s in api/openapi.yaml has no operationId; update api/openapi.yaml", route)
			continue
		}

		if other, ok := operationRoutes[operationID]; ok {
			t.Errorf("operationId %q is used by both %s and %s in api/openapi.yaml; update api/openapi.yaml", operationID, other, route)
			continue
		}

		operationRoutes[operationID] = route
	}
}

func registeredAPIRoutes(t *testing.T) map[string]bool {
	t.Helper()

	logger := logrus.New()
	logger.SetOutput(io.Discard)

	ws := &Server{
		logger: logger,
		router: mux.NewRouter(),
	}

	webConfig := &types.WebConfig{
		API: &types.APIConfig{Enabled: true},
	}

	err := ws.ConfigureRoutes(webConfig, &types.AIConfig{Enabled: true}, routeCoverageCoordinator{}, events.NewEventBus(logger))
	if err != nil {
		t.Fatalf("configure routes: %v", err)
	}

	routes := map[string]bool{}

	err = ws.router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		methods, methodsErr := route.GetMethods()
		if methodsErr != nil {
			return nil
		}

		path, pathErr := route.GetPathTemplate()
		if pathErr != nil {
			return pathErr
		}

		if strings.HasPrefix(path, "/api/docs/") {
			return nil
		}

		path = routeParamPattern.ReplaceAllString(path, "{$1}")

		for _, method := range methods {
			routes[strings.ToUpper(method)+" "+path] = true
		}

		return nil
	})
	if err != nil {
		t.Fatalf("walk routes: %v", err)
	}

	if len(routes) == 0 {
		t.Fatal("ConfigureRoutes registered no API routes")
	}

	return routes
}

func documentedAPIOperations(t *testing.T) map[string]string {
	t.Helper()

	specPath := filepath.Join("..", "..", "api", "openapi.yaml")

	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read %s: %v", specPath, err)
	}

	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}

	err = yaml.Unmarshal(data, &spec)
	if err != nil {
		t.Fatalf("parse %s: %v", specPath, err)
	}

	operations := map[string]string{}

	for path, item := range spec.Paths {
		for method, value := range item {
			if !openAPIMethods[method] {
				continue
			}

			operation, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("operation %s %s in %s is not a mapping", method, path, specPath)
			}

			operationID, _ := operation["operationId"].(string)
			operations[strings.ToUpper(method)+" "+path] = strings.TrimSpace(operationID)
		}
	}

	if len(operations) == 0 {
		t.Fatalf("%s documents no operations", specPath)
	}

	return operations
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}
