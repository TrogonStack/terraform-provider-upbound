package provider

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCLIAcceptanceSkipsBeforeToolDiscoveryWithoutOptIn(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("unable to locate the test executable")
	}
	environment := []string{}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if name == "PATH" || name == "TF_ACC" || name == "TF_ACC_TERRAFORM_PATH" || name == "UPBOUND_TOKEN" || name == "UPBOUND_TEST_CLI" || strings.HasPrefix(name, "UPBOUND_LIVE_") {
			continue
		}
		environment = append(environment, entry)
	}
	environment = append(environment, "PATH="+t.TempDir())
	command := exec.CommandContext(t.Context(), executable, "-test.run=^TestCLIManagementResourceLifecycle$", "-test.v")
	command.Env = environment
	output, err := command.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "--- SKIP: TestCLIManagementResourceLifecycle") {
		t.Fatal("CLI acceptance test attempted tooling before explicit TF_ACC opt-in")
	}
}
