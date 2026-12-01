package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type humanProtocolProvider struct{ resourceProtocolProvider }

func (humanProtocolProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{newOrganizationMemberResource, newTeamMemberResource}
}

func newHumanProtocol(t *testing.T, endpoint string) resourceProtocol {
	t.Helper()
	token := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256"}`)) + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"fixture-identity"}`)) + ".fixture-signature"
	client, err := upbound.NewClient(upbound.Config{Token: token, Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	server, err := providerserver.NewProtocol6WithError(humanProtocolProvider{resourceProtocolProvider{Provider: New("test")(), client: client}})()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, schemas.Diagnostics)
	config, err := tfprotov6.NewDynamicValue(schemas.Provider.ValueType(), tftypes.NewValue(schemas.Provider.ValueType(), map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(t.Context(), &tfprotov6.ConfigureProviderRequest{Config: &config})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, configured.Diagnostics)
	return resourceProtocol{server: server, schemas: schemas}
}

type humanFixture struct {
	mu                     sync.Mutex
	organization, team     map[int64]string
	writes                 int
	denied                 bool
	invalidResponse        bool
	malformedWriteResponse bool
	writeResponse          string
	writeStatus            int
}

func newHumanFixture() *humanFixture {
	return &humanFixture{organization: map[int64]string{42: "owner", 43: "owner"}, team: map[int64]string{42: "member", 43: "owner"}}
}
func (f *humanFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/v1/login" {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "fixture-session", Path: "/"})
		_, _ = w.Write([]byte(`{}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if f.denied && r.Method == http.MethodGet {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("private-membership-sentinel"))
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
	members, field, base := f.organization, "permission", "/v1/organizations/7/members"
	if strings.Contains(r.URL.Path, "/teams/") {
		members, field, base = f.team, "teamPermission", "/v1/teams/team-fixture/members"
	}
	if r.URL.Path == base {
		if f.invalidResponse {
			_, _ = w.Write([]byte(`null`))
			return
		}
		values := []map[string]any{}
		for id, role := range members {
			values = append(values, map[string]any{"user": map[string]any{"id": id, "email": "private-email-sentinel"}, field: role})
		}
		_ = json.NewEncoder(w).Encode(values)
		return
	}
	user, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, base+"/"), 10, 64)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodDelete {
		delete(members, user)
		f.writes++
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPut {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Permission string `json:"permission"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.writeStatus != 0 {
		w.WriteHeader(f.writeStatus)
		_, _ = w.Write([]byte("private-write-failure"))
		return
	}
	members[user] = body.Permission
	f.writes++
	if f.writeResponse != "" {
		_, _ = w.Write([]byte(f.writeResponse))
		return
	}
	if f.malformedWriteResponse {
		_, _ = w.Write([]byte(`invalid-json`))
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": user}, field: body.Permission})
}

func humanConfig(team bool, role string) map[string]any {
	v := map[string]any{"organization": "widgets", "user_id": int64(42), "role": role}
	if team {
		v["team_id"] = "team-fixture"
	}
	return v
}
func humanName(team bool) string {
	if team {
		return "upbound_team_member"
	}
	return "upbound_organization_member"
}
func humanImportID(team bool) string {
	if team {
		return "widgets/team-fixture/42"
	}
	return "widgets/42"
}
func importHuman(t *testing.T, p resourceProtocol, team bool) *tfprotov6.DynamicValue {
	t.Helper()
	name := humanName(team)
	r, err := p.server.ImportResourceState(t.Context(), &tfprotov6.ImportResourceStateRequest{TypeName: name, ID: humanImportID(team)})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, r.Diagnostics)
	if len(r.ImportedResources) != 1 {
		t.Fatal("membership import omitted resource")
	}
	return p.read(t, name, r.ImportedResources[0].State)
}

func TestHumanMembershipProtocolImportDriftAndDelete(t *testing.T) {
	for _, team := range []bool{false, true} {
		t.Run(humanName(team), func(t *testing.T) {
			fixture := newHumanFixture()
			endpoint := httptest.NewServer(fixture)
			defer endpoint.Close()
			p := newHumanProtocol(t, endpoint.URL)
			name := humanName(team)
			state := importHuman(t, p, team)
			fixture.mu.Lock()
			writes := fixture.writes
			fixture.mu.Unlock()
			if writes != 0 {
				t.Fatal("import mutated membership")
			}
			for _, attr := range p.schemas.ResourceSchemas[name].Block.Attributes {
				if strings.Contains(attr.Name, "email") {
					t.Fatal("email exposed in state")
				}
			}
			role := "owner"
			if team {
				role = "member"
			}
			config := p.value(t, name, humanConfig(team, role))
			plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: name, PriorState: state, Config: config, ProposedNewState: state})
			if err != nil {
				t.Fatal(err)
			}
			requireProtocolDiagnostics(t, plan.Diagnostics)
			p.requireEqualState(t, name, state, plan.PlannedState)
			fixture.mu.Lock()
			if team {
				fixture.team[42] = "owner"
			} else {
				fixture.organization[42] = "member"
			}
			fixture.mu.Unlock()
			drift := p.read(t, name, state)
			if p.decoded(t, name, state).Equal(p.decoded(t, name, drift)) {
				t.Fatal("membership drift hidden")
			}
			proposed := humanConfig(team, role)
			proposed["id"] = humanImportID(team)
			repaired := p.apply(t, name, drift, config, p.value(t, name, proposed))
			p.requireEqualState(t, name, state, repaired)
			absent := p.value(t, name, nil)
			deleted := p.apply(t, name, repaired, absent, absent)
			if !p.decoded(t, name, deleted).IsNull() {
				t.Fatal("destroy kept membership state")
			}
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if fixture.organization[43] != "owner" || fixture.team[43] != "owner" {
				t.Fatal("unrelated membership changed")
			}
		})
	}
}

func TestHumanMembershipProtocolReadFailuresAndAbsence(t *testing.T) {
	for _, team := range []bool{false, true} {
		t.Run(humanName(team), func(t *testing.T) {
			f := newHumanFixture()
			s := httptest.NewServer(f)
			defer s.Close()
			p := newHumanProtocol(t, s.URL)
			name := humanName(team)
			state := importHuman(t, p, team)
			f.mu.Lock()
			f.denied = true
			f.mu.Unlock()
			r, err := p.server.ReadResource(t.Context(), &tfprotov6.ReadResourceRequest{TypeName: name, CurrentState: state})
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Diagnostics) == 0 {
				t.Fatal("denied read omitted diagnostics")
			}
			for _, d := range r.Diagnostics {
				if strings.Contains(d.Detail, "private-") {
					t.Fatal("private response leaked")
				}
			}
			p.requireEqualState(t, name, state, r.NewState)
			f.mu.Lock()
			f.denied = false
			if team {
				delete(f.team, 42)
			} else {
				delete(f.organization, 42)
			}
			f.mu.Unlock()
			absent := p.read(t, name, state)
			if !p.decoded(t, name, absent).IsNull() {
				t.Fatal("confirmed membership absence retained state")
			}
		})
	}
}

func TestHumanMembershipProtocolCreateOwnership(t *testing.T) {
	for _, team := range []bool{false, true} {
		t.Run(humanName(team), func(t *testing.T) {
			f := newHumanFixture()
			s := httptest.NewServer(f)
			defer s.Close()
			p := newHumanProtocol(t, s.URL)
			name := humanName(team)
			config := humanConfig(team, "member")
			proposed := humanConfig(team, "member")
			proposed["id"] = tftypes.UnknownValue
			plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), ProposedNewState: p.value(t, name, proposed)})
			if err != nil {
				t.Fatal(err)
			}
			requireProtocolDiagnostics(t, plan.Diagnostics)
			result, err := p.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), PlannedState: plan.PlannedState})
			if err != nil {
				t.Fatal(err)
			}
			var details strings.Builder
			for _, d := range result.Diagnostics {
				fmt.Fprint(&details, d.Summary, " ", d.Detail)
			}
			if !strings.Contains(strings.ToLower(details.String()), "import") {
				t.Fatal("existing membership was not protected by explicit import")
			}
			f.mu.Lock()
			if f.writes != 0 {
				t.Fatal("create adopted existing membership")
			}
			if team {
				delete(f.team, 42)
			}
			f.mu.Unlock()
			if team {
				created := p.apply(t, name, p.value(t, name, nil), p.value(t, name, config), p.value(t, name, proposed))
				p.requireEqualState(t, name, created, p.read(t, name, created))
			}
		})
	}
}

