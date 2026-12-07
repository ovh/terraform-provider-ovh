package ovh

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
	"go.uber.org/ratelimit"
)

func TestVrackServicesBGPPlanOptionChanges(t *testing.T) {
	option := func(planCode, duration, pricingMode ovhtypes.TfStringValue) PlanOptionValue {
		return PlanOptionValue{PlanCode: planCode, Duration: duration, PricingMode: pricingMode}
	}
	known := ovhtypes.NewTfStringValue
	unknown := ovhtypes.TfStringValue{StringValue: basetypes.NewStringUnknown()}

	state := option(known("bgp-beta-vrack-services"), known("P1M"), known("default"))

	testCases := map[string]struct {
		plan     PlanOptionValue
		expected []string
	}{
		"same option": {
			plan: option(known("bgp-beta-vrack-services"), known("P1M"), known("default")),
		},
		"another plan code": {
			plan:     option(known("bgp-beta-vrack-services-eu"), known("P1M"), known("default")),
			expected: []string{"plan_code"},
		},
		"another duration and pricing mode": {
			plan:     option(known("bgp-beta-vrack-services"), known("P1Y"), known("upfront12")),
			expected: []string{"duration", "pricing_mode"},
		},
		"value unknown at plan time": {
			plan: option(unknown, known("P1M"), known("default")),
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			changes := bgpPlanOptionChanges(state, tc.plan)
			if !reflect.DeepEqual(changes, tc.expected) {
				t.Fatalf("expected changes %v, got %v", tc.expected, changes)
			}
		})
	}
}

func TestWaitForVrackServicesBGP(t *testing.T) {
	const apiPath = "/v2/vrackServices/resource/vrs-test"

	type response struct {
		status int
		body   string
	}

	testCases := map[string]struct {
		// Responses served in order, the last one is repeated
		responses     []response
		expectedError string
		expectedCalls int32
	}{
		"BGP option delivered": {
			responses: []response{
				{http.StatusOK, `{"resourceStatus":"UPDATING","currentState":{"bgp":null}}`},
				{http.StatusOK, `{"resourceStatus":"UPDATING","currentState":{"bgp":{"id":"bgp-test"}}}`},
				{http.StatusOK, `{"resourceStatus":"READY","currentState":{"bgp":{"id":"bgp-test"}}}`},
			},
			expectedCalls: 3,
		},
		"resource in ERROR without BGP": {
			responses: []response{
				{http.StatusOK, `{"resourceStatus":"ERROR","currentState":{"bgp":null}}`},
			},
			expectedError: "resource is in status ERROR",
			expectedCalls: 1,
		},
		"resource in ERROR once the BGP is delivered": {
			responses: []response{
				{http.StatusOK, `{"resourceStatus":"UPDATING","currentState":{"bgp":{"id":"bgp-test"}}}`},
				{http.StatusOK, `{"resourceStatus":"ERROR","currentState":{"bgp":{"id":"bgp-test"}}}`},
			},
			expectedError: "resource is in status ERROR",
			expectedCalls: 2,
		},
		"client error": {
			responses: []response{
				{http.StatusForbidden, `{"message":"This call has not been granted"}`},
			},
			expectedError: "This call has not been granted",
			expectedCalls: 1,
		},
		"rate limit and server error then delivered": {
			responses: []response{
				{http.StatusTooManyRequests, `{"message":"Too many requests"}`},
				{http.StatusInternalServerError, `{"message":"Internal server error"}`},
				{http.StatusOK, `{"resourceStatus":"READY","currentState":{"bgp":{"id":"bgp-test"}}}`},
			},
			// The second wait fetches the resource once more
			expectedCalls: 4,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32

			mux := http.NewServeMux()
			mux.HandleFunc("/1.0/auth/time", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, time.Now().Unix())
			})
			mux.HandleFunc(apiPath, func(w http.ResponseWriter, _ *http.Request) {
				idx := int(calls.Add(1)) - 1
				if idx >= len(tc.responses) {
					idx = len(tc.responses) - 1
				}
				w.WriteHeader(tc.responses[idx].status)
				fmt.Fprint(w, tc.responses[idx].body)
			})

			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)

			client, err := ovh.NewClient(server.URL+"/1.0", "key", "secret", "consumer")
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			config := &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			err = waitForVrackServicesBGP(ctx, config, apiPath)
			switch {
			case tc.expectedError == "" && err != nil:
				t.Fatalf("unexpected error: %s", err)
			case tc.expectedError != "" && err == nil:
				t.Fatalf("expected error %q, got none", tc.expectedError)
			case tc.expectedError != "" && !strings.Contains(err.Error(), tc.expectedError):
				t.Fatalf("expected error %q, got %q", tc.expectedError, err)
			}

			if got := calls.Load(); got != tc.expectedCalls {
				t.Fatalf("expected %d calls, got %d", tc.expectedCalls, got)
			}
		})
	}
}
