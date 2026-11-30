package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type temporaryManagementScope struct {
	organization string
	prefix       string
	teamID       string
	robotID      string
}

type temporaryManagementResource struct {
	kind   string
	config map[string]any
	state  *tfprotov6.DynamicValue
	id     string
}

func temporaryStateValues(protocol resourceProtocol, kind string, state *tfprotov6.DynamicValue) (map[string]tftypes.Value, error) {
	if state == nil {
		return nil, errors.New("resource state is absent")
	}
	decoded, err := state.Unmarshal(protocol.schemas.ResourceSchemas[kind].ValueType())
	if err != nil || decoded.IsNull() || !decoded.IsKnown() {
		return nil, errors.New("resource state is not a known object")
	}
	var values map[string]tftypes.Value
	if err := decoded.As(&values); err != nil {
		return nil, errors.New("resource state cannot be decoded")
	}
	return values, nil
}

func temporaryString(values map[string]tftypes.Value, key string) string {
	value, found := values[key]
	if !found || !value.IsKnown() || value.IsNull() {
		return ""
	}
	var result string
	if value.As(&result) != nil {
		return ""
	}
	return result
}

func (scope temporaryManagementScope) owns(kind string, values map[string]tftypes.Value) bool {
	const prefix = "tf-upbound-acceptance-"
	if scope.organization == "" || !strings.HasPrefix(scope.prefix, prefix) {
		return false
	}
	identifier, err := hex.DecodeString(strings.TrimPrefix(scope.prefix, prefix))
	if err != nil || len(identifier) != 8 {
		return false
	}
	switch kind {
	case "upbound_repository":
		return temporaryString(values, "organization") == scope.organization &&
			temporaryString(values, "name") == scope.prefix &&
			temporaryString(values, "id") == scope.organization+"/"+scope.prefix
	case "upbound_team":
		return scope.teamID != "" && temporaryString(values, "organization") == scope.organization &&
			temporaryString(values, "name") == scope.prefix+"-team" && temporaryString(values, "id") == scope.teamID
	case "upbound_robot":
		return scope.robotID != "" && temporaryString(values, "organization") == scope.organization &&
			temporaryString(values, "name") == scope.prefix+"-robot" && temporaryString(values, "id") == scope.robotID
	case "upbound_robot_team_membership":
		return scope.robotID != "" && scope.teamID != "" && temporaryString(values, "robot_id") == scope.robotID &&
			temporaryString(values, "team_id") == scope.teamID && temporaryString(values, "id") == scope.robotID+"/"+scope.teamID
	case "upbound_repository_permission":
		return scope.teamID != "" && temporaryString(values, "organization") == scope.organization &&
			temporaryString(values, "repository") == scope.prefix && temporaryString(values, "team_id") == scope.teamID &&
			temporaryString(values, "id") == scope.organization+"/"+scope.teamID+"/"+scope.prefix
	default:
		return false
	}
}

var temporaryHTTPStatus = regexp.MustCompile(`\bHTTP ([45][0-9]{2})\b`)

func temporaryDiagnosticStatus(diagnostics []*tfprotov6.Diagnostic) (bool, string) {
	failed := false
	statuses := map[string]bool{}
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity != tfprotov6.DiagnosticSeverityError {
			continue
		}
		failed = true
		for _, match := range temporaryHTTPStatus.FindAllStringSubmatch(diagnostic.Detail, -1) {
			statuses[match[1]] = true
		}
	}
	values := make([]string, 0, len(statuses))
	for status := range statuses {
		values = append(values, status)
	}
	sort.Strings(values)
	if len(values) == 0 {
		return failed, "unclassified"
	}
	return failed, strings.Join(values, ",")
}

func requireTemporaryDiagnostics(t *testing.T, stage string, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	if failed, status := temporaryDiagnosticStatus(diagnostics); failed {
		t.Fatalf("live %s returned an error diagnostic (HTTP %s)", stage, status)
	}
}

