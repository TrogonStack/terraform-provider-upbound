package upbound_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
)

func TestHumanMembershipObservedRolesAndNarrowMutations(t *testing.T) {
	organizationRole, teamRole := "owner", "member"
	organizationPresent, teamPresent := true, true
	writes := 0
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		switch r.URL.Path {
		case "/v1/organizations":
			_, _ = w.Write([]byte(`[{"id":7,"name":"widgets"}]`))
		case "/v1/teams/team-fixture":
			_, _ = w.Write([]byte(`{"id":"team-fixture","name":"publishers","organizationId":7}`))
		case "/v1/organizations/7/members", "/v1/teams/team-fixture/members":
			role, present, field := organizationRole, organizationPresent, "permission"
			if strings.Contains(r.URL.Path, "/teams/") {
				role, present, field = teamRole, teamPresent, "teamPermission"
			}
			if !present {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = fmt.Fprintf(w, `[{"user":{"id":42,"name":"Fixture","email":"fixture-secret-sentinel"},%q:%q},{"user":{"id":43},%q:"owner"}]`, field, role, field)
		case "/v1/organizations/7/members/42", "/v1/teams/team-fixture/members/42":
			writes++
			isTeam := strings.Contains(r.URL.Path, "/teams/")
			if r.Method == http.MethodDelete {
				if isTeam {
					teamPresent = false
				} else {
					organizationPresent = false
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method != http.MethodPut {
				t.Error("unexpected human membership mutation method")
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["permission"] == "" {
				t.Error("mutation must change only one permission")
			}
			field := "permission"
			if isTeam {
				teamRole, teamPresent, field = body["permission"], true, "teamPermission"
			} else {
				organizationRole = body["permission"]
			}
			_, _ = fmt.Fprintf(w, `{"user":{"id":42},%q:%q}`, field, body["permission"])
		default:
			t.Errorf("unexpected membership route %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	member, err := client.GetOrganizationMember(t.Context(), "widgets", 42)
	if err != nil || member.UserID != 42 || member.Role != "owner" {
		t.Fatalf("organization membership not observed: %v", err)
	}
	member, err = client.GetTeamMember(t.Context(), "widgets", "team-fixture", 42)
	if err != nil || member.Role != "member" {
		t.Fatalf("team membership not observed: %v", err)
	}
	if err := client.PutOrganizationMember(t.Context(), "widgets", 42, "member"); err != nil {
		t.Fatal(err)
	}
	if err := client.PutTeamMember(t.Context(), "widgets", "team-fixture", 42, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteTeamMember(t.Context(), "widgets", "team-fixture", 42); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetTeamMember(t.Context(), "widgets", "team-fixture", 42); !upbound.IsNotFound(err) {
		t.Fatal("deleted team member still present")
	}
	if err := client.DeleteOrganizationMember(t.Context(), "widgets", 42); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetOrganizationMember(t.Context(), "widgets", 42); !upbound.IsNotFound(err) {
		t.Fatal("deleted organization member still present")
	}
	if writes != 4 {
		t.Fatalf("unexpected membership writes: %d", writes)
	}
}

func TestHumanMembershipInventoriesFailClosed(t *testing.T) {
	for _, response := range []struct {
		name, body string
		status     int
	}{
		{"denied", `credential-sentinel`, http.StatusForbidden},
		{"collection missing", `credential-sentinel`, http.StatusNotFound},
		{"null", `null`, http.StatusOK},
		{"invalid role", `[{"user":{"id":42},"permission":"admin","teamPermission":"admin"}]`, http.StatusOK},
		{"missing user", `[{"permission":"member","teamPermission":"member"}]`, http.StatusOK},
		{"duplicate", `[{"user":{"id":42},"permission":"member","teamPermission":"member"},{"user":{"id":42},"permission":"owner","teamPermission":"owner"}]`, http.StatusOK},
	} {
		t.Run(response.name, func(t *testing.T) {
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "session-fixture")
					return
				}
				if r.URL.Path == "/v1/organizations" {
					_, _ = w.Write([]byte(`[{"id":7,"name":"widgets"}]`))
					return
				}
				if r.URL.Path == "/v1/teams/team-fixture" {
					_, _ = w.Write([]byte(`{"id":"team-fixture","name":"publishers","organizationId":7}`))
					return
				}
				w.WriteHeader(response.status)
				_, _ = w.Write([]byte(response.body))
			})
			for _, get := range []func() (upbound.HumanMember, error){func() (upbound.HumanMember, error) { return client.GetOrganizationMember(t.Context(), "widgets", 42) }, func() (upbound.HumanMember, error) {
				return client.GetTeamMember(t.Context(), "widgets", "team-fixture", 42)
			}} {
				_, err := get()
				if err == nil || upbound.IsNotFound(err) {
					t.Fatal("incomplete or denied inventory became membership absence")
				}
				if strings.Contains(err.Error(), "credential-sentinel") {
					t.Fatal("response body leaked")
				}
			}
		})
	}
}

func TestHumanMembershipRejectsInvalidInputsAndForeignTeam(t *testing.T) {
	writes := 0
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		if r.Method != http.MethodGet {
			writes++
		}
		if r.URL.Path == "/v1/organizations" {
			_, _ = w.Write([]byte(`[{"id":7,"name":"widgets"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"team-fixture","name":"publishers","organizationId":8}`))
	})
	if err := client.PutTeamMember(t.Context(), "widgets", "team-fixture", 42, "owner"); err == nil {
		t.Fatal("foreign team accepted")
	}
	if err := client.PutOrganizationMember(t.Context(), "widgets", 0, "owner"); err == nil {
		t.Fatal("nonpositive user accepted")
	}
	if err := client.PutOrganizationMember(t.Context(), "widgets", 42, "admin"); err == nil {
		t.Fatal("unsupported permission accepted")
	}
	if writes != 0 {
		t.Fatal("invalid membership wrote remote state")
	}
}

func TestHumanMembershipLastOrganizationOwnerProtected(t *testing.T) {
	for _, operation := range []string{"demote", "delete"} {
		t.Run(operation, func(t *testing.T) {
			writes := 0
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "session-fixture")
					return
				}
				if r.URL.Path == "/v1/organizations" {
					_, _ = w.Write([]byte(`[{"id":7,"name":"widgets"}]`))
					return
				}
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(`[{"user":{"id":42},"permission":"owner"},{"user":{"id":43},"permission":"member"}]`))
					return
				}
				writes++
				if r.Method == http.MethodPut {
					_, _ = w.Write([]byte(`{"user":{"id":42},"permission":"member"}`))
				} else {
					w.WriteHeader(http.StatusNoContent)
				}
			})
			var err error
			if operation == "demote" {
				err = client.PutOrganizationMember(t.Context(), "widgets", 42, "member")
			} else {
				err = client.DeleteOrganizationMember(t.Context(), "widgets", 42)
			}
			if err == nil || writes != 0 {
				t.Fatal("last organization owner was modified")
			}
		})
	}
}

func TestHumanMembershipSuccessfulResponseFailureClassification(t *testing.T) {
	for _, kind := range []string{"malformed", "truncated", "denied"} {
		t.Run(kind, func(t *testing.T) {
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "session-fixture")
					return
				}
				if kind == "denied" {
					w.WriteHeader(http.StatusForbidden)
				}
				if kind == "truncated" {
					w.Header().Set("Content-Length", "128")
				}
				_, _ = w.Write([]byte(`private-response-sentinel`))
			})
			_, err := client.GetRepository(t.Context(), "widgets", "package-fixture")
			if err == nil {
				t.Fatal("invalid response accepted")
			}
			var successful *upbound.SuccessfulResponseError
			if errors.As(err, &successful) != (kind != "denied") {
				t.Fatal("successful-response failure classification lost HTTP boundary")
			}
			if strings.Contains(err.Error(), "private-response-sentinel") {
				t.Fatal("response classification exposed private body")
			}
		})
	}
}
