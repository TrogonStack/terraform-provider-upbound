package upbound_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
)

func fixtureToken() string {
	return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"fixture-identity"}`)) + ".fixture-signature"
}

func newFixtureClient(t *testing.T, handler http.HandlerFunc) *upbound.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := upbound.NewClient(upbound.Config{Token: fixtureToken(), Endpoint: server.URL})
	if err != nil {
		t.Fatalf("fixture client configuration failed: %v", err)
	}
	return client
}

func login(t *testing.T, w http.ResponseWriter, r *http.Request, session string) {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.Path != "/v1/login" || r.URL.RawQuery != "" {
		t.Error("unexpected login route")
	}
	var body struct {
		ID       string `json:"id"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatal("invalid login JSON")
	}
	if body.ID != "fixture-identity" || body.Password != fixtureToken() || !body.Remember {
		t.Error("login credentials did not follow the PAT exchange contract")
	}
	http.SetCookie(w, &http.Cookie{Name: "SID", Value: session, Path: "/"})
	w.WriteHeader(http.StatusOK)
}

func TestConfigurationRejectsCredentialDestinations(t *testing.T) {
	for _, endpoint := range []string{"http://api.upbound.io", "https://user:password@api.upbound.io", "https://api.upbound.io?token=sentinel", "https://api.upbound.io?", "https://api.upbound.io/other", "https://api.upbound.io#sentinel"} {
		t.Run(endpoint, func(t *testing.T) {
			_, err := upbound.NewClient(upbound.Config{Token: fixtureToken(), Endpoint: endpoint})
			if err == nil {
				t.Fatal("unsafe credential destination accepted")
			}
			if strings.Contains(err.Error(), endpoint) || strings.Contains(err.Error(), fixtureToken()) {
				t.Fatal("configuration error exposed credentials or endpoint")
			}
		})
	}
	for _, token := range []string{"", "malformed-secret", "a.e30.b"} {
		_, err := upbound.NewClient(upbound.Config{Token: token})
		if err == nil {
			t.Error("malformed PAT accepted")
		}
		if token != "" && err != nil && strings.Contains(err.Error(), token) {
			t.Error("PAT appeared in diagnostic")
		}
	}
}

func TestPATSessionExchangeAndRepositoryPolicy(t *testing.T) {
	for _, policy := range []string{"publish", "draft"} {
		t.Run(policy, func(t *testing.T) {
			var logins atomic.Int32
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					logins.Add(1)
					login(t, w, r, "session-fixture")
					return
				}
				cookie, err := r.Cookie("SID")
				if err != nil || cookie.Value != "session-fixture" || r.Header.Get("Authorization") != "" {
					t.Error("API call did not use only the exchanged SID cookie")
				}
				if r.Method != http.MethodGet || r.URL.Path != "/v1/repositories/acme/provider-widget" {
					t.Error("unexpected repository read route")
				}
				_, _ = fmt.Fprintf(w, `{"repositoryId":7,"name":"provider-widget","public":true,"publishPolicy":%q}`, policy)
			})
			if logins.Load() != 0 {
				t.Fatal("constructor performed network authentication")
			}
			for range 2 {
				repository, err := client.GetRepository(t.Context(), "acme", "provider-widget")
				if err != nil || repository.ID != 7 || repository.Name != "provider-widget" || !repository.Public || repository.Publish != (policy == "publish") || repository.PublishPolicy != policy {
					t.Fatalf("repository policy was not read from the remote response: %v", err)
				}
			}
			if logins.Load() != 1 {
				t.Error("session was not reused")
			}
		})
	}
}

func TestUnknownRepositoryPolicyDoesNotBecomeFalse(t *testing.T) {
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		_, _ = w.Write([]byte(`{"repositoryId":7,"name":"provider-widget","public":true,"publishPolicy":"unknown-policy"}`))
	})
	_, err := client.GetRepository(t.Context(), "acme", "provider-widget")
	if err == nil || upbound.IsNotFound(err) {
		t.Fatal("unknown publication policy was accepted or treated as absent")
	}
}

