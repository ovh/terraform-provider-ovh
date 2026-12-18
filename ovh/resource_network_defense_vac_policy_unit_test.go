package ovh

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

func TestVacPolicyTargetSpecToUpdateSendsEnabled(t *testing.T) {
	spec := VacPolicyTargetSpecValue{Enabled: ovhtypes.NewTfBoolValue(false)}

	body, err := json.Marshal(spec.ToUpdate())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"enabled":false`) {
		t.Errorf("expected enabled=false in the PUT body, got %s", body)
	}
}

func testVacTargets(cidrs ...string) ovhtypes.TfListNestedValue[VacPolicyTargetSpecTargetsValue] {
	ctx := context.Background()
	elems := make([]attr.Value, 0, len(cidrs))
	for _, c := range cidrs {
		prefix := NewVacPolicyTargetSpecTargetsPrefixValueMust(
			VacPolicyTargetSpecTargetsPrefixValue{}.AttributeTypes(ctx),
			map[string]attr.Value{"cidr": ovhtypes.NewTfStringValue(c)},
		)
		elems = append(elems, NewVacPolicyTargetSpecTargetsValueMust(
			VacPolicyTargetSpecTargetsValue{}.AttributeTypes(ctx),
			map[string]attr.Value{"prefix": prefix},
		))
	}
	return ovhtypes.TfListNestedValue[VacPolicyTargetSpecTargetsValue]{
		ListValue: basetypes.NewListValueMust(VacPolicyTargetSpecTargetsValue{}.Type(ctx), elems),
	}
}

func testVacCidrs(v ovhtypes.TfListNestedValue[VacPolicyTargetSpecTargetsValue]) []string {
	var out []string
	for _, e := range v.Elements() {
		out = append(out, e.(VacPolicyTargetSpecTargetsValue).Prefix.Cidr.ValueString())
	}
	return out
}

// The API returns targets sorted by a random UUID, so the provider puts them back in the prior order.
func TestVacPolicyOrderTargetsLike(t *testing.T) {
	cases := []struct {
		name       string
		api, prior []string
		want       []string
	}{
		{"reordered", []string{"198.51.100.0/24", "192.0.2.0/24"}, []string{"192.0.2.0/24", "198.51.100.0/24"}, []string{"192.0.2.0/24", "198.51.100.0/24"}},
		{"non canonical cidr keeps the prior spelling", []string{"192.0.2.0/24"}, []string{"192.0.2.1/24"}, []string{"192.0.2.1/24"}},
		{"target only in API goes last", []string{"203.0.113.0/24", "192.0.2.0/24"}, []string{"192.0.2.0/24"}, []string{"192.0.2.0/24", "203.0.113.0/24"}},
		{"target only in prior is dropped", []string{"192.0.2.0/24"}, []string{"198.51.100.0/24", "192.0.2.0/24"}, []string{"192.0.2.0/24"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := VacPolicyTargetSpecValue{Targets: testVacTargets(tc.api...)}
			vacPolicyOrderTargetsLike(&got, VacPolicyTargetSpecValue{Targets: testVacTargets(tc.prior...)})
			if cidrs := testVacCidrs(got.Targets); !reflect.DeepEqual(cidrs, tc.want) {
				t.Errorf("got %v, want %v", cidrs, tc.want)
			}
		})
	}
}

// On import there is no prior order, so the targets are sorted by canonical CIDR.
func TestVacPolicyOrderTargetsLikeSortsWithoutPrior(t *testing.T) {
	got := VacPolicyTargetSpecValue{Targets: testVacTargets("198.51.100.0/24", "192.0.2.0/24", "203.0.113.0/24")}
	vacPolicyOrderTargetsLike(&got, VacPolicyTargetSpecValue{Targets: ovhtypes.TfListNestedValue[VacPolicyTargetSpecTargetsValue]{
		ListValue: basetypes.NewListNull(VacPolicyTargetSpecTargetsValue{}.Type(context.Background())),
	}})
	want := []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"}
	if cidrs := testVacCidrs(got.Targets); !reflect.DeepEqual(cidrs, want) {
		t.Errorf("got %v, want %v", cidrs, want)
	}
}
