package ovh

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// vpsTestCatalog is an extract of GET /order/catalog/public/vps?ovhSubsidiary=FR
// (2026-11-25): plan vps-2025-model1 as served, and a plan of another range.
var vpsTestCatalog = map[string]any{
	"catalogId": 1234,
	"locale":    map[string]any{"subsidiary": "FR", "currencyCode": "EUR"},
	"plans": []any{
		map[string]any{
			"planCode": "vps-2025-model1.LZ",
			"configurations": []any{
				map[string]any{"name": "vps_datacenter", "isCustom": false, "isMandatory": true, "values": []string{"EU-WEST-LZ-AMS"}},
				map[string]any{"name": "vps_os", "isCustom": false, "isMandatory": false, "values": []string{"Debian 13"}},
			},
		},
		map[string]any{
			"planCode": "vps-2025-model1",
			"configurations": []any{
				map[string]any{"name": "infrastructure", "isCustom": false, "isMandatory": false, "values": []string{"preproduction", "production"}},
				map[string]any{"name": "region", "isCustom": false, "isMandatory": false, "values": []string{"canada", "europe"}},
				map[string]any{"name": "vps_datacenter", "isCustom": false, "isMandatory": true, "values": vpsTestCatalogDatacenters},
				map[string]any{"name": "vps_install_rtm", "isCustom": false, "isMandatory": false, "values": []string{"if_available", "no"}},
				map[string]any{"name": "vps_os", "isCustom": false, "isMandatory": false, "values": vpsTestCatalogImages},
			},
			"addonFamilies": vpsTestCatalogAddonFamilies,
		},
	},
}

// vpsTestCatalogImages is the vps_os configuration of plan vps-2025-model1
// (FR, 2026-11-25), shortened.
var vpsTestCatalogImages = []string{"AlmaLinux 9", "Debian 12", "Debian 13", "Ubuntu 24.04", "Windows Server 2025 Standard (Desktop)"}

// vpsTestCatalogAddonFamilies is the addonFamilies of plan vps-2025-model1
// (FR, 2026-11-27), the cpanel family shortened, plus a mandatory storage
// family as the vps-2027 plans have one. os, automatedBackup and storage are
// mandatory.
var vpsTestCatalogAddonFamilies = []any{
	map[string]any{"name": "cpanel", "exclusive": true, "mandatory": false, "addons": []string{"option-cpanel-200", "option-cpanel-30"}, "default": nil},
	map[string]any{"name": "os", "exclusive": true, "mandatory": true, "addons": []string{"option-linux", "option-windows-2025-model1"}, "default": nil},
	map[string]any{"name": "plesk", "exclusive": true, "mandatory": false, "addons": []string{"option-plesk-webadmin", "option-plesk-webhost", "option-plesk-webpro"}, "default": nil},
	map[string]any{"name": "automatedBackup", "exclusive": true, "mandatory": true, "addons": []string{"option-auto-backup-2025-1-model1", "option-auto-backup-2025-7-model1"}, "default": nil},
	map[string]any{"name": "additionalDisk", "exclusive": true, "mandatory": false, "addons": []string{
		"option-additional-disk-2025-10000g", "option-additional-disk-2025-1000g", "option-additional-disk-2025-5000g", "option-additional-disk-2025-100g",
		"option-additional-disk-2025-200g", "option-additional-disk-2025-500g", "option-additional-disk-2025-50g",
	}, "default": nil},
	map[string]any{"name": "snapshot", "exclusive": true, "mandatory": false, "addons": []string{"option-snapshot-2025-model1"}, "default": nil},
	map[string]any{"name": "storage", "exclusive": true, "mandatory": true, "addons": []string{"option-storage-local-2025-model1"}, "default": nil},
}

// vpsTestMandatoryOptions is one option of each mandatory family of
// vpsTestCatalogAddonFamilies but os: the options the test orders take.
var vpsTestMandatoryOptions = []string{"option-auto-backup-2025-1-model1", "option-storage-local-2025-model1"}

// vpsTestCatalogOptions is the plan codes of vpsTestCatalogAddonFamilies, in
// their order.
var vpsTestCatalogOptions = []string{
	"option-cpanel-200", "option-cpanel-30",
	"option-linux", "option-windows-2025-model1",
	"option-plesk-webadmin", "option-plesk-webhost", "option-plesk-webpro",
	"option-auto-backup-2025-1-model1", "option-auto-backup-2025-7-model1",
	"option-additional-disk-2025-10000g", "option-additional-disk-2025-1000g", "option-additional-disk-2025-5000g", "option-additional-disk-2025-100g",
	"option-additional-disk-2025-200g", "option-additional-disk-2025-500g", "option-additional-disk-2025-50g",
	"option-snapshot-2025-model1",
	"option-storage-local-2025-model1",
}

