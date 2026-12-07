package ovh

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func TestVrackServicesStateUpgradeV0(t *testing.T) {
	testCases := map[string]struct {
		// State saved with the schema version 0
		state string
		// State expected with the current schema, an omitted attribute is null
		expected string
	}{
		"service ranges and service endpoints of the subnets": {
			state: `{
				"id": "vrs-test",
				"checksum": "abc",
				"resource_status": "READY",
				"ovh_subsidiary": "FR",
				"plan": [{"plan_code": "vrack-services", "duration": "P1M", "pricing_mode": "default", "quantity": 1}],
				"target_spec": {
					"subnets": [
						{
							"cidr": "192.168.0.0/24",
							"display_name": "first",
							"vlan": 30,
							"service_range": {"cidr": "192.168.0.0/29"},
							"service_endpoints": [{"managed_service_urn": "urn:v1:eu:resource:storageNetApp:examples-00e1"}]
						},
						{
							"cidr": "10.0.0.0/24",
							"display_name": null,
							"vlan": null,
							"service_range": {"cidr": "10.0.0.0/28"},
							"service_endpoints": []
						}
					]
				},
				"current_state": {
					"product_status": "ACTIVE",
					"region": "eu-west-lim",
					"subnets": [
						{
							"cidr": "192.168.0.0/24",
							"display_name": "first",
							"vlan": 30,
							"service_range": {"cidr": "192.168.0.0/29", "remaining_ips": 2, "reserved_ips": 5, "used_ips": 1},
							"service_endpoints": [
								{
									"managed_service_urn": "urn:v1:eu:resource:storageNetApp:examples-00e1",
									"endpoints": [{"description": "NFS", "ip": "192.168.0.1"}]
								}
							]
						},
						{
							"cidr": "10.0.0.0/24",
							"display_name": null,
							"vlan": null,
							"service_range": {"cidr": "10.0.0.0/28", "remaining_ips": 11, "reserved_ips": 5, "used_ips": 0},
							"service_endpoints": []
						}
					]
				}
			}`,
			expected: `{
				"id": "vrs-test",
				"checksum": "abc",
				"resource_status": "READY",
				"ovh_subsidiary": "FR",
				"plan": [{"plan_code": "vrack-services", "duration": "P1M", "pricing_mode": "default", "quantity": 1}],
				"target_spec": {
					"subnets": [
						{"cidr": "192.168.0.0/24", "display_name": "first", "vlan": 30},
						{"cidr": "10.0.0.0/24"}
					],
					"services": {
						"service_range": [
							{
								"cidr": "192.168.0.0/29",
								"subnet_cidr": "192.168.0.0/24",
								"service_endpoints": [{"managed_service_urn": "urn:v1:eu:resource:storageNetApp:examples-00e1"}]
							},
							{"cidr": "10.0.0.0/28", "subnet_cidr": "10.0.0.0/24", "service_endpoints": []}
						]
					}
				},
				"current_state": {
					"region": "eu-west-lim",
					"subnets": [
						{"cidr": "192.168.0.0/24", "display_name": "first", "vlan": 30},
						{"cidr": "10.0.0.0/24"}
					],
					"services": {
						"service_range": [
							{
								"cidr": "192.168.0.0/29",
								"subnet_cidr": "192.168.0.0/24",
								"remaining_ips": 2,
								"reserved_ips": 5,
								"used_ips": 1,
								"service_endpoints": [
									{
										"managed_service_urn": "urn:v1:eu:resource:storageNetApp:examples-00e1",
										"endpoints": [{"description": "NFS", "ip": "192.168.0.1"}]
									}
								]
							},
							{
								"cidr": "10.0.0.0/28",
								"subnet_cidr": "10.0.0.0/24",
								"remaining_ips": 11,
								"reserved_ips": 5,
								"used_ips": 0,
								"service_endpoints": []
							}
						]
					}
				}
			}`,
		},
		"no subnet": {
			state: `{
				"id": "vrs-test",
				"target_spec": {"subnets": []},
				"current_state": {"product_status": "DRAFT", "region": "eu-west-lim", "subnets": []}
			}`,
			expected: `{
				"id": "vrs-test",
				"target_spec": {"subnets": []},
				"current_state": {"region": "eu-west-lim", "subnets": []}
			}`,
		},
		"service ranges already out of the subnets": {
			state: `{
				"id": "vrs-test",
				"target_spec": {
					"subnets": [{"az": "eu-west-lim-a", "cidr": "192.168.0.0/24"}],
					"services": {
						"service_range": [{"cidr": "192.168.0.0/29", "subnet_cidr": "192.168.0.0/24", "service_endpoints": []}]
					}
				}
			}`,
			expected: `{
				"id": "vrs-test",
				"target_spec": {
					"subnets": [{"az": "eu-west-lim-a", "cidr": "192.168.0.0/24"}],
					"services": {
						"service_range": [{"cidr": "192.168.0.0/29", "subnet_cidr": "192.168.0.0/24", "service_endpoints": []}]
					}
				}
			}`,
		},
	}

	ctx := context.Background()
	resourceSchema := VrackServicesResourceSchema(ctx)
	stateType := resourceSchema.Type().TerraformType(ctx)
	server := providerserver.NewProtocol6(&OvhProvider{})()

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			resp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
				TypeName: "ovh_vrackservices",
				Version:  0,
				RawState: &tfprotov6.RawState{JSON: []byte(tc.state)},
			})
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			for _, diagnostic := range resp.Diagnostics {
				t.Fatalf("unexpected diagnostic: %s: %s", diagnostic.Summary, diagnostic.Detail)
			}

			upgraded, err := resp.UpgradedState.Unmarshal(stateType)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			expectedState := tfprotov6.RawState{JSON: []byte(tc.expected)}
			expected, err := expectedState.Unmarshal(stateType)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			diffs, err := expected.Diff(upgraded)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if len(diffs) > 0 {
				t.Fatalf("unexpected upgraded state, differences with the expected one: %v", diffs)
			}

			// The resource must be able to read the upgraded state
			var model VrackServicesModel
			state := tfsdk.State{Schema: resourceSchema, Raw: upgraded}
			if diags := state.Get(ctx, &model); diags.HasError() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}