func TestSessionRefreshIsBounded(t *testing.T) {
	var logins, reads atomic.Int32
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, fmt.Sprintf("session-%d", logins.Add(1)))
			return
		}
		if reads.Add(1) == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"repositoryId":7,"name":"provider-widget","public":true,"publishPolicy":"publish"}`))
	})
	if _, err := client.GetRepository(t.Context(), "acme", "provider-widget"); err != nil {
		t.Fatalf("expired session was not refreshed: %v", err)
	}
	if logins.Load() != 2 || reads.Load() != 2 {
		t.Fatal("session refresh did not perform exactly one reauthentication")
	}
}

func TestErrorsDoNotExposeResponseBodiesOrConfuseForbiddenWithAbsent(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "session-fixture")
					return
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte("private-response-sentinel " + fixtureToken()))
			})
			_, err := client.GetRepository(t.Context(), "acme", "provider-widget")
			if err == nil || upbound.IsNotFound(err) != (status == http.StatusNotFound) {
				t.Fatal("HTTP status classification lost the difference between failure and deletion")
			}
			if strings.Contains(err.Error(), "private-response-sentinel") || strings.Contains(err.Error(), fixtureToken()) {
				t.Fatal("API response exposed in diagnostic")
			}
			if calls.Load() > 4 {
				t.Fatal("unauthorized API request retried without a bound")
			}
		})
	}
}

func TestRepositoryPermissionRefreshPaginatesAndReadsActualPrivilege(t *testing.T) {
	var pages atomic.Int32
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		if r.URL.Path != "/v1/repoPermissions/acme/teams/team-fixture" {
			t.Error("unexpected permission list route")
		}
		page := pages.Add(1) - 1
		if r.URL.Query().Get("page") != fmt.Sprint(page) {
			t.Error("pagination did not request the next page")
		}
		if page == 0 {
			_, _ = w.Write([]byte(`{"permissions":[{"teamId":"team-fixture","repositoryName":"other","privilege":"write"}],"page":0,"size":1,"count":2}`))
		} else {
			_, _ = w.Write([]byte(`{"permissions":[{"teamId":"team-fixture","repositoryName":"provider-widget","privilege":"read"}],"page":1,"size":1,"count":2}`))
		}
	})
	permission, err := client.GetRepositoryPermission(t.Context(), "acme", "team-fixture", "provider-widget")
	if err != nil || permission.Role != "read" || pages.Load() != 2 {
		t.Fatalf("remote privilege drift was not observed across pages: %v", err)
	}
}

func TestRobotMembershipDoesNotOwnOtherTeams(t *testing.T) {
	var deleted string
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"data":{"type":"robots","id":"robot-fixture","attributes":{"name":"publisher","description":"publishes"},"relationships":{"teams":{"data":[{"type":"teams","id":"team-fixture"},{"type":"teams","id":"other-team"}]}}}}`))
			return
		}
		if r.Method != http.MethodDelete || r.URL.Path != "/v2/robots/robot-fixture/relationships/teams" {
			t.Error("unexpected membership delete route")
		}
		var body struct{ Data []struct{ Type, ID string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Data) != 1 || body.Data[0].Type != "teams" {
			t.Fatal("membership delete was not scoped to one relationship")
		}
		deleted = body.Data[0].ID
		w.WriteHeader(http.StatusNoContent)
	})
	present, err := client.HasRobotTeamMembership(t.Context(), "robot-fixture", "team-fixture")
	if err != nil || !present {
		t.Fatalf("existing membership not read: %v", err)
	}
	if err := client.DeleteRobotTeamMembership(t.Context(), "robot-fixture", "team-fixture"); err != nil || deleted != "team-fixture" {
		t.Fatal("delete touched an unrelated membership")
	}
}

func TestCanceledRequestsStopWithoutTransportLeak(t *testing.T) {
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err := client.GetRepository(ctx, "acme", "provider-widget")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("cancellation was not propagated")
	}
}

