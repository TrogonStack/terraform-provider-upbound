package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	framework "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type organizationProtocolProvider struct{ resourceProtocolProvider }

func (p organizationProtocolProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{newOrganizationResource}
}

func organizationProtocol(t *testing.T, endpoint string) resourceProtocol {
	t.Helper()
	client, err := upbound.NewClient(upbound.Config{Token: fixturePATForOrganization(), Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	server, err := providerserver.NewProtocol6WithError(organizationProtocolProvider{resourceProtocolProvider: resourceProtocolProvider{Provider: New("test")(), client: client}})()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, schemas.Diagnostics)
	configuration, err := tfprotov6.NewDynamicValue(schemas.Provider.ValueType(), tftypes.NewValue(schemas.Provider.ValueType(), map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{Config: &configuration})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, configured.Diagnostics)
	return resourceProtocol{server: server, schemas: schemas}
}

func fixturePATForOrganization() string {
	return "e30.eyJqdGkiOiJvcmdhbml6YXRpb24tZml4dHVyZSJ9.fixture"
}

var _ framework.Provider = organizationProtocolProvider{}

type organizationFixture struct {
	mu              sync.Mutex
	organization    map[string]any
	writes          int
	denyRead        bool
	denyAfterCreate bool
	wrongID         bool
}

func (f *organizationFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if r.URL.Path == "/v1/login" {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "organization-fixture", Path: "/"})
		write(map[string]any{})
		return
	}
	if f.denyRead && r.Method == http.MethodGet {
		w.WriteHeader(http.StatusForbidden)
		write(map[string]any{"error": "private-organization-error"})
		return
	}
	switch r.URL.Path {
	case "/v1/organizations":
		switch r.Method {
		case http.MethodGet:
			items := []map[string]any{}
			if f.organization != nil {
				items = append(items, f.organization)
			}
			write(items)
		case http.MethodPost:
			var b map[string]any
			if json.NewDecoder(r.Body).Decode(&b) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.organization = map[string]any{"id": 7, "name": b["name"], "displayName": b["displayName"]}
			f.writes++
			write(map[string]any{"id": 7})
			if f.denyAfterCreate {
				f.denyRead = true
			}
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	case "/v1/organizations/7":
		if f.organization == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			if f.wrongID {
				write(map[string]any{"id": 8, "name": "foreign", "displayName": "Foreign"})
				return
			}
			write(f.organization)
		case http.MethodPut:
			var b map[string]any
			if json.NewDecoder(r.Body).Decode(&b) != nil || len(b) != 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.organization["displayName"] = b["displayName"]
			f.writes++
			write(map[string]any{"displayName": b["displayName"]})
		case http.MethodDelete:
			f.organization = nil
			f.writes++
			write(map[string]any{})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestOrganizationResourceProtocolLifecycleAndDrift(t *testing.T) {
	fixture := &organizationFixture{}
	endpoint := httptest.NewServer(fixture)
	defer endpoint.Close()
	p := organizationProtocol(t, endpoint.URL)
	kind := "upbound_organization"
	config := map[string]any{"name": "widgets", "display_name": "Widgets"}
	proposed := map[string]any{"id": tftypes.UnknownValue, "name": "widgets", "display_name": "Widgets"}
	state := p.apply(t, kind, p.value(t, kind, nil), p.value(t, kind, config), p.value(t, kind, proposed))
	p.requireEqualState(t, kind, p.value(t, kind, map[string]any{"id": "7", "name": "widgets", "display_name": "Widgets"}), state)
	p.requireEqualState(t, kind, state, p.read(t, kind, state))
	imported, err := p.server.ImportResourceState(t.Context(), &tfprotov6.ImportResourceStateRequest{TypeName: kind, ID: "7"})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, imported.Diagnostics)
	if len(imported.ImportedResources) != 1 {
		t.Fatal("import did not identify one organization")
	}
	p.requireEqualState(t, kind, state, p.read(t, kind, imported.ImportedResources[0].State))
	plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: kind, PriorState: state, Config: p.value(t, kind, config), ProposedNewState: state})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, plan.Diagnostics)
	p.requireEqualState(t, kind, state, plan.PlannedState)
	fixture.mu.Lock()
	fixture.organization["displayName"] = "Remote drift"
	fixture.mu.Unlock()
	drift := p.read(t, kind, state)
	p.requireEqualState(t, kind, p.value(t, kind, map[string]any{"id": "7", "name": "widgets", "display_name": "Remote drift"}), drift)
	corrected := p.apply(t, kind, drift, p.value(t, kind, config), state)
	p.requireEqualState(t, kind, state, corrected)
	renamed := p.value(t, kind, map[string]any{"id": "7", "name": "renamed", "display_name": "Widgets"})
	renameConfig := p.value(t, kind, map[string]any{"name": "renamed", "display_name": "Widgets"})
	renamePlan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: kind, PriorState: state, Config: renameConfig, ProposedNewState: renamed})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, renamePlan.Diagnostics)
	if len(renamePlan.RequiresReplace) != 1 {
		t.Fatal("organization rename did not require replacement")
	}
	p.apply(t, kind, state, p.value(t, kind, nil), p.value(t, kind, nil))
	if !p.decoded(t, kind, p.read(t, kind, state)).IsNull() {
		t.Fatal("deleted organization retained state")
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.writes != 3 {
		t.Fatal("unexpected organization lifecycle writes")
	}
}

