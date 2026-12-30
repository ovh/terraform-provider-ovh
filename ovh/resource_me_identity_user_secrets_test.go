package ovh

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"go.uber.org/ratelimit"
)

func TestMeIdentityUserCreatePasswordPrivacy(t *testing.T) {
	for _, tc := range []struct{ field, level, password string }{
		{"password_wo", "DEBUG", "secret-marker-1"},
		{"password_wo", "TRACE", "secret-marker-2\"\\\n<&"},
		{"password", "DEBUG", "secret-marker-3"},
	} {
		t.Run(tc.field+"_"+tc.level, func(t *testing.T) {
			t.Setenv("TF_LOG", tc.level)
			var logs bytes.Buffer
			old := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(old)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet && r.URL.Path == "/control" {
					fmt.Fprint(w, `{"message":"unrelated-response"}`)
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/me/identity/user" || r.Header.Get("X-Test") != "present" {
					t.Error("unexpected request or missing custom header")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var body MeIdentityUserCreateOpts
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Password != tc.password {
					t.Error("server did not receive the original password")
				}
				w.Header().Set("X-Ovh-QueryID", "query-123")
				w.WriteHeader(http.StatusBadRequest)
				encoded, err := json.Marshal(body)
				if err != nil {
					t.Error(err)
					return
				}
				detail := "invalid input: " + body.Password + " repeated: " + body.Password + " payload: " + string(encoded)
				if err := json.NewEncoder(w).Encode(map[string]string{"message": detail}); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			cfg := Config{Endpoint: server.URL, AccessToken: "fixture", ApiRateLimit: ratelimit.NewUnlimited(), HttpHeaders: map[string]string{"X-Test": "present"}}
			if err := cfg.load(); err != nil {
				t.Fatal(err)
			}
			diff := &terraform.InstanceDiff{
				RawConfig: cty.ObjectVal(map[string]cty.Value{"password_wo": cty.NullVal(cty.String)}),
				Attributes: map[string]*terraform.ResourceAttrDiff{
					"login": {New: "user"}, "email": {New: "user@example.com"},
				},
			}
			if tc.field == "password" {
				diff.Attributes["password"] = &terraform.ResourceAttrDiff{New: tc.password}
			} else {
				diff.RawConfig = cty.ObjectVal(map[string]cty.Value{"password_wo": cty.StringVal(tc.password)})
			}
			_, diags := resourceMeIdentityUser().Apply(t.Context(), nil, diff, &cfg)
			if !diags.HasError() {
				t.Fatal("expected API rejection")
			}
			message := diags[0].Summary + diags[0].Detail
			if strings.Contains(message, "secret-marker-") {
				t.Error("password leaked in creation diagnostic")
			}
			if !strings.Contains(message, "400") || !strings.Contains(message, "query-123") || !strings.Contains(message, "invalid input") {
				t.Error("missing API error context")
			}
			if err := cfg.OVHClient.Get("/control", nil); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(logs.String(), "secret-marker-") {
				t.Error("password leaked in HTTP logs")
			}
			if !strings.Contains(logs.String(), "unrelated-response") {
				t.Error("other HTTP responses should still be logged")
			}
		})
	}
}
