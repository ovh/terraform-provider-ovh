package ovh

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// A DHCP association written without its uuid or its ip is rejected when the configuration is
// validated, before any plan or apply.
func TestVrackServicesDhcpAssociationValidation(t *testing.T) {
	const summary = "Missing attribute in the dedicated server interface association"

	testCases := map[string]struct {
		serviceRange string
		// last step of the attribute paths expected in error
		expected []string
	}{
		"dhcp omitted": {
			serviceRange: ``,
		},
		"associations omitted": {
			serviceRange: `, "dhcp": {"display_name": "my-netboot"}`,
		},
		"no association": {
			serviceRange: `, "dhcp": {"dedicated_server_interface_associations": []}`,
		},
		"uuid and ip": {
			serviceRange: `, "dhcp": {"dedicated_server_interface_associations": [
				{"uuid": "8d8ff4b1-0b1c-4d43-8b2f-0d6e4c3a7f10", "ip": "10.0.0.10"}
			]}`,
		},
		"ip missing": {
			serviceRange: `, "dhcp": {"dedicated_server_interface_associations": [
				{"uuid": "8d8ff4b1-0b1c-4d43-8b2f-0d6e4c3a7f10"}
			]}`,
			expected: []string{"ip"},
		},
		"uuid missing in the second association": {
			serviceRange: `, "dhcp": {"dedicated_server_interface_associations": [
				{"uuid": "8d8ff4b1-0b1c-4d43-8b2f-0d6e4c3a7f10", "ip": "10.0.0.10"},
				{"ip": "10.0.0.11"}
			]}`,
			expected: []string{"uuid"},
		},
		"uuid and ip missing": {
			serviceRange: `, "dhcp": {"dedicated_server_interface_associations": [{}]}`,
			expected:     []string{"ip", "uuid"},
		},
	}

	ctx := context.Background()
	server := providerserver.NewProtocol6(&OvhProvider{})()

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			config := fmt.Sprintf(`{
				"ovh_subsidiary": "FR",
				"target_spec": {
					"subnets": [{"az": "eu-west-lim-a", "cidr": "10.0.0.0/24"}],
					"services": {
						"service_range": [
							{"cidr": "10.0.0.0/29", "subnet_cidr": "10.0.0.0/24", "service_endpoints": []%s}
						]
					}
				}
			}`, tc.serviceRange)

			resp, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
				TypeName: "ovh_vrackservices",
				Config:   &tfprotov6.DynamicValue{JSON: []byte(config)},
			})
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			var actual []string
			for _, diagnostic := range resp.Diagnostics {
				if diagnostic.Summary != summary {
					t.Fatalf("unexpected diagnostic: %s: %s", diagnostic.Summary, diagnostic.Detail)
				}

				attributePath := diagnostic.Attribute.String()
				if !strings.Contains(attributePath, "dedicated_server_interface_associations") {
					t.Fatalf("unexpected attribute path: %s", attributePath)
				}

				steps := diagnostic.Attribute.Steps()
				actual = append(actual, fmt.Sprint(steps[len(steps)-1]))
			}

			// The attributes of an association are validated in no particular order
			sort.Strings(actual)
			if strings.Join(actual, ",") != strings.Join(tc.expected, ",") {
				t.Fatalf("expected errors on %v, got %v", tc.expected, actual)
			}
		})
	}
}
