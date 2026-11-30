package provider

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestManagementResourceProtocolCreateReadbackFailureRetainsIdentity(t *testing.T) {
	for _, testCase := range managementResourceCases() {
		if testCase.name != "upbound_team" && testCase.name != "upbound_robot" {
			continue
		}
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newManagementFixture()
			fixture.denyAfterCreate = true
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
			if !strings.Contains(details.String(), "403") || strings.Contains(details.String(), "fixture-private-body") {
				t.Fatal("readback failure did not preserve a safe diagnostic")
			}
			state := protocol.decoded(t, testCase.name, applied.NewState)
			if state.IsNull() {
				t.Fatal("created object identity was discarded after readback failed")
			}
			var values map[string]tftypes.Value
			if err := state.As(&values); err != nil {
				t.Fatal(err)
			}
			var id string
			if values["id"].IsNull() || values["id"].As(&id) != nil || id != testCase.id {
				t.Fatal("created object identity was discarded after readback failed")
			}
			fixture.mutex.Lock()
			defer fixture.mutex.Unlock()
			if fixture.writes != 1 {
				t.Fatal("create was retried despite a successful POST")
			}
		})
	}
}
