package contracts_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

type openAPIOperation struct {
	Summary     string `json:"summary"`
	Description string `json:"description"`
	Responses   map[string]struct {
		Schema struct {
			Ref string `json:"$ref"`
		} `json:"schema"`
	} `json:"responses"`
	Parameters []struct {
		Name   string `json:"name"`
		In     string `json:"in"`
		Schema struct {
			Ref string `json:"$ref"`
		} `json:"schema"`
	} `json:"parameters"`
}

type openAPIDefinition struct {
	Description string `json:"description"`
	Properties  map[string]struct {
		Description string `json:"description"`
	} `json:"properties"`
}

type openAPISpec struct {
	Swagger string `json:"swagger"`
	Info    struct {
		Title       string `json:"title"`
		Version     string `json:"version"`
		Description string `json:"description"`
	} `json:"info"`
	SecurityDefinitions map[string]struct {
		Type string `json:"type"`
		Name string `json:"name"`
		In   string `json:"in"`
	} `json:"securityDefinitions"`
	Security    []map[string][]string                  `json:"security"`
	Paths       map[string]map[string]openAPIOperation `json:"paths"`
	Definitions map[string]openAPIDefinition           `json:"definitions"`
}

func TestOpenAPISpecCoversProtoContracts(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "gen", "openapi", "tranche.swagger.json"))
	if err != nil {
		t.Fatalf("read generated OpenAPI spec: %v", err)
	}
	var spec openAPISpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("decode generated OpenAPI spec: %v", err)
	}
	if spec.Swagger != "2.0" || spec.Info.Title != "Tranche API" || spec.Info.Version != "v1" || spec.Info.Description == "" {
		t.Fatalf("OpenAPI header = %q %+v", spec.Swagger, spec.Info)
	}
	security, ok := spec.SecurityDefinitions["bearer_auth"]
	if !ok || security.Name != "Authorization" || security.In != "header" || security.Type != "apiKey" {
		t.Fatalf("bearer_auth security definition = %+v", security)
	}
	if len(spec.Security) == 0 {
		t.Fatal("OpenAPI spec has no global security requirement")
	}

	protoMethods := 0
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(string(file.Package()), "tranche.") {
			return true
		}
		services := file.Services()
		for i := 0; i < services.Len(); i++ {
			methods := services.Get(i).Methods()
			for j := 0; j < methods.Len(); j++ {
				method := methods.Get(j)
				httpMethod, path, ok := methodHTTPRule(methods.Get(j))
				if !ok {
					t.Errorf("method %s has no google.api.http rule", method.FullName())
					continue
				}
				protoMethods++
				operation, ok := spec.Paths[path][strings.ToLower(httpMethod)]
				if !ok {
					t.Errorf("OpenAPI spec has no %s %s for %s", httpMethod, path, method.FullName())
					continue
				}
				if operation.Summary == "" || operation.Description == "" {
					t.Errorf("OpenAPI operation for %s has no summary or description", method.FullName())
				}
				success, ok := operation.Responses["200"]
				if !ok || !strings.HasPrefix(success.Schema.Ref, "#/definitions/") {
					t.Errorf("OpenAPI operation for %s has no 200 definition reference: %+v",
						method.FullName(), operation.Responses["200"])
				}
				failure, ok := operation.Responses["default"]
				if !ok || failure.Schema.Ref != "#/definitions/v1Error" {
					t.Errorf("OpenAPI operation for %s has default error ref %q, want #/definitions/v1Error",
						method.FullName(), failure.Schema.Ref)
				}
				if httpMethod == "POST" {
					assertMutationBodyHasIdempotencyKey(t, spec, method, operation)
				}
			}
		}
		return true
	})

	specOperations := 0
	for path, item := range spec.Paths {
		for method := range item {
			specOperations++
			if method != strings.ToLower(method) {
				t.Errorf("OpenAPI method key %q for %s is not lowercase", method, path)
			}
		}
	}
	if protoMethods == 0 || specOperations != protoMethods {
		t.Fatalf("OpenAPI operations = %d, proto methods = %d", specOperations, protoMethods)
	}
}

func assertMutationBodyHasIdempotencyKey(
	t *testing.T,
	spec openAPISpec,
	method protoreflect.MethodDescriptor,
	operation openAPIOperation,
) {
	t.Helper()
	ref := ""
	for _, parameter := range operation.Parameters {
		if parameter.In == "body" {
			ref = parameter.Schema.Ref
			break
		}
	}
	name := strings.TrimPrefix(ref, "#/definitions/")
	definition, ok := spec.Definitions[name]
	if !ok {
		t.Errorf("mutation %s body schema %q is missing", method.FullName(), ref)
		return
	}
	if _, ok := definition.Properties["idempotency_key"]; !ok {
		t.Errorf("mutation %s body schema %q has no idempotency_key property", method.FullName(), name)
	}
}

func TestOpenAPISpecDocumentsEveryDefinition(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "gen", "openapi", "tranche.swagger.json"))
	if err != nil {
		t.Fatalf("read generated OpenAPI spec: %v", err)
	}
	var spec openAPISpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("decode generated OpenAPI spec: %v", err)
	}
	errorDefinition, ok := spec.Definitions["v1Error"]
	if !ok {
		t.Fatal("OpenAPI spec has no v1Error definition")
	}
	for _, field := range []string{"code", "message", "reason_code", "field_violations", "request_id", "idempotency_key"} {
		if _, ok := errorDefinition.Properties[field]; !ok {
			t.Errorf("v1Error has no %s property", field)
		}
	}
	for name, definition := range spec.Definitions {
		if strings.TrimSpace(definition.Description) == "" {
			t.Errorf("OpenAPI definition %s has no description", name)
		}
		for property, field := range definition.Properties {
			if strings.TrimSpace(field.Description) == "" {
				t.Errorf("OpenAPI definition %s property %s has no description", name, property)
			}
			if property != strings.ToLower(property) {
				t.Errorf("OpenAPI definition %s property %s is not snake_case", name, property)
			}
		}
	}
}

func methodHTTPRule(method protoreflect.MethodDescriptor) (string, string, bool) {
	options := method.Options()
	if options == nil {
		return "", "", false
	}
	extension := proto.GetExtension(options, annotations.E_Http)
	rule, ok := extension.(*annotations.HttpRule)
	if !ok || rule == nil {
		return "", "", false
	}
	switch {
	case rule.GetGet() != "":
		return "GET", rule.GetGet(), true
	case rule.GetPost() != "":
		return "POST", rule.GetPost(), true
	case rule.GetPut() != "":
		return "PUT", rule.GetPut(), true
	case rule.GetPatch() != "":
		return "PATCH", rule.GetPatch(), true
	case rule.GetDelete() != "":
		return "DELETE", rule.GetDelete(), true
	default:
		return "", "", false
	}
}
