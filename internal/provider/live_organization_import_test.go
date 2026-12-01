package provider

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestLive_ExistingOrganizationImportRead(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to permit live read-only import verification")
	}
	organization := os.Getenv("UPBOUND_LIVE_ORGANIZATION")
	organizationID := os.Getenv("UPBOUND_LIVE_ORGANIZATION_ID")
	userID := os.Getenv("UPBOUND_LIVE_USER_ID")
	for _, value := range []string{organization, organizationID, userID, os.Getenv("UPBOUND_TOKEN")} {
		if strings.TrimSpace(value) == "" {
			t.Fatal("TF_ACC=1 requires management UPBOUND_TOKEN and explicit UPBOUND_LIVE_ORGANIZATION/ORGANIZATION_ID/USER_ID for read-only verification")
		}
	}
	for _, value := range []string{organization, organizationID, userID} {
		if value != strings.TrimSpace(value) {
			t.Fatal("live read-only targets must be explicit without surrounding whitespace")
		}
	}
	numericUserID, err := strconv.ParseInt(userID, 10, 64)
	if err != nil || numericUserID <= 0 {
		t.Fatal("live read-only user identity must be positive")
	}
	numericOrgID, err := strconv.ParseInt(organizationID, 10, 64)
	if err != nil || numericOrgID <= 0 {
		t.Fatal("live read-only organization identity must be positive")
	}
	if endpoint := os.Getenv("UPBOUND_ENDPOINT"); endpoint != "" && endpoint != upbound.DefaultEndpoint {
		t.Fatal("live read-only verification requires the default management endpoint")
	}
	protocol := existingAccessProtocol(t)
	cases := []struct{ kind, importID string }{
		{"upbound_organization", organizationID},
		{"upbound_organization_member", organization + "/" + userID},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			imported, err := protocol.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: tc.kind, ID: tc.importID})
			if err != nil {
				t.Fatal("live organization import protocol failed")
			}
			existingAccessDiagnostics(t, "organization import", imported.Diagnostics)
			if len(imported.ImportedResources) != 1 {
				t.Fatal("live organization import did not identify one object")
			}
			read, err := protocol.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: tc.kind, CurrentState: imported.ImportedResources[0].State})
			if err != nil {
				t.Fatal("live organization read protocol failed")
			}
			existingAccessDiagnostics(t, "organization read", read.Diagnostics)
			if read.NewState == nil {
				t.Fatal("live organization read returned no state")
			}
			schema := protocol.schemas.ResourceSchemas[tc.kind]
			state, err := read.NewState.Unmarshal(schema.ValueType())
			if err != nil || state.IsNull() || !state.IsKnown() {
				t.Fatal("live organization state is absent or invalid")
			}
			var values map[string]tftypes.Value
			if err := state.As(&values); err != nil {
				t.Fatal("live organization state cannot be decoded")
			}
			if existingAccessString(t, values, "id") != tc.importID {
				t.Fatal("live import identity differs from explicit target")
			}
			if tc.kind == "upbound_organization" {
				if existingAccessString(t, values, "name") != organization {
					t.Fatal("live organization name differs from explicit target")
				}
				_ = existingAccessString(t, values, "display_name")
			} else {
				if existingAccessString(t, values, "organization") != organization {
					t.Fatal("live member organization differs from explicit target")
				}
				if !values["user_id"].Equal(tftypes.NewValue(tftypes.Number, numericUserID)) {
					t.Fatal("live member identity differs from explicit target")
				}
				role := existingAccessString(t, values, "role")
				if role != "member" && role != "owner" {
					t.Fatal("live membership has an unsupported role")
				}
			}
			t.Log("live read-only import and refresh verified")
		})
	}
}
