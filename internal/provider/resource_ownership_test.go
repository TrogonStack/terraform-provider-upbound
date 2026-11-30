package provider

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestManagementResourceProtocolCreateRequiresImportForExistingObjects(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		if testCase.name != "upbound_repository" && testCase.name != "upbound_repository_permission" && testCase.name != "upbound_robot_team_membership" {
			continue
		}
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newManagementFixture()
			fixture.repository = map[string]any{"repositoryId": 12, "accountId": 7, "name": "widgets", "public": true, "publishPolicy": "draft"}
			fixture.robot = map[string]any{"name": "existing", "description": "existing"}
			fixture.memberships["team-one"] = true
			fixture.permissions["widgets"] = "read"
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
			var details strings.Builder
			for _, diagnostic := range applied.Diagnostics {
				details.WriteString(diagnostic.Detail)
			}
			if !strings.Contains(strings.ToLower(details.String()), "import") {
				t.Fatal("existing object was not rejected with an import diagnostic")
			}
			fixture.mutex.Lock()
			defer fixture.mutex.Unlock()
			if fixture.writes != 0 || fixture.repository["publishPolicy"] != "draft" || fixture.permissions["widgets"] != "read" {
				t.Fatal("create changed an object that Terraform does not own")
			}
		})
	}
}
