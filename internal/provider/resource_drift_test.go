package provider

import (
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func createFixtureResource(t *testing.T, name string, configuration map[string]any, fixture *managementFixture) (resourceProtocol, *tfprotov6.DynamicValue) {
	t.Helper()
	if name == "upbound_robot_team_membership" {
		fixture.robot = map[string]any{"name": "existing", "description": "automation"}
	}
	endpoint := httptest.NewServer(fixture)
	t.Cleanup(endpoint.Close)
	protocol := newResourceProtocol(t, endpoint.URL)
	proposed := make(map[string]any, len(configuration)+1)
	for key, value := range configuration {
		proposed[key] = value
	}
	proposed["id"] = tftypes.UnknownValue
	created := protocol.apply(t, name, protocol.value(t, name, nil), protocol.value(t, name, configuration), protocol.value(t, name, proposed))
	return protocol, created
}

func TestManagementResourceProtocolMutableDriftRepair(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		if testCase.name != "upbound_repository" && testCase.name != "upbound_repository_permission" {
			continue
		}
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newManagementFixture()
			protocol, created := createFixtureResource(t, testCase.name, testCase.config, fixture)
			fixture.mutex.Lock()
			if testCase.name == "upbound_repository" {
				fixture.repository["publishPolicy"] = "draft"
			} else {
				fixture.permissions["widgets"] = "read"
			}
			fixture.mutex.Unlock()
			refreshed := protocol.read(t, testCase.name, created)
			if protocol.decoded(t, testCase.name, created).Equal(protocol.decoded(t, testCase.name, refreshed)) {
				t.Fatal("read concealed remote drift")
			}
			proposed := make(map[string]any, len(testCase.config)+1)
			for key, value := range testCase.config {
				proposed[key] = value
			}
			proposed["id"] = testCase.id
			repaired := protocol.apply(t, testCase.name, refreshed, protocol.value(t, testCase.name, testCase.config), protocol.value(t, testCase.name, proposed))
			protocol.requireEqualState(t, testCase.name, created, repaired)
			protocol.requireEqualState(t, testCase.name, created, protocol.read(t, testCase.name, repaired))
		})
	}
}

func TestManagementResourceProtocolMissingRemoteObject(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newManagementFixture()
			protocol, created := createFixtureResource(t, testCase.name, testCase.config, fixture)
			fixture.mutex.Lock()
			switch testCase.name {
			case "upbound_repository":
				fixture.repository = nil
			case "upbound_team":
				fixture.team = nil
			case "upbound_robot":
				fixture.robot = nil
			case "upbound_robot_team_membership":
				delete(fixture.memberships, "team-one")
			case "upbound_repository_permission":
				delete(fixture.permissions, "widgets")
			}
			fixture.mutex.Unlock()
			refreshed := protocol.read(t, testCase.name, created)
			if !protocol.decoded(t, testCase.name, refreshed).IsNull() {
				t.Fatal("confirmed remote deletion did not remove Terraform state")
			}
			proposed := make(map[string]any, len(testCase.config)+1)
			for key, value := range testCase.config {
				proposed[key] = value
			}
			proposed["id"] = tftypes.UnknownValue
			recreated := protocol.apply(t, testCase.name, refreshed, protocol.value(t, testCase.name, testCase.config), protocol.value(t, testCase.name, proposed))
			protocol.requireEqualState(t, testCase.name, created, recreated)
		})
	}
}

func TestManagementResourceProtocolImmutableChangesRequireReplacement(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		for _, attribute := range []string{"organization", "name", "public", "description", "team_id", "robot_id", "repository"} {
			old, configured := testCase.config[attribute]
			if !configured {
				continue
			}
			t.Run(testCase.name+"/"+attribute, func(t *testing.T) {
				fixture := newManagementFixture()
				endpoint := httptest.NewServer(fixture)
				defer endpoint.Close()
				protocol := newResourceProtocol(t, endpoint.URL)
				priorValues := make(map[string]any, len(testCase.config)+1)
				proposedValues := make(map[string]any, len(testCase.config)+1)
				for key, value := range testCase.config {
					priorValues[key], proposedValues[key] = value, value
				}
				priorValues["id"], proposedValues["id"] = testCase.id, testCase.id
				if boolean, ok := old.(bool); ok {
					proposedValues[attribute] = !boolean
				} else {
					proposedValues[attribute] = "changed"
				}
				configuration := make(map[string]any, len(proposedValues))
				for key, value := range proposedValues {
					if key != "id" {
						configuration[key] = value
					}
				}
				plan, err := protocol.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
					TypeName: testCase.name, PriorState: protocol.value(t, testCase.name, priorValues),
					Config: protocol.value(t, testCase.name, configuration), ProposedNewState: protocol.value(t, testCase.name, proposedValues),
				})
				if err != nil {
					t.Fatal(err)
				}
				requireProtocolDiagnostics(t, plan.Diagnostics)
				if len(plan.RequiresReplace) == 0 {
					t.Fatal("immutable API field was planned as an in-place update")
				}
			})
		}
	}
}

func TestManagementResourceProtocolRejectsInvalidConfiguration(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		for attribute := range testCase.config {
			if attribute == "public" || attribute == "publish" || attribute == "description" {
				continue
			}
			t.Run(testCase.name+"/"+attribute, func(t *testing.T) {
				endpoint := httptest.NewServer(newManagementFixture())
				defer endpoint.Close()
				protocol := newResourceProtocol(t, endpoint.URL)
				configuration := make(map[string]any, len(testCase.config))
				for key, value := range testCase.config {
					configuration[key] = value
				}
				configuration[attribute] = ""
				if attribute == "role" {
					configuration[attribute] = "owner"
				}
				validated, err := protocol.server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{
					TypeName: testCase.name, Config: protocol.value(t, testCase.name, configuration),
				})
				if err != nil {
					t.Fatal(err)
				}
				hasError := false
				for _, diagnostic := range validated.Diagnostics {
					if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
						hasError = true
					}
				}
				if !hasError {
					t.Fatal("invalid configuration was accepted before API mutation")
				}
			})
		}
	}
}