func TestHumanMembershipProtocolValidatesIdentityAndPermission(t *testing.T) {
	f := newHumanFixture()
	s := httptest.NewServer(f)
	defer s.Close()
	p := newHumanProtocol(t, s.URL)
	for _, team := range []bool{false, true} {
		name := humanName(team)
		for _, attribute := range []string{"user_id", "role"} {
			config := humanConfig(team, "member")
			if attribute == "user_id" {
				config[attribute] = int64(0)
			} else {
				config[attribute] = "admin"
			}
			r, err := p.server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{TypeName: name, Config: p.value(t, name, config)})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, d := range r.Diagnostics {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					found = true
				}
			}
			if !found {
				t.Fatal("invalid membership configuration accepted")
			}
		}
		for _, id := range []string{"widgets/0", "widgets/-1", "widgets/042", "widgets/team-fixture/0", "widgets/team-fixture/42/extra", "widgets/../42"} {
			r, err := p.server.ImportResourceState(t.Context(), &tfprotov6.ImportResourceStateRequest{TypeName: name, ID: id})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, d := range r.Diagnostics {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					found = true
				}
			}
			if !found {
				t.Fatal("invalid membership import accepted")
			}
		}
		initial := humanConfig(team, "member")
		initial["id"] = humanImportID(team)
		proposed := humanConfig(team, "member")
		proposed["id"] = humanImportID(team)
		proposed["user_id"] = int64(44)
		config := humanConfig(team, "member")
		config["user_id"] = int64(44)
		r, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, initial), Config: p.value(t, name, config), ProposedNewState: p.value(t, name, proposed)})
		if err != nil {
			t.Fatal(err)
		}
		requireProtocolDiagnostics(t, r.Diagnostics)
		if len(r.RequiresReplace) == 0 {
			t.Fatal("membership identity change did not require replacement")
		}
	}
}

