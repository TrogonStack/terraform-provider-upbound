package provider

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestAcceptanceOptInRequiresConfiguration(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("unable to locate the test executable")
	}
	cases := []struct {
		name      string
		mutations bool
	}{
		{"TestLive_RepositoryImportRead", false},
		{"TestLive_ExistingPublishingAccessImportRead", false},
		{"TestLive_ExistingOrganizationImportRead", false},
		{"TestLive_TemporaryManagementLifecycle", true},
		{"TestLive_TemporaryRepositoryAndRobotLifecycle", true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			environment := []string{}
			for _, entry := range os.Environ() {
				name, _, _ := strings.Cut(entry, "=")
				if name == "TF_ACC" || name == "UPBOUND_TOKEN" || name == "UPBOUND_ENDPOINT" || strings.HasPrefix(name, "UPBOUND_LIVE_") {
					continue
				}
				environment = append(environment, entry)
			}
			environment = append(environment, "TF_ACC=1")
			if testCase.mutations {
				environment = append(environment, "UPBOUND_LIVE_MUTATIONS=1")
			}
			command := exec.CommandContext(t.Context(), executable, "-test.run=^"+testCase.name+"$", "-test.v")
			command.Env = environment
			output, err := command.CombinedOutput()
			if err == nil || !strings.Contains(string(output), "--- FAIL: "+testCase.name) {
				t.Fatal("explicit acceptance opt-in with missing configuration must fail instead of skip")
			}
		})
	}
}
