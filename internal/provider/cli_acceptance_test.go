package provider

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func configureAcceptanceCLI(t *testing.T) {
	t.Helper()
	t.Setenv("OTEL_TRACES_EXPORTER", "")
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "trogonstack")
	host := "registry.terraform.io"
	if os.Getenv("UPBOUND_TEST_CLI") == "tofu" {
		host = "registry.opentofu.org"
	}
	t.Setenv("TF_ACC_PROVIDER_HOST", host)
	if os.Getenv("TF_ACC_TERRAFORM_PATH") != "" {
		return
	}
	tool := os.Getenv("UPBOUND_TEST_CLI")
	switch tool {
	case "", "terraform":
		tool = "terraform"
	case "tofu":
		tool = "tofu"
	default:
		t.Fatal("UPBOUND_TEST_CLI must select terraform or tofu")
	}
	output, err := exec.CommandContext(t.Context(), "mise", "which", tool).Output()
	if err != nil {
		t.Fatal("the pinned CLI is unavailable; run mise install before acceptance tests")
	}
	t.Setenv("TF_ACC_TERRAFORM_PATH", strings.TrimSpace(string(output)))
}

func acceptanceConfig(t *testing.T, endpoint, resourceName string, values map[string]any) string {
	t.Helper()
	var configuration strings.Builder
	fmt.Fprintf(&configuration, `terraform {
  required_providers {
    upbound = {
      source = %q
    }
  }
}
`, os.Getenv("TF_ACC_PROVIDER_HOST")+"/trogonstack/upbound")
	fmt.Fprintf(&configuration, "provider \"upbound\" {\n  endpoint = %q\n}\nresource %q \"test\" {\n", endpoint, resourceName)
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		var value string
		switch configured := values[key].(type) {
		case string:
			value = strconv.Quote(configured)
		case bool:
			value = strconv.FormatBool(configured)
		case int64:
			value = strconv.FormatInt(configured, 10)
		default:
			t.Fatal("acceptance fixture contains an unsupported configuration type")
		}
		fmt.Fprintf(&configuration, "  %s = %s\n", key, value)
	}
	configuration.WriteString("}\n")
	return configuration.String()
}

func TestCLIManagementResourceLifecycle(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run CLI lifecycle acceptance tests")
	}
	configureAcceptanceCLI(t)
	t.Setenv("UPBOUND_TOKEN", configurationToken())
	t.Setenv("UPBOUND_ENDPOINT", "")
	factories := map[string]func() (tfprotov6.ProviderServer, error){
		"upbound": providerserver.NewProtocol6WithError(New("test")()),
	}
	for _, testCase := range managementResourceCases() {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newManagementFixture()
			if testCase.name == "upbound_robot_team_membership" {
				fixture.robot = map[string]any{"name": "existing", "description": "automation"}
			}
			server := httptest.NewServer(fixture)
			defer server.Close()
			configuration := acceptanceConfig(t, server.URL, testCase.name, testCase.config)
			address := testCase.name + ".test"
			unchanged := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
			steps := []resource.TestStep{
				{Config: configuration, Check: resource.TestCheckResourceAttr(address, "id", testCase.id)},
				{ResourceName: address, ImportState: true, ImportStateVerify: true, ImportStateId: testCase.importID},
				{Config: configuration, ConfigPlanChecks: unchanged},
			}
			if testCase.name == "upbound_repository" || testCase.name == "upbound_repository_permission" {
				changed := make(map[string]any, len(testCase.config))
				for key, value := range testCase.config {
					changed[key] = value
				}
				attribute, expected := "publish", "false"
				changed["publish"] = false
				if testCase.name == "upbound_repository_permission" {
					delete(changed, "publish")
					attribute, expected = "role", "read"
					changed["role"] = "read"
				}
				changedConfiguration := acceptanceConfig(t, server.URL, testCase.name, changed)
				steps = append(steps,
					resource.TestStep{Config: changedConfiguration, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}, Check: resource.TestCheckResourceAttr(address, attribute, expected)},
					resource.TestStep{Config: changedConfiguration, ConfigPlanChecks: unchanged},
				)
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				CheckDestroy: func(_ *terraform.State) error {
					fixture.mutex.Lock()
					defer fixture.mutex.Unlock()
					if !fixture.memberships["unrelated-team"] || fixture.permissions["other-package"] != "read" {
						return fmt.Errorf("destroy changed unrelated access")
					}
					switch testCase.name {
					case "upbound_repository":
						if fixture.repository != nil {
							return fmt.Errorf("repository still exists after destroy")
						}
					case "upbound_team":
						if fixture.team != nil {
							return fmt.Errorf("team still exists after destroy")
						}
					case "upbound_robot":
						if fixture.robot != nil {
							return fmt.Errorf("robot still exists after destroy")
						}
					case "upbound_robot_team_membership":
						if fixture.memberships["team-one"] {
							return fmt.Errorf("membership still exists after destroy")
						}
					case "upbound_repository_permission":
						if _, exists := fixture.permissions["widgets"]; exists {
							return fmt.Errorf("permission still exists after destroy")
						}
					}
					return nil
				},
				Steps: steps,
			})
		})
	}
}
