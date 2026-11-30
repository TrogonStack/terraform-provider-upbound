package provider

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func configuredResourceProtocol(t *testing.T, endpoint string) resourceProtocol {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, schemas.Diagnostics)
	valueType := schemas.Provider.ValueType().(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, attributeType := range valueType.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	values["token"] = tftypes.NewValue(tftypes.String, configurationToken())
	values["endpoint"] = tftypes.NewValue(tftypes.String, endpoint)
	config, err := tfprotov6.NewDynamicValue(valueType, tftypes.NewValue(valueType, values))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{Config: &config})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, configured.Diagnostics)
	return resourceProtocol{server: server, schemas: schemas}
}

func TestPermissionReadPreservesStateAfterLaterPageNotFound(t *testing.T) {
	fixture := newManagementFixture()
	var pages atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodGet && request.URL.Path == "/v1/repoPermissions/test-org/teams/team-one" {
			pages.Add(1)
			if request.URL.Query().Get("page") == "0" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"permissions": []map[string]any{{"teamId": "team-one", "repositoryName": "unrelated", "privilege": "read"}},
					"page":        0, "size": 1, "count": 2,
				})
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fixture.ServeHTTP(w, request)
	}))
	defer server.Close()
	protocol := newResourceProtocol(t, server.URL)
	current := protocol.value(t, "upbound_repository_permission", map[string]any{
		"id": "test-org/team-one/widgets", "organization": "test-org", "repository": "widgets", "team_id": "team-one", "role": "write",
	})
	read, err := protocol.server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{TypeName: "upbound_repository_permission", CurrentState: current})
	if err != nil {
		t.Fatal(err)
	}
	failed, _ := temporaryDiagnosticStatus(read.Diagnostics)
	if !failed {
		t.Fatal("failed permission pagination was incorrectly treated as a missing resource")
	}
	if pages.Load() != 2 {
		t.Fatal("test did not reach the failing later permission page")
	}
	protocol.requireEqualState(t, "upbound_repository_permission", current, read.NewState)
}

type ambiguousWriteFixture struct {
	management *managementFixture
	status     int
	writes     atomic.Int32
}

func (fixture *ambiguousWriteFixture) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	recorder := httptest.NewRecorder()
	fixture.management.ServeHTTP(recorder, request)
	if request.Method == http.MethodPut && fixture.writes.Add(1) == 1 {
		w.WriteHeader(fixture.status)
		return
	}
	for name, values := range recorder.Header() {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(recorder.Code)
	_, _ = bytes.NewReader(recorder.Body.Bytes()).WriteTo(w)
}

func TestConfiguredResourceCreateDoesNotReplayAmbiguousPUT(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		if testCase.name != "upbound_repository" && testCase.name != "upbound_repository_permission" {
			continue
		}
		for _, status := range []int{http.StatusInternalServerError, http.StatusUnauthorized} {
			t.Run(testCase.name+"/"+http.StatusText(status), func(t *testing.T) {
				fixture := &ambiguousWriteFixture{management: newManagementFixture(), status: status}
				server := httptest.NewServer(fixture)
				defer server.Close()
				protocol := configuredResourceProtocol(t, server.URL)
				configuration := protocol.value(t, testCase.name, testCase.config)
				proposed := make(map[string]any, len(testCase.config)+1)
				for name, value := range testCase.config {
					proposed[name] = value
				}
				proposed["id"] = tftypes.UnknownValue
				absent := protocol.value(t, testCase.name, nil)
				planned, err := protocol.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
					TypeName: testCase.name, PriorState: absent, Config: configuration, ProposedNewState: protocol.value(t, testCase.name, proposed),
				})
				if err != nil {
					t.Fatal(err)
				}
				requireProtocolDiagnostics(t, planned.Diagnostics)
				applied, err := protocol.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{
					TypeName: testCase.name, PriorState: absent, Config: configuration, PlannedState: planned.PlannedState,
				})
				if err != nil {
					t.Fatal(err)
				}
				if fixture.writes.Load() != 1 {
					t.Fatal("configured provider replayed an ambiguous create PUT")
				}
				if failed, _ := temporaryDiagnosticStatus(applied.Diagnostics); !failed {
					t.Fatal("ambiguous create did not return its original failure")
				}
			})
		}
	}
}

func TestConfiguredResourceUpdateRetainsRetryAndSessionRefresh(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		if testCase.name != "upbound_repository" && testCase.name != "upbound_repository_permission" {
			continue
		}
		for _, status := range []int{http.StatusInternalServerError, http.StatusUnauthorized} {
			t.Run(testCase.name+"/"+http.StatusText(status), func(t *testing.T) {
				management := newManagementFixture()
				management.repository = map[string]any{"repositoryId": 12, "accountId": 7, "name": "widgets", "public": true, "publishPolicy": "publish"}
				management.permissions["widgets"] = "write"
				fixture := &ambiguousWriteFixture{management: management, status: status}
				server := httptest.NewServer(fixture)
				defer server.Close()
				protocol := configuredResourceProtocol(t, server.URL)
				priorValues := make(map[string]any, len(testCase.config)+1)
				configuration := make(map[string]any, len(testCase.config))
				proposed := make(map[string]any, len(testCase.config)+1)
				for name, value := range testCase.config {
					priorValues[name], configuration[name], proposed[name] = value, value, value
				}
				priorValues["id"], proposed["id"] = testCase.id, testCase.id
				if testCase.name == "upbound_repository" {
					configuration["publish"], proposed["publish"] = false, false
				} else {
					configuration["role"], proposed["role"] = "read", "read"
				}
				state := protocol.apply(t, testCase.name, protocol.value(t, testCase.name, priorValues), protocol.value(t, testCase.name, configuration), protocol.value(t, testCase.name, proposed))
				if fixture.writes.Load() != 2 {
					t.Fatal("configured update did not preserve its bounded retry or session refresh")
				}
				protocol.requireEqualState(t, testCase.name, state, protocol.read(t, testCase.name, state))
			})
		}
	}
}
