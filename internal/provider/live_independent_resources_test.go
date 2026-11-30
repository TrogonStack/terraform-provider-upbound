package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
)

func runTemporaryRepositoryAndRobotLifecycle(ctx context.Context, t *testing.T, protocol resourceProtocol, scope *temporaryManagementScope, entries *[]*temporaryManagementResource) {
	t.Helper()
	resources := []struct {
		kind   string
		config map[string]any
	}{
		{"upbound_repository", map[string]any{"organization": scope.organization, "name": scope.prefix, "public": true, "publish": false}},
		{"upbound_robot", map[string]any{"organization": scope.organization, "name": scope.prefix + "-robot", "description": "Disposable provider acceptance account."}},
	}
	for _, resource := range resources {
		entry := &temporaryManagementResource{kind: resource.kind}
		*entries = append(*entries, entry)
		applyTemporaryResource(ctx, t, protocol, scope, entry, resource.config)
		verifyTemporaryImportAndPlan(ctx, t, protocol, *scope, entry)
	}
}

func TestLive_TemporaryRepositoryAndRobotLifecycle(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" || os.Getenv("UPBOUND_LIVE_MUTATIONS") != "1" {
		t.Skip("set TF_ACC=1 and UPBOUND_LIVE_MUTATIONS=1 to permit disposable repository and robot operations")
	}
	organization := os.Getenv("UPBOUND_LIVE_ORGANIZATION")
	if strings.TrimSpace(organization) == "" || os.Getenv("UPBOUND_TOKEN") == "" {
		t.Fatal("live mutation opt-in requires an explicit UPBOUND_LIVE_ORGANIZATION and management UPBOUND_TOKEN")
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
	t.Logf("live disposable repository and robot prefix=%q", scope.prefix)
	protocol := newTemporaryManagementProtocol(t)
	entries := []*temporaryManagementResource{}
	t.Cleanup(func() { cleanupTemporaryResources(t, protocol, &scope, &entries) })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	runTemporaryRepositoryAndRobotLifecycle(ctx, t, protocol, &scope, &entries)
}

func TestTemporaryRepositoryAndRobotLifecyclePreservesAccess(t *testing.T) {
	scope := temporaryManagementScope{organization: "test-org", prefix: "tf-upbound-acceptance-0001020304050607"}
	fixture := newManagementFixture()
	fixture.repositoryName = scope.prefix
	fixture.team = map[string]any{"id": "existing-team", "name": "Unrelated team", "organizationId": 7}
	server := httptest.NewServer(fixture)
	t.Cleanup(server.Close)
	protocol := newResourceProtocol(t, server.URL)
	entries := []*temporaryManagementResource{}
	cleaned := false
	t.Cleanup(func() {
		if !cleaned {
			cleanupTemporaryResources(t, protocol, &scope, &entries)
		}
	})
	runTemporaryRepositoryAndRobotLifecycle(t.Context(), t, protocol, &scope, &entries)
	if len(entries) != 2 || entries[0].kind != "upbound_repository" || entries[1].kind != "upbound_robot" || scope.teamID != "" {
		t.Fatal("independent acceptance scope included team or access-management operations")
	}
	cleanupTemporaryResources(t, protocol, &scope, &entries)
	cleaned = true
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	if fixture.repository != nil || fixture.robot != nil || fixture.writes != 4 {
		t.Fatal("independent lifecycle did not create and remove only its repository and robot")
	}
	if fixture.team == nil || fixture.team["id"] != "existing-team" || fixture.team["name"] != "Unrelated team" {
		t.Fatal("independent lifecycle changed an existing team")
	}
	if len(fixture.memberships) != 1 || !fixture.memberships["unrelated-team"] || len(fixture.permissions) != 1 || fixture.permissions["other-package"] != "read" {
		t.Fatal("independent lifecycle changed existing memberships or permissions")
	}
}