func TestVPSOrderOfferFor(t *testing.T) {
	api := newVPSTestAPI()
	api.set("/1.0/order/catalog/public/vps", vpsTestCatalog)
	config := api.config(t)

	offer, err := vpsOrderOfferFor(context.Background(), config.OVHClient, "FR", "vps-2025-model1")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if !slices.Equal(offer.Datacenters, vpsTestCatalogDatacenters) {
		t.Errorf("datacenters: got %v, want %v", offer.Datacenters, vpsTestCatalogDatacenters)
	}
	if !slices.Equal(offer.Images, vpsTestCatalogImages) {
		t.Errorf("images: got %v, want %v", offer.Images, vpsTestCatalogImages)
	}
	if !slices.Equal(offer.Options, vpsTestCatalogOptions) {
		t.Errorf("options: got %v, want %v", offer.Options, vpsTestCatalogOptions)
	}
	// In the order of the catalog, every family exclusive.
	var names, mandatory []string
	for _, family := range offer.Families {
		names = append(names, family.Name)
		if family.Mandatory {
			mandatory = append(mandatory, family.Name)
		}
		if !family.Exclusive {
			t.Errorf("family %s is not exclusive", family.Name)
		}
	}
	if want := []string{"cpanel", "os", "plesk", "automatedBackup", "additionalDisk", "snapshot", "storage"}; !slices.Equal(names, want) {
		t.Errorf("families: got %v, want %v", names, want)
	}
	if want := []string{"os", "automatedBackup", "storage"}; !slices.Equal(mandatory, want) {
		t.Errorf("mandatory families: got %v, want %v", mandatory, want)
	}
	backup := offer.Families[3]
	if want := []string{"option-auto-backup-2025-1-model1", "option-auto-backup-2025-7-model1"}; !slices.Equal(backup.Options, want) {
		t.Errorf("options of %s: got %v, want %v", backup.Name, backup.Options, want)
	}
}

func TestVPSOrderOfferForUnknownPlan(t *testing.T) {
	api := newVPSTestAPI()
	api.set("/1.0/order/catalog/public/vps", vpsTestCatalog)
	config := api.config(t)

	_, err := vpsOrderOfferFor(context.Background(), config.OVHClient, "FR", "vps-2025-model9")
	if err == nil {
		t.Fatal("got no error, want one for a plan absent from the catalog")
	}
	if !strings.Contains(err.Error(), "vps-2025-model9") {
		t.Errorf("error %q does not name the plan", err)
	}
}

func TestVPSOrderOfferForCatalogError(t *testing.T) {
	config := newVPSTestAPI().config(t) // no catalog: 404

	if _, err := vpsOrderOfferFor(context.Background(), config.OVHClient, "FR", "vps-2025-model1"); err == nil {
		t.Fatal("got no error, want the error of the catalog call")
	}
}

func TestVPSOrderModel(t *testing.T) {
	order, diags := vpsOrderModel(context.Background(), "vps-2025-model1", "GRA", "Debian 12", "P1M", "default", "FR", nil)
	if diags.HasError() {
		t.Fatalf("unexpected error: %v", diags)
	}

	if got := order.OvhSubsidiary.ValueString(); got != "FR" {
		t.Errorf("subsidiary: got %q, want FR", got)
	}
	if n := len(order.PlanOption.Elements()); n != 0 {
		t.Errorf("plan options: got %d, want none", n)
	}
	plans := order.Plan.Elements()
	if len(plans) != 1 {
		t.Fatalf("plans: got %d, want 1", len(plans))
	}

	got, err := json.Marshal(plans[0])
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	// itemId and domain are null in every PlanValue posted to a cart.
	want := `{"planCode":"vps-2025-model1","duration":"P1M","pricingMode":"default","quantity":1,"itemId":null,"domain":null,` +
		`"configuration":[{"label":"vps_datacenter","value":"GRA"},{"label":"vps_os","value":"Debian 12"}]}`
	var gotValue, wantValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("plan:\n got  %s\n want %s", got, want)
	}
}

// Each option is ordered once, with the terms of the VPS.
func TestVPSOrderModelOptions(t *testing.T) {
	options := []string{"option-auto-backup-2025-7-model1", "option-snapshot-2025-model1"}
	order, diags := vpsOrderModel(context.Background(), "vps-2025-model1", "GRA", "Debian 12", "P12M", "upfront12", "FR", options)
	if diags.HasError() {
		t.Fatalf("unexpected error: %v", diags)
	}
	got, err := json.Marshal(order.PlanOption.Elements())
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	var gotValue []map[string]any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if len(gotValue) != len(options) {
		t.Fatalf("plan options: got %s, want %d", got, len(options))
	}
	for i, option := range gotValue {
		for name, want := range map[string]any{
			"planCode":    options[i],
			"quantity":    float64(1),
			"duration":    "P12M",
			"pricingMode": "upfront12",
		} {
			if option[name] != want {
				t.Errorf("plan option %d: %s = %v, want %v (%s)", i, name, option[name], want, got)
			}
		}
	}
}

func TestVPSOrderImageForImageId(t *testing.T) {
	for _, tc := range []struct {
		images []string
		want   string
		ok     bool
	}{
		{[]string{"AlmaLinux 8 - cPanel", "Windows Server 2022", "AlmaLinux 9", "Debian 12"}, "AlmaLinux 9", true},
		{[]string{"Debian 12 - Plesk", "Debian 12"}, "Debian 12", true},
		{[]string{"Windows Server 2025 Standard (Desktop)", "Ubuntu 24.04"}, "Ubuntu 24.04", true},
		{[]string{"CloudLinux 9", "AlmaLinux 10", "Debian 13"}, "AlmaLinux 10", true},
		{[]string{"AlmaLinux 8 - cPanel", "Windows Server 2022"}, "", false},
		{[]string{"CloudLinux 9", "Windows Server 2025 Standard (Desktop)"}, "", false},
		{nil, "", false},
	} {
		got, ok := vpsOrderImageForImageId(tc.images)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%q: got %q, %t, want %q, %t", tc.images, got, ok, tc.want, tc.ok)
		}
	}
}