func TestAdministrativeMutationWireContracts(t *testing.T) {
	seen := map[string]int{}
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		key := r.Method + " " + r.URL.Path
		seen[key]++
		var body map[string]any
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal("invalid mutation JSON")
			}
		}
		switch key {
		case "GET /v1/organizations":
			_, _ = w.Write([]byte(`[{"id":42,"name":"acme"}]`))
		case "GET /v1/organizations/42/robots":
			_, _ = w.Write([]byte(`[{"id":"robot-fixture","name":"publisher","description":"publishes","teamIDs":[]}]`))
		case "PUT /v1/repositories/acme/provider-widget":
			if body["public"] != true || body["publish"] != true || len(body) != 2 {
				t.Error("repository write contract mismatch")
			}
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /v1/repositories/acme/provider-widget", "DELETE /v1/teams/team-fixture", "DELETE /v2/robots/robot-fixture", "DELETE /v1/repoPermissions/acme/teams/team-fixture/provider-widget":
			w.WriteHeader(http.StatusNoContent)
		case "POST /v1/teams":
			if body["name"] != "publishers" || body["organizationId"] != float64(42) {
				t.Error("team creation contract mismatch")
			}
			_, _ = w.Write([]byte(`{"id":"team-fixture","name":"publishers","organizationId":42}`))
		case "GET /v1/teams/team-fixture":
			_, _ = w.Write([]byte(`{"id":"team-fixture","name":"publishers","organizationId":42}`))
		case "POST /v2/robots":
			data, ok := body["data"].(map[string]any)
			if !ok || data["type"] != "robots" {
				t.Fatal("robot JSON API type missing")
			}
			attrs, ok := data["attributes"].(map[string]any)
			if !ok || attrs["name"] != "publisher" || attrs["description"] != "publishes" {
				t.Error("robot attributes mismatch")
			}
			relations, ok := data["relationships"].(map[string]any)
			if !ok {
				t.Fatal("robot owner missing")
			}
			organization, ok := relations["organization"].(map[string]any)
			if !ok {
				t.Fatal("robot organization relationship missing")
			}
			owner, ok := organization["data"].(map[string]any)
			if !ok || owner["type"] != "organization" || owner["id"] != "42" {
				t.Error("robot owner contract mismatch")
			}
			_, _ = w.Write([]byte(`{"data":{"type":"robots","id":"robot-fixture","attributes":{"name":"publisher","description":"publishes"},"relationships":{"organization":{"data":{"type":"organization","id":"42"}}}}}`))
		case "GET /v2/robots/robot-fixture":
			_, _ = w.Write([]byte(`{"data":{"type":"robots","id":"robot-fixture","attributes":{"name":"publisher","description":"publishes"},"relationships":{"organization":{"data":{"type":"organization","id":"42"}}}}}`))
		case "POST /v2/robots/robot-fixture/relationships/teams":
			data, ok := body["data"].([]any)
			if !ok || len(data) != 1 {
				t.Fatal("membership must own exactly one relationship")
			}
			member, ok := data[0].(map[string]any)
			if !ok || member["type"] != "teams" || member["id"] != "team-fixture" {
				t.Error("membership contract mismatch")
			}
			w.WriteHeader(http.StatusNoContent)
		case "PUT /v1/repoPermissions/acme/teams/team-fixture/provider-widget":
			if body["permission"] != "write" || len(body) != 1 {
				t.Error("permission write contract mismatch")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected administrative route")
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := t.Context()
	if err := client.PutRepository(ctx, "acme", "provider-widget", true, true); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteRepository(ctx, "acme", "provider-widget"); err != nil {
		t.Fatal(err)
	}
	team, err := client.CreateTeam(ctx, "acme", "publishers")
	if err != nil || team.ID != "team-fixture" || team.OrganizationID != 42 {
		t.Fatalf("team creation failed: %v", err)
	}
	team, err = client.GetTeam(ctx, "acme", "team-fixture")
	if err != nil || team.Name != "publishers" {
		t.Fatalf("team refresh failed: %v", err)
	}
	if err := client.DeleteTeam(ctx, team.ID); err != nil {
		t.Fatal(err)
	}
	robot, err := client.CreateRobot(ctx, "acme", "publisher", "publishes")
	if err != nil || robot.ID != "robot-fixture" {
		t.Fatalf("robot creation failed: %v", err)
	}
	robot, err = client.GetRobot(ctx, "acme", robot.ID)
	if err != nil || robot.Name != "publisher" || robot.Description != "publishes" || robot.OrganizationID != 42 {
		t.Fatalf("robot refresh failed: %v", err)
	}
	if err := client.AddRobotTeamMembership(ctx, robot.ID, team.ID); err != nil {
		t.Fatal(err)
	}
	if err := client.PutRepositoryPermission(ctx, "acme", team.ID, "provider-widget", "write"); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteRepositoryPermission(ctx, "acme", team.ID, "provider-widget"); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteRobot(ctx, robot.ID); err != nil {
		t.Fatal(err)
	}
	if seen["GET /v1/organizations"] == 0 {
		t.Fatal("organization name was never resolved through the API")
	}
}

func TestCrossOrganizationImportsFailWithoutRemovingState(t *testing.T) {
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		switch r.URL.Path {
		case "/v1/organizations":
			_, _ = w.Write([]byte(`[{"id":42,"name":"acme"}]`))
		case "/v1/teams/team-fixture":
			_, _ = w.Write([]byte(`{"id":"team-fixture","name":"foreign","organizationId":99}`))
		case "/v2/robots/robot-fixture":
			_, _ = w.Write([]byte(`{"data":{"type":"robots","id":"robot-fixture","attributes":{"name":"foreign","description":""},"relationships":{"organization":{"data":{"type":"organization","id":"99"}}}}}`))
		case "/v1/organizations/42/robots":
			_, _ = w.Write([]byte(`[{"id":"other-robot","name":"other","description":""}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	_, teamErr := client.GetTeam(t.Context(), "acme", "team-fixture")
	_, robotErr := client.GetRobot(t.Context(), "acme", "robot-fixture")
	for _, err := range []error{teamErr, robotErr} {
		if err == nil || upbound.IsNotFound(err) {
			t.Fatal("cross-organization import accepted or treated as deleted")
		}
	}
}

func TestRobotRefreshUsesOrganizationScopedMetadata(t *testing.T) {
	var scopedReads atomic.Int32
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		switch r.URL.Path {
		case "/v1/organizations":
			_, _ = w.Write([]byte(`[{"id":42,"name":"acme"}]`))
		case "/v2/robots/robot-fixture":
			_, _ = w.Write([]byte(`{"data":{"type":"robots","id":"robot-fixture"}}`))
		case "/v1/organizations/42/robots":
			scopedReads.Add(1)
			_, _ = w.Write([]byte(`[{"id":"robot-fixture","name":"remote-publisher","description":"remote-description","teamIDs":[]}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	robot, err := client.GetRobot(t.Context(), "acme", "robot-fixture")
	if err != nil || robot.Name != "remote-publisher" || robot.Description != "remote-description" || robot.OrganizationID != 42 || scopedReads.Load() != 1 {
		t.Fatalf("robot refresh did not verify scoped ownership and actual metadata: %v", err)
	}
}

func TestLoginRedirectCannotForwardCredentials(t *testing.T) {
	var forwarded, logins atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1); w.WriteHeader(http.StatusOK) }))
	t.Cleanup(destination.Close)
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		logins.Add(1)
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	})
	_, err := client.GetRepository(t.Context(), "acme", "provider-widget")
	if err == nil || forwarded.Load() != 0 || logins.Load() != 1 {
		t.Fatal("login redirect followed or fixture did not reach authentication")
	}
}

