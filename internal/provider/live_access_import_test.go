package provider

import (
	"context"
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

var existingAccessHTTPMethod = regexp.MustCompile(`\b(GET|POST|PUT|PATCH|DELETE|HEAD)\b`)

func existingAccessDiagnostics(t *testing.T, stage string, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	failed, status := temporaryDiagnosticStatus(diagnostics)
	if !failed {
		return
	}
	methods := map[string]bool{}
	reasons := map[string]bool{}
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity != tfprotov6.DiagnosticSeverityError {
			continue
		}
		for _, method := range existingAccessHTTPMethod.FindAllString(diagnostic.Detail, -1) {
			methods[method] = true
		}
		detail := strings.ToLower(diagnostic.Detail)
		for _, reason := range []string{"pagination", "permission", "relationship", "organization", "identity", "response", "policy", "credential", "token"} {
			if strings.Contains(detail, reason) {
				reasons[reason] = true
			}
		}
	}
	methodNames, reasonNames := []string{}, []string{}
	for method := range methods {
		methodNames = append(methodNames, method)
	}
	for reason := range reasons {
		reasonNames = append(reasonNames, reason)
	}
	sort.Strings(methodNames)
	sort.Strings(reasonNames)
	t.Fatalf("live read-only %s failed (HTTP %s; methods=%s; categories=%s)", stage, status, strings.Join(methodNames, ","), strings.Join(reasonNames, ","))
}

func existingAccessProtocol(t *testing.T) resourceProtocol {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(New("live")())()
	if err != nil {
		t.Fatal("unable to initialize the read-only live provider protocol")
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal("unable to read the live provider schema")
	}
	existingAccessDiagnostics(t, "schema", schemas.Diagnostics)
	configurationType := schemas.Provider.ValueType().(tftypes.Object)
	attributes := make(map[string]tftypes.Value, len(configurationType.AttributeTypes))
	for name, attributeType := range configurationType.AttributeTypes {
		attributes[name] = tftypes.NewValue(attributeType, nil)
	}
	attributes["endpoint"] = tftypes.NewValue(tftypes.String, upbound.DefaultEndpoint)
	configuration, err := tfprotov6.NewDynamicValue(configurationType, tftypes.NewValue(configurationType, attributes))
	if err != nil {
		t.Fatal("unable to encode read-only live provider configuration")
	}
	configured, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{Config: &configuration})
	if err != nil {
		t.Fatal("unable to configure the read-only live provider protocol")
	}
	existingAccessDiagnostics(t, "configure", configured.Diagnostics)
	return resourceProtocol{server: server, schemas: schemas}
}

func existingAccessString(t *testing.T, values map[string]tftypes.Value, name string) string {
	t.Helper()
	value, found := values[name]
	if !found || value.IsNull() || !value.IsKnown() {
		t.Fatal("live read-only state omitted an observed string attribute")
	}
	var result string
	if err := value.As(&result); err != nil {
		t.Fatal("live read-only state returned an invalid string attribute")
	}
	return result
}

func TestLive_ExistingPublishingAccessImportRead(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to permit live read-only import verification")
	}
	organization := os.Getenv("UPBOUND_LIVE_ORGANIZATION")
	repository := os.Getenv("UPBOUND_LIVE_REPOSITORY")
	teamID := os.Getenv("UPBOUND_LIVE_TEAM_ID")
	robotID := os.Getenv("UPBOUND_LIVE_ROBOT_ID")
	for _, value := range []string{organization, repository, teamID, robotID, os.Getenv("UPBOUND_TOKEN")} {
		if strings.TrimSpace(value) == "" {
			t.Fatal("TF_ACC=1 requires management UPBOUND_TOKEN and explicit UPBOUND_LIVE_ORGANIZATION/REPOSITORY/TEAM_ID/ROBOT_ID for read-only verification")
		}
	}
	for _, value := range []string{organization, repository, teamID, robotID} {
		if value != strings.TrimSpace(value) {
			t.Fatal("live read-only targets must be explicit without surrounding whitespace")
		}
	}
	if endpoint := os.Getenv("UPBOUND_ENDPOINT"); endpoint != "" && endpoint != upbound.DefaultEndpoint {
		t.Fatal("live read-only verification requires the default Upbound management API endpoint")
	}
	protocol := existingAccessProtocol(t)
	cases := []struct {
		kind     string
		importID string
		expected map[string]string
	}{
		{"upbound_repository", organization + "/" + repository, map[string]string{"id": organization + "/" + repository, "organization": organization, "name": repository}},
		{"upbound_team", organization + "/" + teamID, map[string]string{"id": teamID, "organization": organization}},
		{"upbound_robot", organization + "/" + robotID, map[string]string{"id": robotID, "organization": organization}},
		{"upbound_robot_team_membership", robotID + "/" + teamID, map[string]string{"id": robotID + "/" + teamID, "robot_id": robotID, "team_id": teamID}},
		{"upbound_repository_permission", organization + "/" + teamID + "/" + repository, map[string]string{"id": organization + "/" + teamID + "/" + repository, "organization": organization, "repository": repository, "team_id": teamID}},
	}
	for _, testCase := range cases {
		t.Run(testCase.kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			imported, err := protocol.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: testCase.kind, ID: testCase.importID})
			if err != nil {
				t.Fatal("live read-only import protocol failed")
			}
			existingAccessDiagnostics(t, "import "+testCase.kind, imported.Diagnostics)
			if len(imported.ImportedResources) != 1 {
				t.Fatal("live read-only import did not identify one object")
			}
			read, err := protocol.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: testCase.kind, CurrentState: imported.ImportedResources[0].State})
			if err != nil {
				t.Fatal("live read-only resource protocol failed")
			}
			existingAccessDiagnostics(t, "read "+testCase.kind, read.Diagnostics)
			if read.NewState == nil {
				t.Fatal("live read-only resource returned no state")
			}
			state, err := read.NewState.Unmarshal(protocol.schemas.ResourceSchemas[testCase.kind].ValueType())
			if err != nil || state.IsNull() || !state.IsKnown() {
				t.Fatal("live read-only resource is absent or its state is invalid")
			}
			var values map[string]tftypes.Value
			if err := state.As(&values); err != nil {
				t.Fatal("live read-only resource state could not be decoded")
			}
			for name, expected := range testCase.expected {
				if existingAccessString(t, values, name) != expected {
					t.Fatal("live read-only resource identity differs from the explicit target")
				}
			}
			switch testCase.kind {
			case "upbound_repository":
				for _, name := range []string{"public", "publish"} {
					value, found := values[name]
					var observed bool
					if !found || value.IsNull() || !value.IsKnown() || value.As(&observed) != nil {
						t.Fatal("live repository visibility or publication policy was not observed")
					}
				}
			case "upbound_team", "upbound_robot":
				if strings.TrimSpace(existingAccessString(t, values, "name")) == "" {
					t.Fatal("live account metadata did not include its name")
				}
			case "upbound_repository_permission":
				role := existingAccessString(t, values, "role")
				switch role {
				case "admin", "read", "write", "view":
					t.Logf("live repository permission observed role=%s", role)
				default:
					t.Fatal("live repository permission has an unsupported role")
				}
			}
			t.Logf("live read-only import and state verified for %s", testCase.kind)
		})
	}
}
