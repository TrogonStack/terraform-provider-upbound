package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	framework "github.com/hashicorp/terraform-plugin-framework/provider"
	providerschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type resourceProtocolProvider struct {
	framework.Provider
	client *upbound.Client
}

func (p resourceProtocolProvider) Schema(_ context.Context, _ framework.SchemaRequest, response *framework.SchemaResponse) {
	response.Schema = providerschema.Schema{}
}

func (p resourceProtocolProvider) Configure(_ context.Context, _ framework.ConfigureRequest, response *framework.ConfigureResponse) {
	response.ResourceData = p.client
}

type resourceProtocol struct {
	server  tfprotov6.ProviderServer
	schemas *tfprotov6.GetProviderSchemaResponse
}

func newResourceProtocol(t *testing.T, endpoint string) resourceProtocol {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"fixture-access-id"}`))
	signature := base64.RawURLEncoding.EncodeToString([]byte("fixture-signature"))
	client, err := upbound.NewClient(upbound.Config{Token: header + "." + payload + "." + signature, Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	server, err := providerserver.NewProtocol6WithError(resourceProtocolProvider{Provider: New("test")(), client: client})()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, schemas.Diagnostics)
	configuration, err := tfprotov6.NewDynamicValue(schemas.Provider.ValueType(), tftypes.NewValue(schemas.Provider.ValueType(), map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{Config: &configuration})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, configured.Diagnostics)
	return resourceProtocol{server: server, schemas: schemas}
}

func requireProtocolDiagnostics(t *testing.T, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("Terraform diagnostic: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}
}

func (p resourceProtocol) value(t *testing.T, name string, values map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	resourceSchema := p.schemas.ResourceSchemas[name]
	if resourceSchema == nil {
		t.Fatalf("missing protocol schema for %s", name)
	}
	valueType := resourceSchema.ValueType().(tftypes.Object)
	var raw any
	if values != nil {
		attributes := make(map[string]tftypes.Value, len(valueType.AttributeTypes))
		for key, attributeType := range valueType.AttributeTypes {
			attributes[key] = tftypes.NewValue(attributeType, values[key])
		}
		raw = attributes
	}
	value, err := tfprotov6.NewDynamicValue(valueType, tftypes.NewValue(valueType, raw))
	if err != nil {
		t.Fatal(err)
	}
	return &value
}

func (p resourceProtocol) decoded(t *testing.T, name string, value *tfprotov6.DynamicValue) tftypes.Value {
	t.Helper()
	if value == nil {
		t.Fatal("protocol returned no state")
	}
	decoded, err := value.Unmarshal(p.schemas.ResourceSchemas[name].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func (p resourceProtocol) apply(t *testing.T, name string, prior, configuration, proposed *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
	t.Helper()
	plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
		TypeName: name, PriorState: prior, Config: configuration, ProposedNewState: proposed,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, plan.Diagnostics)
	applied, err := p.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: name, PriorState: prior, Config: configuration, PlannedState: plan.PlannedState, PlannedPrivate: plan.PlannedPrivate,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, applied.Diagnostics)
	return applied.NewState
}

func (p resourceProtocol) read(t *testing.T, name string, current *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
	t.Helper()
	read, err := p.server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{TypeName: name, CurrentState: current})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, read.Diagnostics)
	return read.NewState
}

func (p resourceProtocol) requireEqualState(t *testing.T, name string, expected, actual *tfprotov6.DynamicValue) {
	t.Helper()
	if !p.decoded(t, name, expected).Equal(p.decoded(t, name, actual)) {
		t.Fatal("resource state changed despite unchanged remote object")
	}
}

type managementFixture struct {
	mutex           sync.Mutex
	repository      map[string]any
	repositoryName  string
	team            map[string]any
	robot           map[string]any
	memberships     map[string]bool
	permissions     map[string]string
	writes          int
	denyRead        bool
	denyAfterCreate bool
}

func newManagementFixture() *managementFixture {
	return &managementFixture{repositoryName: "widgets", memberships: map[string]bool{"unrelated-team": true}, permissions: map[string]string{"other-package": "read"}}
}

func (f *managementFixture) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	response.Header().Set("Content-Type", "application/json")
	if request.URL.Path == "/v1/login" {
		http.SetCookie(response, &http.Cookie{Name: "SID", Value: "fixture-session", Path: "/", HttpOnly: true})
		f.write(response, map[string]any{})
		return
	}
	if _, err := request.Cookie("SID"); err != nil {
		response.WriteHeader(http.StatusUnauthorized)
		return
	}
	if f.denyRead && request.Method == http.MethodGet {
		response.WriteHeader(http.StatusForbidden)
		f.write(response, map[string]any{"error": "fixture-private-body"})
		return
	}
	if request.Method != http.MethodGet {
		f.writes++
	}
	var body map[string]any
	if request.Method == http.MethodPost || request.Method == http.MethodPut {
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			response.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	switch request.URL.Path {
	case "/v1/organizations":
		f.write(response, []map[string]any{{"id": 7, "name": "test-org"}})
	case "/v1/organizations/7/robots":
		robots := []map[string]any{}
		if f.robot != nil {
			robots = append(robots, map[string]any{"id": "robot-one", "name": f.robot["name"], "description": f.robot["description"], "teamIDs": []string{}})
		}
		f.write(response, robots)
	case "/v1/repositories/test-org/" + f.repositoryName:
		switch request.Method {
		case http.MethodGet:
			if f.repository == nil {
				response.WriteHeader(http.StatusNotFound)
				return
			}
			f.write(response, f.repository)
		case http.MethodPut:
			policy := "draft"
			if body["publish"] == true {
				policy = "publish"
			}
			f.repository = map[string]any{"repositoryId": 12, "accountId": 7, "name": f.repositoryName, "public": body["public"], "publishPolicy": policy}
			response.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			if f.repository == nil {
				response.WriteHeader(http.StatusNotFound)
				return
			}
			f.repository = nil
			response.WriteHeader(http.StatusNoContent)
		}
	case "/v1/teams":
		f.team = map[string]any{"id": "team-one", "name": body["name"], "organizationId": 7}
		if f.denyAfterCreate {
			f.denyRead = true
		}
		f.write(response, f.team)
	case "/v1/teams/team-one":
		if f.team == nil {
			response.WriteHeader(http.StatusNotFound)
			return
		}
		if request.Method == http.MethodDelete {
			f.team = nil
			response.WriteHeader(http.StatusNoContent)
			return
		}
		f.write(response, f.team)
	case "/v2/robots":
		data, _ := body["data"].(map[string]any)
		attributes, _ := data["attributes"].(map[string]any)
		f.robot = map[string]any{"name": attributes["name"], "description": attributes["description"]}
		if f.denyAfterCreate {
			f.denyRead = true
		}
		f.write(response, f.robotResponse())
	case "/v2/robots/robot-one":
		if f.robot == nil {
			response.WriteHeader(http.StatusNotFound)
			return
		}
		if request.Method == http.MethodDelete {
			f.robot = nil
			response.WriteHeader(http.StatusNoContent)
			return
		}
		f.write(response, f.robotResponse())
	case "/v2/robots/robot-one/relationships/teams":
		switch request.Method {
		case http.MethodPost:
			f.memberships["team-one"] = true
		case http.MethodDelete:
			delete(f.memberships, "team-one")
		}
		response.WriteHeader(http.StatusNoContent)
	case "/v1/repoPermissions/test-org/teams/team-one":
		permissions := []map[string]any{}
		for repository, role := range f.permissions {
			permissions = append(permissions, map[string]any{"teamId": "team-one", "repositoryName": repository, "privilege": role})
		}
		f.write(response, map[string]any{"permissions": permissions, "size": 100, "page": 0, "count": len(permissions)})
	case "/v1/repoPermissions/test-org/teams/team-one/widgets":
		switch request.Method {
		case http.MethodPut:
			f.permissions["widgets"], _ = body["permission"].(string)
		case http.MethodDelete:
			delete(f.permissions, "widgets")
		}
		response.WriteHeader(http.StatusNoContent)
	default:
		response.WriteHeader(http.StatusNotFound)
	}
}

func (f *managementFixture) write(response http.ResponseWriter, value any) {
	_ = json.NewEncoder(response).Encode(value)
}

func (f *managementFixture) robotResponse() map[string]any {
	teams := []map[string]any{}
	for id := range f.memberships {
		teams = append(teams, map[string]any{"type": "teams", "id": id})
	}
	return map[string]any{"data": map[string]any{"type": "robots", "id": "robot-one", "attributes": f.robot,
		"relationships": map[string]any{"teams": map[string]any{"data": teams}}}}
}

func managementResourceCases() []struct {
	name     string
	id       string
	importID string
	config   map[string]any
} {
	return []struct {
		name     string
		id       string
		importID string
		config   map[string]any
	}{
		{"upbound_repository", "test-org/widgets", "test-org/widgets", map[string]any{"organization": "test-org", "name": "widgets", "public": true, "publish": true}},
		{"upbound_team", "team-one", "test-org/team-one", map[string]any{"organization": "test-org", "name": "publishers"}},
		{"upbound_robot", "robot-one", "test-org/robot-one", map[string]any{"organization": "test-org", "name": "publisher", "description": "automation"}},
		{"upbound_robot_team_membership", "robot-one/team-one", "robot-one/team-one", map[string]any{"robot_id": "robot-one", "team_id": "team-one"}},
		{"upbound_repository_permission", "test-org/team-one/widgets", "test-org/team-one/widgets", map[string]any{"organization": "test-org", "repository": "widgets", "team_id": "team-one", "role": "write"}},
	}
}

func TestManagementResourceProtocolLifecycle(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newManagementFixture()
			if testCase.name == "upbound_robot_team_membership" {
				fixture.robot = map[string]any{"name": "existing", "description": "automation"}
			}
			endpoint := httptest.NewServer(fixture)
			defer endpoint.Close()
			protocol := newResourceProtocol(t, endpoint.URL)
			configuration := protocol.value(t, testCase.name, testCase.config)
			proposed := make(map[string]any, len(testCase.config)+1)
			for key, value := range testCase.config {
				proposed[key] = value
			}
			proposed["id"] = tftypes.UnknownValue
			absent := protocol.value(t, testCase.name, nil)
			created := protocol.apply(t, testCase.name, absent, configuration, protocol.value(t, testCase.name, proposed))
			var state map[string]tftypes.Value
			if err := protocol.decoded(t, testCase.name, created).As(&state); err != nil {
				t.Fatal(err)
			}
			var id string
			if err := state["id"].As(&id); err != nil || id != testCase.id {
				t.Fatalf("unexpected created identifier: %v", err)
			}
			refreshed := protocol.read(t, testCase.name, created)
			protocol.requireEqualState(t, testCase.name, created, refreshed)
			imported, err := protocol.server.ImportResourceState(t.Context(), &tfprotov6.ImportResourceStateRequest{TypeName: testCase.name, ID: testCase.importID})
			if err != nil {
				t.Fatal(err)
			}
			requireProtocolDiagnostics(t, imported.Diagnostics)
			if len(imported.ImportedResources) != 1 {
				t.Fatal("expected one imported resource")
			}
			importedState := protocol.read(t, testCase.name, imported.ImportedResources[0].State)
			protocol.requireEqualState(t, testCase.name, created, importedState)
			unchanged, err := protocol.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
				TypeName: testCase.name, PriorState: refreshed, Config: configuration, ProposedNewState: refreshed,
			})
			if err != nil {
				t.Fatal(err)
			}
			requireProtocolDiagnostics(t, unchanged.Diagnostics)
			protocol.requireEqualState(t, testCase.name, refreshed, unchanged.PlannedState)
			if len(unchanged.RequiresReplace) != 0 {
				t.Fatal("unchanged plan unexpectedly requires replacement")
			}
			deleted := protocol.apply(t, testCase.name, refreshed, absent, absent)
			if !protocol.decoded(t, testCase.name, deleted).IsNull() {
				t.Fatal("destroy did not remove resource state")
			}
			protocol.apply(t, testCase.name, refreshed, absent, absent)
			fixture.mutex.Lock()
			defer fixture.mutex.Unlock()
			if fixture.writes == 0 || !fixture.memberships["unrelated-team"] || fixture.permissions["other-package"] != "read" {
				t.Fatal("resource did not reconcile through the API or changed unrelated access")
			}
		})
	}
}

func TestManagementResourceProtocolReadFailurePreservesState(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newManagementFixture()
			fixture.denyRead = true
			endpoint := httptest.NewServer(fixture)
			defer endpoint.Close()
			protocol := newResourceProtocol(t, endpoint.URL)
			values := make(map[string]any, len(testCase.config)+1)
			for key, value := range testCase.config {
				values[key] = value
			}
			values["id"] = testCase.id
			current := protocol.value(t, testCase.name, values)
			read, err := protocol.server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{TypeName: testCase.name, CurrentState: current})
			if err != nil {
				t.Fatal(err)
			}
			if len(read.Diagnostics) == 0 {
				t.Fatal("denied read did not report a diagnostic")
			}
			var diagnostics strings.Builder
			for _, diagnostic := range read.Diagnostics {
				fmt.Fprintf(&diagnostics, "%s %s", diagnostic.Summary, diagnostic.Detail)
			}
			if !strings.Contains(diagnostics.String(), "403") {
				t.Fatal("read failure did not retain the safe HTTP status")
			}
			if strings.Contains(diagnostics.String(), "fixture-private-body") {
				t.Fatal("private response body leaked through Terraform diagnostics")
			}
			protocol.requireEqualState(t, testCase.name, current, read.NewState)
		})
	}
}
