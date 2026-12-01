package upbound_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
)

func TestOrganizationClientLifecycle(t *testing.T) {
	displayName := "Widgets"
	exists := false
	writes := 0
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "organization-session")
			return
		}
		switch {
		case r.URL.Path == "/v1/organizations" && r.Method == http.MethodGet:
			if exists {
				_, _ = fmt.Fprint(w, `[{"id":7,"name":"widgets","displayName":"Widgets"}]`)
			} else {
				_, _ = fmt.Fprint(w, `[]`)
			}
		case r.URL.Path == "/v1/organizations" && r.Method == http.MethodPost:
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["name"] != "widgets" || body["displayName"] != "Widgets" {
				t.Error("organization creation sent unexpected fields")
			}
			exists = true
			writes++
			_, _ = fmt.Fprint(w, `{"message":"created","id":7}`)
		case r.URL.Path == "/v1/organizations/7" && r.Method == http.MethodGet:
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "name": "widgets", "displayName": displayName, "tier": "free"})
		case r.URL.Path == "/v1/organizations/7" && r.Method == http.MethodPut:
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 {
				t.Error("organization update sent settings outside its owned display name")
			}
			displayName, _ = body["displayName"].(string)
			writes++
			_ = json.NewEncoder(w).Encode(map[string]any{"displayName": displayName})
		case r.URL.Path == "/v1/organizations/7" && r.Method == http.MethodDelete:
			exists = false
			writes++
			_, _ = fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected organization request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	created, err := client.CreateOrganization(t.Context(), "widgets", "Widgets")
	if err != nil || created.ID != "7" || created.Name != "widgets" || created.DisplayName != "Widgets" {
		t.Fatalf("organization lifecycle could not create/read: %v", err)
	}
	if _, err = client.CreateOrganization(t.Context(), "widgets", "Changed"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "import") {
		t.Fatal("existing organization was adopted without import")
	}
	if writes != 1 {
		t.Fatal("existing organization changed during ownership check")
	}
	changed, err := client.UpdateOrganization(t.Context(), "7", "Widget Tools")
	if err != nil || changed.ID != "7" || changed.Name != "widgets" || changed.DisplayName != "Widget Tools" {
		t.Fatalf("organization display name was not updated/read: %v", err)
	}
	if err = client.DeleteOrganization(t.Context(), "7"); err != nil {
		t.Fatal(err)
	}
	if _, err = client.GetOrganization(t.Context(), "7"); !upbound.IsNotFound(err) {
		t.Fatal("deleted organization was not observed missing")
	}
	if writes != 3 {
		t.Fatal("unexpected organization mutation count")
	}
}

func TestOrganizationClientRejectsIncompleteAndForeignIdentity(t *testing.T) {
	for _, body := range []string{`{"id":8,"name":"widgets","displayName":"Widgets"}`, `{"id":7,"name":"widgets"}`, `{"id":7,"displayName":"Widgets"}`, `{"id":7,"name":"","displayName":"Widgets"}`} {
		t.Run(body, func(t *testing.T) {
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "organization-session")
					return
				}
				_, _ = fmt.Fprint(w, body)
			})
			if _, err := client.GetOrganization(t.Context(), "7"); err == nil {
				t.Fatal("incomplete or foreign organization was accepted")
			}
		})
	}
}

func TestOrganizationClientCreateFailsClosedOnInventoryAndRetainsCreatedIdentity(t *testing.T) {
	for _, inventory := range []string{`null`, `{}`, `[{"id":7}]`, `[{"id":0,"name":"unrelated"}]`} {
		t.Run(inventory, func(t *testing.T) {
			posts := 0
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "organization-session")
					return
				}
				if r.Method == http.MethodPost {
					posts++
				}
				_, _ = fmt.Fprint(w, inventory)
			})
			if _, err := client.CreateOrganization(t.Context(), "widgets", "Widgets"); err == nil || posts != 0 {
				t.Fatal("invalid organization inventory did not block creation")
			}
		})
	}
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "organization-session")
			return
		}
		if r.URL.Path == "/v1/organizations" && r.Method == http.MethodGet {
			_, _ = fmt.Fprint(w, `[]`)
			return
		}
		if r.URL.Path == "/v1/organizations" && r.Method == http.MethodPost {
			_, _ = fmt.Fprint(w, `{"id":7}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"error":"private-organization-error"}`)
	})
	created, err := client.CreateOrganization(t.Context(), "widgets", "Widgets")
	if err == nil || created.ID != "7" || strings.Contains(err.Error(), "private-organization-error") {
		t.Fatal("creation failure lost identity or leaked remote diagnostics")
	}
}

func TestOrganizationClientRejectsKnownCreationIdentity(t *testing.T) {
	var detailReads, posts atomic.Int32
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "organization-session")
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/organizations" {
			_, _ = fmt.Fprint(w, `[{"id":7,"name":"existing"}]`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/organizations" {
			posts.Add(1)
			_, _ = fmt.Fprint(w, `{"id":7}`)
			return
		}
		detailReads.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"error":"private-organization-error"}`)
	})
	created, err := client.CreateOrganization(t.Context(), "widgets", "Widgets")
	if err == nil || created.ID != "" {
		t.Fatal("create retained a preflight-known foreign organization identity")
	}
	if posts.Load() != 1 || detailReads.Load() != 0 {
		t.Fatal("create read or adopted a preflight-known organization identity")
	}
	if strings.Contains(err.Error(), "private-organization-error") {
		t.Fatal("ownership rejection exposed private response diagnostics")
	}
}

func TestOrganizationClientRejectsForeignCreatedName(t *testing.T) {
	client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/login" {
			login(t, w, r, "organization-session")
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/organizations" {
			_, _ = fmt.Fprint(w, `[]`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/organizations" {
			_, _ = fmt.Fprint(w, `{"id":7}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":7,"name":"different","displayName":"Different"}`)
	})
	created, err := client.CreateOrganization(t.Context(), "widgets", "Widgets")
	if err == nil || created.ID != "" {
		t.Fatal("create retained an organization whose observed name contradicts the requested identity")
	}
}
