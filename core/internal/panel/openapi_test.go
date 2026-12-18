package panel

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// openAPIDoc is the part of the served document the tests read.
type openAPIDoc struct {
	OpenAPI    string                                 `json:"openapi"`
	Paths      map[string]map[string]openAPIOperation `json:"paths"`
	Components struct {
		Schemas map[string]openAPISchema `json:"schemas"`
	} `json:"components"`
}

type openAPIOperation struct {
	ID          string                `json:"operationId"`
	Summary     string                `json:"summary"`
	Tags        []string              `json:"tags"`
	Permission  string                `json:"x-veil-permission"`
	ConsoleOnly bool                  `json:"x-veil-console-only"`
	Security    []map[string][]string `json:"security"`
	Parameters  []struct {
		Name string `json:"name"`
		In   string `json:"in"`
	} `json:"parameters"`
	RequestBody struct {
		Content map[string]struct {
			Schema openAPISchema `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Description string `json:"description"`
		Content     map[string]struct {
			Schema openAPISchema `json:"schema"`
		} `json:"content"`
	} `json:"responses"`
}

type openAPISchema struct {
	Type       any                      `json:"type"`
	Enum       []string                 `json:"enum"`
	Ref        string                   `json:"$ref"`
	Items      *openAPISchema           `json:"items"`
	Properties map[string]openAPISchema `json:"properties"`
	MaxItems   int                      `json:"maxItems"`
}

func buildTestOpenAPI(t *testing.T) openAPIDoc {
	t.Helper()
	b, err := openAPIJSON((&Panel{}).apiRoutes())
	if err != nil {
		t.Fatal(err)
	}
	var doc openAPIDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// The document describes exactly the routes the API serves, each under its
// own operation ID, so it cannot drift from the registry.
func TestOpenAPIDescribesEveryRoute(t *testing.T) {
	doc := buildTestOpenAPI(t)
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("openapi %q, want 3.1.0", doc.OpenAPI)
	}
	routes := (&Panel{}).apiRoutes()
	for _, rt := range routes {
		op, ok := doc.Paths[rt.path][strings.ToLower(rt.method)]
		if !ok {
			t.Errorf("%s missing from the document", rt.pattern())
			continue
		}
		if op.Summary != rt.summary {
			t.Errorf("%s: summary %q, want %q", rt.pattern(), op.Summary, rt.summary)
		}
	}
	ids := map[string]bool{}
	for path, ops := range doc.Paths {
		for method, op := range ops {
			if ids[op.ID] {
				t.Errorf("%s %s: operation ID %q is taken", method, path, op.ID)
			}
			ids[op.ID] = true
		}
	}
	if len(ids) != len(routes) {
		t.Errorf("document has %d operations, the registry %d routes", len(ids), len(routes))
	}
}

// Listing users: its permission, both credentials, and the user schema the
// reflector reads from userView.
func TestOpenAPIListUsers(t *testing.T) {
	doc := buildTestOpenAPI(t)
	op := doc.Paths["/api/users"]["get"]
	if op.ID != "get_users" || op.Permission != "users:read" || op.ConsoleOnly || !slices.Equal(op.Tags, []string{"users"}) {
		t.Fatalf("operation %+v", op)
	}
	if want := []map[string][]string{{"apiToken": {}}, {"session": {}}}; !reflect.DeepEqual(op.Security, want) {
		t.Errorf("security %v, want an API token or a session", op.Security)
	}
	list := op.Responses["200"].Content["application/json"].Schema
	if list.Items == nil || list.Items.Ref == "" {
		t.Fatalf("200 schema %+v, want an array of a referenced schema", list)
	}
	user := doc.Components.Schemas[strings.TrimPrefix(list.Items.Ref, "#/components/schemas/")]
	for _, field := range []string{"id", "name", "status", "usage_by_node", "workspace", "device_limit"} {
		if _, ok := user.Properties[field]; !ok {
			t.Errorf("user schema lacks %q: %v", field, user.Properties)
		}
	}
	for _, status := range []string{"401", "403", "default"} {
		if _, ok := op.Responses[status]; !ok {
			t.Errorf("no %s answer", status)
		}
	}
}

// schemaOf is the component schema s refers to.
func (doc openAPIDoc) schemaOf(t *testing.T, s openAPISchema) openAPISchema {
	t.Helper()
	got, ok := doc.Components.Schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
	if !ok {
		t.Fatalf("schema %+v names no component", s)
	}
	return got
}

// Creating and editing a user describe their bodies, the settings the two
// share included, and answer the user, whose lists are never null.
func TestOpenAPIUserWrites(t *testing.T) {
	doc := buildTestOpenAPI(t)
	for _, c := range []struct {
		method, path, status string
		fields               []string
	}{
		{"post", "/api/users", "201", []string{"name", "workspace", "quota_bytes", "groups", "tags", "on_hold_days"}},
		{"patch", "/api/users/{id}", "200", []string{"status", "quota_bytes", "groups", "clear_quota", "clear_on_hold"}},
	} {
		op := doc.Paths[c.path][c.method]
		body := doc.schemaOf(t, op.RequestBody.Content["application/json"].Schema)
		for _, field := range c.fields {
			if _, ok := body.Properties[field]; !ok {
				t.Errorf("%s %s: request lacks %q: %v", c.method, c.path, field, body.Properties)
			}
		}
		user := doc.schemaOf(t, op.Responses[c.status].Content["application/json"].Schema)
		if groups := user.Properties["groups"]; groups.Type != "array" {
			t.Errorf("%s %s: groups typed %v, want a list that is never null", c.method, c.path, groups.Type)
		}
	}
}

// The bulk route documents how many users one request may name, and the
// fields each action takes.
func TestOpenAPIBulkUsers(t *testing.T) {
	doc := buildTestOpenAPI(t)
	op := doc.Paths["/api/users/bulk"]["post"]
	body := doc.schemaOf(t, op.RequestBody.Content["application/json"].Schema)
	if ids := body.Properties["ids"]; ids.MaxItems != maxBulkUsers {
		t.Errorf("ids maxItems %d, want %d", ids.MaxItems, maxBulkUsers)
	}
	for _, field := range []string{"action", "patch", "days", "tags"} {
		if _, ok := body.Properties[field]; !ok {
			t.Errorf("request lacks %q: %v", field, body.Properties)
		}
	}
}

// Signing in answers 204 with a session, or 200 naming the step left.
func TestOpenAPILoginSteps(t *testing.T) {
	doc := buildTestOpenAPI(t)
	login := doc.Paths["/api/login"]["post"]
	if _, ok := login.Responses["204"]; !ok {
		t.Errorf("login answers %v, want a 204", login.Responses)
	}
	step := doc.schemaOf(t, login.Responses["200"].Content["application/json"].Schema)
	if next := step.Properties["next"]; !slices.Equal(next.Enum, []string{"2fa", "enroll"}) {
		t.Errorf("next step %+v, want 2fa or enroll", next)
	}
}

// A console-only route takes a session alone and says why; a public route
// takes no credentials; path values are parameters.
func TestOpenAPIRulesAndParameters(t *testing.T) {
	doc := buildTestOpenAPI(t)
	tokens := doc.Paths["/api/tokens/{id}"]["delete"]
	if !tokens.ConsoleOnly || len(tokens.Security) != 1 || tokens.Security[0]["session"] == nil {
		t.Errorf("console-only route: %+v", tokens)
	}
	if len(tokens.Parameters) != 1 || tokens.Parameters[0].Name != "id" || tokens.Parameters[0].In != "path" {
		t.Errorf("parameters %+v, want the id path value", tokens.Parameters)
	}
	if deleted, ok := tokens.Responses["204"]; !ok || deleted.Content != nil {
		t.Errorf("delete answers %+v, want 204 with no body", tokens.Responses)
	}
	if export := doc.Paths["/api/users/export"]["get"].Responses["200"]; !strings.Contains(export.Description, "not described") {
		t.Errorf("the export's untyped 200 reads %q, as if it had no body", export.Description)
	}
	if login := doc.Paths["/api/login"]["post"]; len(login.Security) != 0 {
		t.Errorf("public route asks for %v", login.Security)
	}
	if _, ok := doc.Paths["/api/users"]["post"].Responses["201"]; !ok {
		t.Error("creating a user answers no 201")
	}
}

// The document is served to anyone signed in, a token included, and to no
// one else.
func TestServeOpenAPI(t *testing.T) {
	f := newAPIFixture(t)
	if rec := f.call("GET", "/api/openapi.json", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d, want 401", rec.Code)
	}
	f.login(t)
	var created struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "docs", "scopes": []string{"users:read"}}), http.StatusCreated, &created)
	var doc openAPIDoc
	mustDecode(t, f.send("GET", "/api/openapi.json", nil, withToken(created.Secret)), http.StatusOK, &doc)
	if _, ok := doc.Paths["/api/openapi.json"]["get"]; !ok {
		t.Error("the document does not describe itself")
	}
}
