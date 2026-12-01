package provider

import (
	"fmt"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestCLIOrganizationManagementLifecycle(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run CLI organization lifecycle acceptance tests")
	}
	configureAcceptanceCLI(t)
	t.Setenv("UPBOUND_TOKEN", configurationToken())
	t.Setenv("UPBOUND_ENDPOINT", "")
	factories := map[string]func() (tfprotov6.ProviderServer, error){"upbound": providerserver.NewProtocol6WithError(New("test")())}
	unchanged := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
	t.Run("organization", func(t *testing.T) {
		fixture := &organizationFixture{}
		server := httptest.NewServer(fixture)
		defer server.Close()
		name := "upbound_organization"
		address := name + ".test"
		configuration := acceptanceConfig(t, server.URL, name, map[string]any{"name": "widgets", "display_name": "Widgets"})
		changed := acceptanceConfig(t, server.URL, name, map[string]any{"name": "widgets", "display_name": "Widget Tools"})
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: factories,
			CheckDestroy: func(_ *terraform.State) error {
				fixture.mu.Lock()
				defer fixture.mu.Unlock()
				if fixture.organization != nil {
					return fmt.Errorf("organization remained after CLI destroy")
				}
				if fixture.writes != 3 {
					return fmt.Errorf("organization CLI lifecycle made unexpected changes")
				}
				return nil
			},
			Steps: []resource.TestStep{
				{Config: configuration, Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(address, "id", "7"), resource.TestCheckResourceAttr(address, "display_name", "Widgets"))},
				{ResourceName: address, ImportState: true, ImportStateVerify: true, ImportStateId: "7"},
				{Config: configuration, ConfigPlanChecks: unchanged},
				{Config: changed, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}, Check: resource.TestCheckResourceAttr(address, "display_name", "Widget Tools")},
				{Config: changed, ConfigPlanChecks: unchanged},
			},
		})
	})
	for _, team := range []bool{false, true} {
		t.Run(humanName(team), func(t *testing.T) {
			fixture := newHumanFixture()
			fixture.organization[43] = "owner"
			if team {
				delete(fixture.team, 42)
			}
			server := httptest.NewServer(fixture)
			defer server.Close()
			name := humanName(team)
			address := name + ".test"
			initialRole, changedRole := "owner", "member"
			if team {
				initialRole, changedRole = "member", "owner"
			}
			configuration := acceptanceConfig(t, server.URL, name, humanConfig(team, initialRole))
			changed := acceptanceConfig(t, server.URL, name, humanConfig(team, changedRole))
			first := resource.TestStep{Config: configuration, Check: resource.TestCheckResourceAttr(address, "role", initialRole)}
			if !team {
				first = resource.TestStep{Config: configuration, ResourceName: address, ImportState: true, ImportStateId: humanImportID(team), ImportStatePersist: true}
			}
			steps := []resource.TestStep{first}
			if team {
				steps = append(steps, resource.TestStep{ResourceName: address, ImportState: true, ImportStateVerify: true, ImportStateId: humanImportID(team)})
			}
			steps = append(steps,
				resource.TestStep{Config: configuration, ConfigPlanChecks: unchanged, Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(address, "id", humanImportID(team)), resource.TestCheckResourceAttr(address, "user_id", "42"), resource.TestCheckResourceAttr(address, "role", initialRole))},
				resource.TestStep{Config: changed, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}, Check: resource.TestCheckResourceAttr(address, "role", changedRole)},
				resource.TestStep{Config: changed, ConfigPlanChecks: unchanged},
			)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				CheckDestroy: func(_ *terraform.State) error {
					fixture.mu.Lock()
					defer fixture.mu.Unlock()
					if fixture.organization[43] != "owner" || fixture.team[43] != "owner" {
						return fmt.Errorf("CLI destroy changed an unrelated owner")
					}
					members := fixture.organization
					expectedWrites := 2
					if team {
						members = fixture.team
						expectedWrites = 3
						if fixture.organization[42] != "owner" {
							return fmt.Errorf("team lifecycle changed organization membership")
						}
					}
					if _, ok := members[42]; ok {
						return fmt.Errorf("managed membership remained after CLI destroy")
					}
					if fixture.writes != expectedWrites {
						return fmt.Errorf("membership CLI lifecycle made unexpected changes")
					}
					return nil
				},
				Steps: steps,
			})
		})
	}
}