func TestFailedCreationIsNotRetried(t *testing.T) {
	var creates atomic.Int32
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "session-fixture")
			return
		}
		if r.URL.Path == "/v1/organizations" {
			_, _ = w.Write([]byte(`[{"id":42,"name":"acme"}]`))
			return
		}
		creates.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	_, err := client.CreateTeam(t.Context(), "acme", "publishers")
	if err == nil || creates.Load() != 1 {
		t.Fatal("unsafe create retried or not attempted")
	}
}

func TestLookupFailuresDoNotReportManagedObjectsAsDeleted(t *testing.T) {
	for _, failure := range []string{"authentication", "organization lookup"} {
		t.Run(failure, func(t *testing.T) {
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" && failure != "authentication" {
					login(t, w, r, "session-fixture")
					return
				}
				w.WriteHeader(http.StatusNotFound)
			})
			_, err := client.GetTeam(t.Context(), "acme", "team-fixture")
			if err == nil || upbound.IsNotFound(err) {
				t.Fatal("unavailable lookup was incorrectly classified as managed object deletion")
			}
		})
	}
}

func TestTeamLimitDiagnosticUsesOnlyConfirmedClassification(t *testing.T) {
	const sentinel = "fixture-hidden-diagnostic"
	cases := []struct {
		name    string
		status  int
		body    string
		limited bool
	}{
		{"confirmed", 435, `{"error":"You have reached your maximum number of teams","extra":"` + sentinel + `"}`, true},
		{"normalized", 435, `{"error":"  you HAVE reached your maximum number of teams.  ","extra":"` + sentinel + `"}`, true},
		{"unknown message", 435, `{"error":"` + sentinel + `"}`, false},
		{"different quota", 435, `{"error":"You have reached your maximum number of robots","extra":"` + sentinel + `"}`, false},
		{"different field", 435, `{"detail":"You have reached your maximum number of teams","extra":"` + sentinel + `"}`, false},
		{"different status", http.StatusBadRequest, `{"error":"You have reached your maximum number of teams","extra":"` + sentinel + `"}`, false},
		{"malformed response", 435, `{"error":"You have reached your maximum number of teams",` + sentinel, false},
		{"oversized response", 435, `{"error":"You have reached your maximum number of teams","extra":"` + strings.Repeat("x", 17<<20) + `"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var creates atomic.Int32
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/login":
					login(t, w, r, "session-fixture")
				case "/v1/organizations":
					_, _ = w.Write([]byte(`[{"id":42,"name":"acme"}]`))
				case "/v1/teams":
					creates.Add(1)
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			})
			_, err := client.CreateTeam(t.Context(), "acme", "publishers")
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", tc.status)) {
				t.Fatal("team creation lost the actual API failure status")
			}
			if strings.Contains(err.Error(), "Team limit reached") != tc.limited {
				t.Fatal("confirmed team limit classification missing or an unknown failure was misclassified")
			}
			if strings.Contains(err.Error(), sentinel) || strings.Contains(err.Error(), "maximum number") || strings.Contains(err.Error(), tc.body) {
				t.Fatal("API response content appeared in diagnostics")
			}
			if creates.Load() != 1 {
				t.Fatal("team create failure was retried or not attempted")
			}
		})
	}
}
