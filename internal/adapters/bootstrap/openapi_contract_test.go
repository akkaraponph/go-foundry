package bootstrap

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestOpenAPIContractCoversMountedRoutes catches route additions/removals that
// are not reflected in the published HTTP contract. The response behavior is
// exercised by the handler and integration tests alongside this route check.
func TestOpenAPIContractCoversMountedRoutes(t *testing.T) {
	data, err := os.ReadFile("../../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OpenAPI    string                            `yaml:"openapi"`
		Paths      map[string]map[string]interface{} `yaml:"paths"`
		Components struct {
			Responses map[string]map[string]interface{} `yaml:"responses"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse docs/openapi.yaml: %v", err)
	}
	if doc.OpenAPI != "3.1.0" || len(doc.Paths) == 0 {
		t.Fatalf("invalid OpenAPI document header or empty paths: version=%q paths=%d", doc.OpenAPI, len(doc.Paths))
	}

	app := newTenantFiberApp(&runtime{}, staticVerifier{}, nil)
	defer app.Shutdown()
	contract := make(map[string]bool)
	for path, pathItem := range doc.Paths {
		for method, rawOperation := range pathItem {
			if !isHTTPMethod(method) {
				continue
			}
			op, ok := rawOperation.(map[string]interface{})
			if !ok {
				t.Fatalf("%s %s is not an operation object", strings.ToUpper(method), path)
			}
			if id, ok := op["operationId"].(string); !ok || id == "" {
				t.Errorf("%s %s has no operationId", strings.ToUpper(method), path)
			}
			if responses, ok := op["responses"].(map[string]interface{}); !ok || len(responses) == 0 {
				t.Errorf("%s %s has no documented responses", strings.ToUpper(method), path)
			} else {
				for code, rawResponse := range responses {
					ref, ok := rawResponse.(map[string]interface{})
					if !ok || ref["$ref"] == nil {
						continue
					}
					reference, ok := ref["$ref"].(string)
					if !ok || !strings.HasPrefix(reference, "#/components/responses/") {
						t.Errorf("%s %s response %s has invalid component reference %v", strings.ToUpper(method), path, code, ref["$ref"])
						continue
					}
					responseName := strings.TrimPrefix(reference, "#/components/responses/")
					response, found := doc.Components.Responses[responseName]
					if !found {
						t.Errorf("%s %s response %s references missing component %q", strings.ToUpper(method), path, code, responseName)
						continue
					}
					if code == "204" {
						if _, hasBody := response["content"]; hasBody {
							t.Errorf("%s %s documents a body for 204", strings.ToUpper(method), path)
						}
					}
				}
			}
			if path == "/health" || path == "/readyz" {
				if security, ok := op["security"].([]interface{}); !ok || len(security) != 0 {
					t.Errorf("probe %s %s must be unauthenticated", strings.ToUpper(method), path)
				}
			} else {
				security, ok := op["security"].([]interface{})
				if !ok || len(security) == 0 {
					t.Errorf("workspace route %s %s must require bearer authentication", strings.ToUpper(method), path)
					continue
				}
				credentials, ok := security[0].(map[string]interface{})
				if !ok || credentials["bearerAuth"] == nil {
					t.Errorf("workspace route %s %s does not declare bearerAuth", strings.ToUpper(method), path)
				}
			}
			contract[strings.ToUpper(method)+" "+path] = true
		}
	}

	registered := make(map[string]bool)
	for _, routes := range app.Stack() {
		for _, route := range routes {
			if !isHTTPMethod(strings.ToLower(route.Method)) {
				continue
			}
			path := route.Path
			for _, param := range route.Params {
				path = strings.Replace(path, ":"+param, "{"+param+"}", 1)
			}
			operation := route.Method + " " + path
			if contract[operation] {
				registered[operation] = true
				continue
			}
			// Fiber exposes app.Use middleware as all-method routes at / and
			// /workspaces. They are not HTTP operations and are omitted here.
			if path == "/" || path == "/workspaces" {
				continue
			}
			t.Errorf("mounted route missing from OpenAPI: %s", operation)
		}
	}
	for operation := range contract {
		if !registered[operation] {
			t.Errorf("OpenAPI operation is not mounted: %s", operation)
		}
	}
}

func isHTTPMethod(method string) bool {
	switch strings.ToLower(method) {
	case "get", "post", "put", "patch", "delete":
		return true
	default:
		return false
	}
}