func TestHumanMembershipProtocolRetainsIdentityAfterSuccessfulMalformedCreate(t *testing.T) {
	f := newHumanFixture()
	delete(f.team, 42)
	f.malformedWriteResponse = true
	s := httptest.NewServer(f)
	defer s.Close()
	p := newHumanProtocol(t, s.URL)
	name := "upbound_team_member"
	config := humanConfig(true, "member")
	proposed := humanConfig(true, "member")
	proposed["id"] = tftypes.UnknownValue
	plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), ProposedNewState: p.value(t, name, proposed)})
	if err != nil {
		t.Fatal(err)
	}
	requireProtocolDiagnostics(t, plan.Diagnostics)
	result, err := p.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), PlannedState: plan.PlannedState})
	if err != nil {
		t.Fatal(err)
	}
	failed := false
	for _, d := range result.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			failed = true
		}
	}
	if !failed {
		t.Fatal("malformed successful response was accepted")
	}
	state := p.decoded(t, name, result.NewState)
	if state.IsNull() {
		t.Fatal("successfully created membership lost its recoverable identity")
	}
	var values map[string]tftypes.Value
	if err := state.As(&values); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := values["id"].As(&id); err != nil || id != humanImportID(true) {
		t.Fatal("successful mutation did not retain canonical identity")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writes != 1 || f.team[42] != "member" {
		t.Fatal("fixture did not prove one successful remote mutation")
	}
}

func TestHumanMembershipProtocolSuccessfulMismatchedCreateRetainsIdentity(t *testing.T) {
	for _, body := range []string{`{"user":{"id":99},"teamPermission":"member"}`, `{"user":{"id":42},"teamPermission":"owner"}`} {
		t.Run(body, func(t *testing.T) {
			f := newHumanFixture()
			delete(f.team, 42)
			f.writeResponse = body
			s := httptest.NewServer(f)
			defer s.Close()
			p := newHumanProtocol(t, s.URL)
			name := "upbound_team_member"
			config := humanConfig(true, "member")
			proposed := humanConfig(true, "member")
			proposed["id"] = tftypes.UnknownValue
			plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), ProposedNewState: p.value(t, name, proposed)})
			if err != nil {
				t.Fatal(err)
			}
			requireProtocolDiagnostics(t, plan.Diagnostics)
			result, err := p.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), PlannedState: plan.PlannedState})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Diagnostics) == 0 || p.decoded(t, name, result.NewState).IsNull() {
				t.Fatal("successful mismatched membership mutation lost recoverable identity")
			}
		})
	}
}

func TestHumanMembershipProtocolFailedCreateDoesNotAdopt(t *testing.T) {
	for _, deniedPreflight := range []bool{false, true} {
		t.Run(fmt.Sprint(deniedPreflight), func(t *testing.T) {
			f := newHumanFixture()
			delete(f.team, 42)
			f.denied = deniedPreflight
			if !deniedPreflight {
				f.writeStatus = http.StatusForbidden
			}
			s := httptest.NewServer(f)
			defer s.Close()
			p := newHumanProtocol(t, s.URL)
			name := "upbound_team_member"
			config := humanConfig(true, "member")
			proposed := humanConfig(true, "member")
			proposed["id"] = tftypes.UnknownValue
			plan, err := p.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), ProposedNewState: p.value(t, name, proposed)})
			if err != nil {
				t.Fatal(err)
			}
			requireProtocolDiagnostics(t, plan.Diagnostics)
			result, err := p.server.ApplyResourceChange(t.Context(), &tfprotov6.ApplyResourceChangeRequest{TypeName: name, PriorState: p.value(t, name, nil), Config: p.value(t, name, config), PlannedState: plan.PlannedState})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Diagnostics) == 0 {
				t.Fatal("failed membership creation omitted diagnostic")
			}
			if result.NewState != nil && !p.decoded(t, name, result.NewState).IsNull() {
				t.Fatal("failed create adopted membership state")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.writes != 0 {
				t.Fatal("failed create changed relation")
			}
		})
	}
}
