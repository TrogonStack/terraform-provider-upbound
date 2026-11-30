package upbound_test

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
)

func TestPermissionInventoryFailuresAreNotObjectAbsence(t *testing.T) {
	for _, failurePage := range []int{0, 1} {
		t.Run(fmt.Sprintf("page%d", failurePage), func(t *testing.T) {
			var pages atomic.Int32
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "session-fixture")
					return
				}
				if r.Method != http.MethodGet || r.URL.Path != "/v1/repoPermissions/acme/teams/team-fixture" {
					t.Error("unexpected permission inventory request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				page := int(pages.Add(1)) - 1
				if page == failurePage {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write([]byte(`{"permissions":[{"teamId":"team-fixture","repositoryName":"provider-widget","privilege":"write"}],"page":0,"size":1,"count":2}`))
			})
			_, err := client.GetRepositoryPermission(t.Context(), "acme", "team-fixture", "provider-widget")
			if err == nil || upbound.IsNotFound(err) {
				t.Fatal("failed inventory page was treated as absence of the managed grant")
			}
			if pages.Load() != int32(failurePage+1) {
				t.Fatal("fixture did not exercise the requested failed inventory page")
			}
		})
	}
}

func TestCompleteEmptyPermissionInventoryConfirmsAbsence(t *testing.T) {
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		_, _ = w.Write([]byte(`{"permissions":[],"page":0,"size":100,"count":0}`))
	})
	_, err := client.GetRepositoryPermission(t.Context(), "acme", "team-fixture", "provider-widget")
	if err == nil || !upbound.IsNotFound(err) {
		t.Fatal("a complete validated empty inventory did not confirm absence")
	}
}
