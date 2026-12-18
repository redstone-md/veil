package panel

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"

	"github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi31"

	"github.com/redstone-md/veil/core/internal/buildinfo"
)

// Security scheme names in the OpenAPI document.
const (
	apiTokenScheme = "apiToken"
	sessionScheme  = "session"
)

// errorBody is what the API answers a refused or failed request with:
// error is the code the console turns into a message, or an English
// sentence. Only the routes that refuse with a code beside a sentence fill
// code. It documents writeError; 401 and 404 answer with no body.
type errorBody struct {
	Error string `json:"error" required:"true"`
	Code  string `json:"code,omitempty"`
}

// servedOpenAPI is the document GET /api/openapi.json answers. The route
// registry does not depend on the panel's state, so it is built once. It is
// set in init because the registry names the handler that serves it.
var servedOpenAPI func() ([]byte, error)

func init() {
	servedOpenAPI = sync.OnceValues(func() ([]byte, error) { return openAPIJSON((&Panel{}).apiRoutes()) })
}

// handleOpenAPI is GET /api/openapi.json: the operator API described as
// OpenAPI 3.1, for anyone signed in.
func (p *Panel) handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	b, err := servedOpenAPI()
	if err != nil {
		p.fail(w, "build openapi", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// openAPIJSON describes routes as an OpenAPI 3.1 document: one operation
// per route, with its rule as security, permission and notes, and the
// schemas of its request and response bodies reflected from their types.
func openAPIJSON(routes []route) ([]byte, error) {
	r := openapi31.NewReflector()
	r.Spec.Info.WithTitle("Veil panel API").WithVersion(buildinfo.Version)
	r.Spec.SetHTTPBearerTokenSecurity(apiTokenScheme, "", "An API token issued in the console or by POST /api/tokens.")
	r.Spec.SetAPIKeySecurity(sessionScheme, sessionCookie, openapi.InCookie,
		"The console's session. State-changing requests must be sent as application/json.")
	for _, rt := range routes {
		if err := addOperation(r, rt); err != nil {
			return nil, fmt.Errorf("%s: %w", rt.pattern, err)
		}
	}
	return r.Spec.MarshalJSON()
}

func addOperation(r *openapi31.Reflector, rt route) error {
	method, path, _ := strings.Cut(rt.pattern, " ")
	params, err := pathParams(path)
	if err != nil {
		return err
	}
	oc, err := r.NewOperationContext(method, path)
	if err != nil {
		return err
	}
	op := oc.(openapi31.OperationExposer).Operation()
	op.WithID(operationID(method, path)).WithSummary(rt.summary).WithTags(pathArea(path))
	for _, name := range params {
		param := openapi31.Parameter{Name: name, In: openapi31.ParameterInPath}
		op.Parameters = append(op.Parameters, param.WithRequired(true).WithSchemaItem("type", "string").ToParameterOrRef())
	}
	describeRule(oc, op, rt.rule)

	if rt.request != nil {
		oc.AddReqStructure(reflect.New(rt.request).Interface(), openapi.WithContentType("application/json"))
	}
	switch status := rt.successStatus(); {
	case rt.response != nil:
		oc.AddRespStructure(reflect.New(rt.response).Interface(), openapi.WithHTTPStatus(status))
	case status == http.StatusNoContent:
		oc.AddRespStructure(nil, openapi.WithHTTPStatus(status))
	default: // a body with no named type, or not JSON
		oc.AddRespStructure(nil, openapi.WithHTTPStatus(status), described("Success; the body is not described here."))
	}
	if alt := rt.alternate; alt != nil {
		oc.AddRespStructure(reflect.New(alt.body).Interface(), openapi.WithHTTPStatus(alt.status), described(alt.when))
	}

	if !rt.rule.public {
		oc.AddRespStructure(nil, openapi.WithHTTPStatus(http.StatusUnauthorized),
			described("No valid credentials; no body."))
		oc.AddRespStructure(new(errorBody), openapi.WithHTTPStatus(http.StatusForbidden),
			described(`The caller may not do this: {"error": "forbidden"}.`))
	}
	if len(params) > 0 {
		oc.AddRespStructure(nil, openapi.WithHTTPStatus(http.StatusNotFound),
			described("No such thing, or none the caller may see; no body."))
	}
	oc.AddRespStructure(new(errorBody), func(cu *openapi.ContentUnit) {
		cu.IsDefault = true
		cu.Description = "A refusal the caller can act on (400, 409, 415) with its code, or a failure (500)."
	})
	return r.AddOperation(oc)
}

func described(text string) openapi.ContentOption {
	return func(cu *openapi.ContentUnit) { cu.Description = text }
}

// describeRule sets who may call an operation: its security, the
// permission it needs as x-veil-permission, and the same in words.
func describeRule(oc openapi.OperationContext, op *openapi31.Operation, rule routeRule) {
	if rule.public {
		return
	}
	if !rule.consoleOnly {
		oc.AddSecurity(apiTokenScheme)
	}
	oc.AddSecurity(sessionScheme)

	var notes []string
	if rule.perm != "" {
		op.WithMapOfAnythingItem("x-veil-permission", string(rule.perm))
		notes = append(notes, fmt.Sprintf("Requires the %s permission.", rule.perm))
	} else {
		notes = append(notes, "Open to anyone signed in.")
	}
	if rule.consoleOnly {
		op.WithMapOfAnythingItem("x-veil-console-only", true)
		notes = append(notes, "Console sessions only: API tokens are refused.")
	}
	if rule.panelOnly {
		op.WithMapOfAnythingItem("x-veil-panel-only", true)
		notes = append(notes, "Refused to workspace admins and their tokens.")
	}
	op.WithDescription(strings.Join(notes, " "))
}

// pathParams lists the path values of a ServeMux path, refusing the
// wildcards OpenAPI paths cannot express.
func pathParams(path string) ([]string, error) {
	var names []string
	for seg := range strings.SplitSeq(path, "/") {
		name, ok := strings.CutPrefix(seg, "{")
		if !ok {
			continue
		}
		name = strings.TrimSuffix(name, "}")
		if name == "$" || strings.HasSuffix(name, "...") {
			return nil, fmt.Errorf("path wildcard %q has no OpenAPI form", seg)
		}
		names = append(names, name)
	}
	return names, nil
}

// operationID names an operation by its method and path, so it stays put
// while the path does: GET /api/users/{id}/devices is get_users_id_devices.
func operationID(method, path string) string {
	id := strings.ToLower(method)
	for seg := range strings.SplitSeq(strings.TrimPrefix(path, "/api/"), "/") {
		seg = strings.Trim(seg, "{}")
		id += "_" + strings.NewReplacer("-", "_", ".", "_").Replace(seg)
	}
	return id
}

// pathArea is the tag of an operation: the first segment after /api.
func pathArea(path string) string {
	area, _, _ := strings.Cut(strings.TrimPrefix(path, "/api/"), "/")
	return area
}
