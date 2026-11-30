package upbound_test

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/TrogonStack/terraform-provider-upbound/internal/upbound"
)

func TestCreateIntentPreventsUnauthorizedPUTReplay(t *testing.T) {
	for _, create := range []bool{true, false} {
		name := "update remains replayable"
		if create {
			name = "create is not replayed"
		}
		t.Run(name, func(t *testing.T) {
			var writes atomic.Int32
			client := newFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/login" {
					login(t, w, r, "session-fixture")
					return
				}
				if r.Method != http.MethodPut || r.URL.Path != "/v1/repositories/acme/provider-widget" {
					t.Error("unexpected repository mutation")
				}
				if writes.Add(1) == 1 {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})
			ctx := t.Context()
			if create {
				ctx = upbound.WithCreateIntent(ctx)
			}
			err := client.PutRepository(ctx, "acme", "provider-widget", true, true)
			if create {
				if err == nil || writes.Load() != 1 {
					t.Fatal("PUT-based creation was retried after an authentication failure")
				}
			} else if err != nil || writes.Load() != 2 {
				t.Fatal("idempotent PUT update lost its bounded authentication retry")
			}
		})
	}
}