func TestOrganizationResourceProtocolProtectsExistingAndPartialCreation(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "partial creation", true: "import required"}[existing], func(t *testing.T) {
			fixture := &organizationFixture{denyAfterCreate: !existing}
			if existing {
				fixture.organization = map[string]any{"id": 7, "name": "widgets", "displayName": "Original"}
			}
			endpoint := httptest.NewServer(fixture)
			defer endpoint.Close()
			p := organizationProtocol(t, endpoint.URL)
			kind := "upbound_organization"
			config := p.value(t, kind, map[string]any{"name": "widgets", "display_name": "Widgets"})
			plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: kind, PriorState: p.value(t, kind, nil), Config: config, ProposedNewState: p.value(t, kind, map[string]any{"id": tftypes.UnknownValue, "name": "widgets", "display_name": "Widgets"})})
			if err != nil {
				t.Fatal(err)
			}
			requireProtocolDiagnostics(t, plan.Diagnostics)
			applied, err := p.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: p.value(t, kind, nil), Config: config, PlannedState: plan.PlannedState})
			if err != nil {
				t.Fatal(err)
			}
			var detail strings.Builder
			errors := 0
			for _, d := range applied.Diagnostics {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					errors++
					detail.WriteString(d.Detail)
				}
			}
			if errors == 0 || strings.Contains(detail.String(), "private-organization-error") {
				t.Fatal("create failure missing or exposed private diagnostics")
			}
			if existing {
				if !strings.Contains(strings.ToLower(detail.String()), "import") || fixture.writes != 0 {
					t.Fatal("existing organization changed without import")
				}
			} else {
				p.requireEqualState(t, kind, p.value(t, kind, map[string]any{"id": "7", "name": "widgets", "display_name": "Widgets"}), applied.NewState)
			}
		})
	}
}

func TestOrganizationResourceProtocolReadFailsClosed(t *testing.T) {
	for _, mode := range []string{"denied", "foreign"} {
		t.Run(mode, func(t *testing.T) {
			fixture := &organizationFixture{organization: map[string]any{"id": 7, "name": "widgets", "displayName": "Widgets"}, denyRead: mode == "denied", wrongID: mode == "foreign"}
			endpoint := httptest.NewServer(fixture)
			defer endpoint.Close()
			p := organizationProtocol(t, endpoint.URL)
			kind := "upbound_organization"
			state := p.value(t, kind, map[string]any{"id": "7", "name": "widgets", "display_name": "Widgets"})
			result, err := p.server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: state})
			if err != nil {
				t.Fatal(err)
			}
			errors := 0
			for _, d := range result.Diagnostics {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					errors++
				}
				if strings.Contains(d.Detail, "private-organization-error") {
					t.Fatal("read exposed remote diagnostics")
				}
			}
			if errors == 0 {
				t.Fatal("denied/foreign organization was treated as absence")
			}
			p.requireEqualState(t, kind, state, result.NewState)
		})
	}
}

func TestOrganizationResourceProtocolRejectsKnownCreationIdentity(t *testing.T) {
	var detailReads, posts atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/login" {
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "organization-fixture", Path: "/"})
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/organizations" {
			_, _ = w.Write([]byte(`[{"id":7,"name":"existing"}]`))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/organizations" {
			posts.Add(1)
			_, _ = w.Write([]byte(`{"id":7}`))
			return
		}
		detailReads.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"private-organization-error"}`))
	}))
	defer endpoint.Close()
	p := organizationProtocol(t, endpoint.URL)
	kind := "upbound_organization"
	configuration := p.value(t, kind, map[string]any{"name": "widgets", "display_name": "Widgets"})
	prior := p.value(t, kind, nil)
	planned, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: kind, PriorState: prior, Config: configuration, ProposedNewState: p.value(t, kind, map[string]any{"id": tftypes.UnknownValue, "name": "widgets", "display_name": "Widgets"})})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, planned.Diagnostics)
	applied, err := p.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, Config: configuration, PlannedState: planned.PlannedState})
	if err != nil {
		t.Fatal(err)
	}
	failures := 0
	for _, diagnostic := range applied.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			failures++
		}
		if strings.Contains(diagnostic.Detail, "private-organization-error") {
			t.Fatal("ownership rejection exposed private response diagnostics")
		}
	}
	if failures == 0 {
		t.Fatal("create accepted a preflight-known foreign organization identity")
	}
	if applied.NewState != nil && !p.decoded(t, kind, applied.NewState).IsNull() {
		var attributes map[string]tftypes.Value
		if err := p.decoded(t, kind, applied.NewState).As(&attributes); err != nil {
			t.Fatal(err)
		}
		id := attributes["id"]
		if id.IsKnown() && !id.IsNull() {
			t.Fatal("Terraform state adopted a preflight-known foreign organization identity")
		}
	}
	if posts.Load() != 1 || detailReads.Load() != 0 {
		t.Fatal("create read or adopted a preflight-known organization identity")
	}
}