func newTemporaryManagementProtocol(t *testing.T) resourceProtocol {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(New("live")())()
	if err != nil {
		t.Fatal("unable to initialize the live provider protocol")
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal("unable to read the live provider schema")
	}
	requireTemporaryDiagnostics(t, "schema", schemas.Diagnostics)
	configurationType := schemas.Provider.ValueType().(tftypes.Object)
	attributes := make(map[string]tftypes.Value, len(configurationType.AttributeTypes))
	for name, attributeType := range configurationType.AttributeTypes {
		attributes[name] = tftypes.NewValue(attributeType, nil)
	}
	attributes["endpoint"] = tftypes.NewValue(tftypes.String, upbound.DefaultEndpoint)
	configuration, err := tfprotov6.NewDynamicValue(configurationType, tftypes.NewValue(configurationType, attributes))
	if err != nil {
		t.Fatal("unable to encode live provider configuration")
	}
	configured, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{Config: &configuration})
	if err != nil {
		t.Fatal("unable to configure live provider protocol")
	}
	requireTemporaryDiagnostics(t, "configure", configured.Diagnostics)
	return resourceProtocol{server: server, schemas: schemas}
}

func rememberTemporaryState(protocol resourceProtocol, scope *temporaryManagementScope, entry *temporaryManagementResource, state *tfprotov6.DynamicValue) {
	values, err := temporaryStateValues(protocol, entry.kind, state)
	if err != nil || temporaryString(values, "id") == "" {
		return
	}
	entry.state = state
	entry.id = temporaryString(values, "id")
	if entry.kind == "upbound_team" && temporaryString(values, "organization") == scope.organization && temporaryString(values, "name") == scope.prefix+"-team" {
		scope.teamID = entry.id
	}
	if entry.kind == "upbound_robot" && temporaryString(values, "organization") == scope.organization && temporaryString(values, "name") == scope.prefix+"-robot" {
		scope.robotID = entry.id
	}
}

func applyTemporaryResource(ctx context.Context, t *testing.T, protocol resourceProtocol, scope *temporaryManagementScope, entry *temporaryManagementResource, configuration map[string]any) {
	t.Helper()
	prior := entry.state
	if prior == nil {
		prior = protocol.value(t, entry.kind, nil)
	}
	proposed := make(map[string]any, len(configuration)+1)
	for key, value := range configuration {
		proposed[key] = value
	}
	proposed["id"] = tftypes.UnknownValue
	if entry.id != "" {
		proposed["id"] = entry.id
	}
	config := protocol.value(t, entry.kind, configuration)
	plan, err := protocol.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: entry.kind, PriorState: prior, Config: config, ProposedNewState: protocol.value(t, entry.kind, proposed),
	})
	if err != nil {
		t.Fatal("live resource planning failed")
	}
	requireTemporaryDiagnostics(t, "plan "+entry.kind, plan.Diagnostics)
	applied, err := protocol.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: entry.kind, PriorState: prior, Config: config, PlannedState: plan.PlannedState, PlannedPrivate: plan.PlannedPrivate,
	})
	if applied != nil {
		rememberTemporaryState(protocol, scope, entry, applied.NewState)
	}
	if err != nil {
		t.Fatal("live resource apply failed before a complete response")
	}
	requireTemporaryDiagnostics(t, "apply "+entry.kind, applied.Diagnostics)
	values, err := temporaryStateValues(protocol, entry.kind, entry.state)
	if err != nil || !scope.owns(entry.kind, values) {
		t.Fatal("live apply did not return a verifiable current-run identity")
	}
	entry.config = configuration
	t.Logf("live temporary object %s id=%q", entry.kind, entry.id)
}

func verifyTemporaryImportAndPlan(ctx context.Context, t *testing.T, protocol resourceProtocol, scope temporaryManagementScope, entry *temporaryManagementResource) {
	t.Helper()
	importID := entry.id
	if entry.kind == "upbound_team" || entry.kind == "upbound_robot" {
		importID = scope.organization + "/" + entry.id
	}
	imported, err := protocol.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: entry.kind, ID: importID})
	if err != nil {
		t.Fatal("live temporary resource import failed")
	}
	requireTemporaryDiagnostics(t, "import "+entry.kind, imported.Diagnostics)
	if len(imported.ImportedResources) != 1 {
		t.Fatal("live temporary import did not identify one object")
	}
	read, err := protocol.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: entry.kind, CurrentState: imported.ImportedResources[0].State})
	if err != nil {
		t.Fatal("live temporary resource read failed")
	}
	requireTemporaryDiagnostics(t, "read "+entry.kind, read.Diagnostics)
	values, err := temporaryStateValues(protocol, entry.kind, read.NewState)
	if err != nil || !scope.owns(entry.kind, values) {
		t.Fatal("live import/read changed the current-run identity")
	}
	protocol.requireEqualState(t, entry.kind, entry.state, read.NewState)
	plan, err := protocol.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: entry.kind, PriorState: read.NewState, Config: protocol.value(t, entry.kind, entry.config), ProposedNewState: read.NewState,
	})
	if err != nil {
		t.Fatal("live temporary unchanged plan failed")
	}
	requireTemporaryDiagnostics(t, "unchanged plan "+entry.kind, plan.Diagnostics)
	if len(plan.RequiresReplace) != 0 {
		t.Fatal("live unchanged plan unexpectedly requires replacement")
	}
	protocol.requireEqualState(t, entry.kind, read.NewState, plan.PlannedState)
	entry.state = read.NewState
}

func cleanupTemporaryResources(t *testing.T, protocol resourceProtocol, scope *temporaryManagementScope, entries *[]*temporaryManagementResource) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for index := len(*entries) - 1; index >= 0; index-- {
		entry := (*entries)[index]
		if entry.state == nil || entry.id == "" {
			continue
		}
		values, err := temporaryStateValues(protocol, entry.kind, entry.state)
		if err != nil || !scope.owns(entry.kind, values) {
			t.Errorf("refusing cleanup outside verified current-run ownership for %s id=%q", entry.kind, entry.id)
			continue
		}
		absent := protocol.value(t, entry.kind, nil)
		planned, err := protocol.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName: entry.kind, PriorState: entry.state, Config: absent, ProposedNewState: absent,
		})
		if err != nil {
			t.Errorf("cleanup planning failed for %s id=%q", entry.kind, entry.id)
			continue
		}
		if failed, status := temporaryDiagnosticStatus(planned.Diagnostics); failed {
			t.Errorf("cleanup planning rejected for %s id=%q (HTTP %s)", entry.kind, entry.id, status)
			continue
		}
		applied, err := protocol.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
			TypeName: entry.kind, PriorState: entry.state, Config: absent, PlannedState: planned.PlannedState, PlannedPrivate: planned.PlannedPrivate,
		})
		if err != nil {
			t.Errorf("cleanup apply failed for %s id=%q", entry.kind, entry.id)
			continue
		}
		if failed, status := temporaryDiagnosticStatus(applied.Diagnostics); failed {
			t.Errorf("cleanup rejected for %s id=%q (HTTP %s)", entry.kind, entry.id, status)
			continue
		}
		read, err := protocol.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: entry.kind, CurrentState: entry.state})
		if err != nil {
			t.Errorf("cleanup verification failed for %s id=%q", entry.kind, entry.id)
			continue
		}
		if failed, status := temporaryDiagnosticStatus(read.Diagnostics); failed {
			t.Errorf("cleanup read rejected for %s id=%q (HTTP %s)", entry.kind, entry.id, status)
			continue
		}
		if read.NewState == nil {
			t.Errorf("cleanup read returned no state for %s id=%q", entry.kind, entry.id)
			continue
		}
		decoded, err := read.NewState.Unmarshal(protocol.schemas.ResourceSchemas[entry.kind].ValueType())
		if err != nil || !decoded.IsNull() {
			t.Errorf("temporary object remains after cleanup: %s id=%q", entry.kind, entry.id)
			continue
		}
		t.Logf("live temporary object removed %s id=%q", entry.kind, entry.id)
	}
}

func TestLive_TemporaryManagementLifecycle(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" || os.Getenv("UPBOUND_LIVE_MUTATIONS") != "1" {
		t.Skip("set TF_ACC=1 and UPBOUND_LIVE_MUTATIONS=1 to permit disposable live management operations")
	}
	organization := os.Getenv("UPBOUND_LIVE_ORGANIZATION")
	if strings.TrimSpace(organization) == "" || os.Getenv("UPBOUND_TOKEN") == "" {
		t.Skip("set an explicit UPBOUND_LIVE_ORGANIZATION and management UPBOUND_TOKEN for disposable live operations")
	}
	if organization != strings.TrimSpace(organization) {
		t.Fatal("live organization must be explicit without surrounding whitespace")
	}
	if endpoint := os.Getenv("UPBOUND_ENDPOINT"); endpoint != "" && endpoint != upbound.DefaultEndpoint {
		t.Fatal("live mutations require the default Upbound management API endpoint")
	}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal("unable to create an isolated acceptance prefix")
	}
	scope := temporaryManagementScope{organization: organization, prefix: "tf-upbound-acceptance-" + hex.EncodeToString(random[:])}
	t.Logf("live disposable object prefix=%q", scope.prefix)
	protocol := newTemporaryManagementProtocol(t)
	entries := []*temporaryManagementResource{}
	t.Cleanup(func() { cleanupTemporaryResources(t, protocol, &scope, &entries) })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	create := func(kind string, configuration map[string]any) *temporaryManagementResource {
		entry := &temporaryManagementResource{kind: kind}
		entries = append(entries, entry)
		applyTemporaryResource(ctx, t, protocol, &scope, entry, configuration)
		verifyTemporaryImportAndPlan(ctx, t, protocol, scope, entry)
		return entry
	}
	create("upbound_repository", map[string]any{"organization": organization, "name": scope.prefix, "public": true, "publish": false})
	create("upbound_team", map[string]any{"organization": organization, "name": scope.prefix + "-team"})
	create("upbound_robot", map[string]any{"organization": organization, "name": scope.prefix + "-robot", "description": "Disposable provider acceptance account."})
	create("upbound_robot_team_membership", map[string]any{"robot_id": scope.robotID, "team_id": scope.teamID})
	permission := create("upbound_repository_permission", map[string]any{"organization": organization, "repository": scope.prefix, "team_id": scope.teamID, "role": "write"})
	for _, role := range []string{"read", "write"} {
		applyTemporaryResource(ctx, t, protocol, &scope, permission, map[string]any{"organization": organization, "repository": scope.prefix, "team_id": scope.teamID, "role": role})
		verifyTemporaryImportAndPlan(ctx, t, protocol, scope, permission)
	}
}

func TestTemporaryManagementCleanupOwnership(t *testing.T) {
	scope := temporaryManagementScope{organization: "test-org", prefix: "tf-upbound-acceptance-0001020304050607", teamID: "created-team", robotID: "created-robot"}
	cases := []struct {
		kind   string
		values map[string]string
	}{
		{"upbound_repository", map[string]string{"id": "test-org/" + scope.prefix, "organization": "test-org", "name": scope.prefix}},
		{"upbound_team", map[string]string{"id": "created-team", "organization": "test-org", "name": scope.prefix + "-team"}},
		{"upbound_robot", map[string]string{"id": "created-robot", "organization": "test-org", "name": scope.prefix + "-robot"}},
		{"upbound_robot_team_membership", map[string]string{"id": "created-robot/created-team", "robot_id": "created-robot", "team_id": "created-team"}},
		{"upbound_repository_permission", map[string]string{"id": "test-org/created-team/" + scope.prefix, "organization": "test-org", "repository": scope.prefix, "team_id": "created-team"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.kind, func(t *testing.T) {
			values := map[string]tftypes.Value{}
			for key, value := range testCase.values {
				values[key] = tftypes.NewValue(tftypes.String, value)
			}
			if !scope.owns(testCase.kind, values) {
				t.Fatal("cleanup rejected the exact current-run identity")
			}
			for key := range values {
				original := values[key]
				values[key] = tftypes.NewValue(tftypes.String, "unrelated-existing-object")
				if scope.owns(testCase.kind, values) {
					t.Fatal("cleanup accepted an unrelated object or relationship")
				}
				values[key] = original
			}
			invalidScope := scope
			invalidScope.prefix = "existing-publishing-object"
			if invalidScope.owns(testCase.kind, values) {
				t.Fatal("cleanup accepted a prefix outside the generated acceptance namespace")
			}
		})
	}
}
