package ovh

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

// Images of the fake API: images/current answers Debian 12.
const (
	vpsTestDebianId = "3c1e5a4e-8d55-4f39-9b5c-9d9c3a1b2c3d"
	vpsTestUbuntuId = "11111111-2222-4333-8444-555555555555"
	vpsTestSshKey   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINew new"
)

// vpsTestUpdateAPI is newVPSTestAPI with fast polls, the action routes, the
// images Debian 12 and Ubuntu 24.04 available, and the automated backup
// subscribed and scheduled at 3:00.
func vpsTestUpdateAPI(t *testing.T) (*vpsTestAPI, *vpsTestActions) {
	t.Helper()
	vpsTestFastPolls(t)
	api := newVPSTestAPI()
	api.set(vpsTestBase+"/images/available", []string{vpsTestDebianId, vpsTestUbuntuId})
	api.set(vpsTestBase+"/images/available/"+vpsTestDebianId, map[string]any{"id": vpsTestDebianId, "name": "Debian 12"})
	api.set(vpsTestBase+"/images/available/"+vpsTestUbuntuId, map[string]any{"id": vpsTestUbuntuId, "name": "Ubuntu 24.04"})
	api.set(vpsTestBase+"/option", []string{"automatedBackup"})
	api.set(vpsTestBase+"/automatedBackup", map[string]any{"state": "enabled", "schedule": "03:00:00", "rotation": 7})
	return api, api.serveActions()
}

// vpsTestInstallation is the installation of the VPS of the fake API (Debian
// 12, password sent by email) with sshKey and no script.
func vpsTestInstallation(sshKey attr.Value) attr.Value {
	return types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
		"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
			"image_id":   tfStr(vpsTestDebianId),
			"image_name": tfStr("Debian 12"),
		}),
		"ssh_key":                  sshKey,
		"post_installation_script": vpsTfStringPtr(nil),
		"send_password_by_email":   types.BoolValue(true),
	})
}

// vpsTestUpdateState is the state of the VPS of vpsTestUpdateAPI as an apply
// leaves it, with overrides.
func vpsTestUpdateState(t *testing.T, overrides map[string]attr.Value) tfsdk.State {
	t.Helper()
	values := map[string]attr.Value{
		"display_name": tfStr("web-01"),
		"installation": vpsTestInstallation(tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old")),
	}
	for name, value := range overrides {
		values[name] = value
	}
	return vpsTestFullState(t, values)
}

// vpsTestPending tells whether a private state holds installation_pending.
func vpsTestPending(t *testing.T, private vpsTestPrivateGetter) bool {
	t.Helper()
	return vpsTestHasKey(t, private, vpsPrivateInstallationPending)
}

// vpsTestPrivateKeys returns the keys of the resource a private state holds.
func vpsTestPrivateKeys(t *testing.T, private vpsTestPrivateGetter) []string {
	t.Helper()
	var keys []string
	for _, key := range []string{vpsPrivateInstallationPending, vpsPrivateInstallationKnown} {
		if vpsTestHasKey(t, private, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// vpsTestActionBody returns the body of the only request to the action path
// (such as "POST /rebuild") among requests, decoded.
func vpsTestActionBody(t *testing.T, requests []string, action string) map[string]any {
	t.Helper()
	method, suffix, _ := strings.Cut(action, " ")
	prefix := method + " " + vpsTestBase + suffix + " "
	var bodies []string
	for _, request := range requests {
		if body, ok := strings.CutPrefix(request, prefix); ok {
			bodies = append(bodies, body)
		}
	}
	if len(bodies) != 1 {
		t.Fatalf("%s: got %d requests with a body in %q, want 1", action, len(bodies), requests)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(bodies[0]), &body); err != nil {
		t.Fatalf("%s: decoding %s: %s", action, bodies[0], err)
	}
	return body
}

// vpsTestActionNames returns the requests as "METHOD /suffix", without the path
// of the VPS nor the body.
func vpsTestActionNames(requests []string) []string {
	names := make([]string, 0, len(requests))
	for _, request := range requests {
		method, rest, _ := strings.Cut(request, " ")
		route, _, _ := strings.Cut(rest, " ")
		names = append(names, method+" "+strings.TrimPrefix(route, vpsTestBase))
	}
	return names
}

func vpsTestCheckBody(t *testing.T, action string, got map[string]any, want string) {
	t.Helper()
	var wantBody map[string]any
	if err := json.Unmarshal([]byte(want), &wantBody); err != nil {
		t.Fatalf("decoding %s: %s", want, err)
	}
	if !reflect.DeepEqual(got, wantBody) {
		gotJSON, _ := json.Marshal(got)
		t.Errorf("%s: body %s, want %s", action, gotJSON, want)
	}
}

func TestVPSResourceUpdateDisplayName(t *testing.T) {
	api, actions := vpsTestUpdateAPI(t)
	state := vpsTestUpdateState(t, nil)
	plan := vpsTestUpdateState(t, map[string]attr.Value{"display_name": tfStr("web-02")})

	resp := vpsTestUpdate(t, api, state, plan)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	requests := actions.list()
	if got, want := vpsTestActionNames(requests), []string{"PUT "}; !slices.Equal(got, want) {
		t.Errorf("got requests %q, want %q", got, want)
	}
	vpsTestCheckBody(t, "PUT", vpsTestActionBody(t, requests, "PUT "), `{"displayName":"web-02"}`)
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{
		"display_name":               "web-02",
		"current_state.display_name": "web-02",
	})
	if !resp.State.Raw.IsFullyKnown() {
		t.Errorf("the state holds unknown values: %v", resp.State.Raw)
	}
}

func TestVPSResourceUpdateOrder(t *testing.T) {
	api, actions := vpsTestUpdateAPI(t)
	state := vpsTestUpdateState(t, nil)
	plan := vpsTestUpdateState(t, map[string]attr.Value{
		"display_name": tfStr("web-02"),
		"installation": vpsTestInstallation(tfStr(vpsTestSshKey)),
		"options": types.ObjectValueMust(vpsOptionsAttrTypes(), map[string]attr.Value{
			"auto_backup": types.ObjectValueMust(vpsAutoBackupAttrTypes(), map[string]attr.Value{"cron": tfStr("0 2 * * *")}),
		}),
		"power_state": tfStr("SHUTOFF"),
	})

	resp := vpsTestUpdate(t, api, state, plan)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	requests := actions.list()
	want := []string{"PUT ", "POST /rebuild", "POST /automatedBackup/reschedule", "POST /stop"}
	if got := vpsTestActionNames(requests); !slices.Equal(got, want) {
		t.Errorf("got requests %q, want %q", got, want)
	}
	vpsTestCheckBody(t, "rebuild", vpsTestActionBody(t, requests, "POST /rebuild"),
		`{"imageId":"`+vpsTestDebianId+`","publicSshKey":"`+vpsTestSshKey+`","doNotSendPassword":false}`)
	vpsTestCheckBody(t, "reschedule", vpsTestActionBody(t, requests, "POST /automatedBackup/reschedule"), `{"schedule":"02:00:00"}`)
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{
		"display_name":              "web-02",
		"installation.ssh_key":      vpsTestSshKey,
		"options.auto_backup.cron":  "0 2 * * *",
		"power_state":               "SHUTOFF",
		"current_state.power_state": "SHUTOFF",
	})
}

func TestVPSResourceUpdateRebuildFailsKeepsPriorInstallation(t *testing.T) {
	api, actions := vpsTestUpdateAPI(t)
	api.handle("POST "+vpsTestBase+"/rebuild", func(body []byte) any {
		actions.add("POST "+vpsTestBase+"/rebuild", body)
		return api.serveTask(7, "reinstallVm", "error")
	})
	state := vpsTestUpdateState(t, nil)
	plan := vpsTestUpdateState(t, map[string]attr.Value{
		"display_name": tfStr("web-02"),
		"installation": vpsTestInstallation(tfStr(vpsTestSshKey)),
		"options": types.ObjectValueMust(vpsOptionsAttrTypes(), map[string]attr.Value{
			"auto_backup": types.ObjectValueMust(vpsAutoBackupAttrTypes(), map[string]attr.Value{"cron": tfStr("0 2 * * *")}),
		}),
	})

	resp := vpsTestUpdate(t, api, state, plan)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error: the reinstallation failed")
	}
	if got := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(got, "reinstallVm") {
		t.Errorf("detail %q does not name the task reinstallVm", got)
	}
	if got := vpsTestActionNames(actions.list()); !slices.Equal(got, []string{"PUT ", "POST /rebuild"}) {
		t.Errorf("got requests %q, want the rename and the reinstallation only", got)
	}
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{
		"display_name":             "web-02",
		"installation.ssh_key":     "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old",
		"options.auto_backup.cron": "0 3 * * *",
	})
}

func TestVPSResourceUpdateSendPasswordOnlyNoRebuild(t *testing.T) {
	api, _ := vpsTestUpdateAPI(t)
	installation := func(send bool) attr.Value {
		return types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
			"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
				"image_id":   tfStr(vpsTestDebianId),
				"image_name": tfStr("Debian 12"),
			}),
			"ssh_key":                  tfStr(vpsTestSshKey),
			"post_installation_script": vpsTfStringPtr(nil),
			"send_password_by_email":   types.BoolValue(send),
		})
	}
	state := vpsTestUpdateState(t, map[string]attr.Value{"installation": installation(true)})
	plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": installation(false)})

	resp := vpsTestUpdate(t, api, state, plan)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{"installation.send_password_by_email": "false"})
	if got := vpsTestRequests(api); got != 0 {
		t.Errorf("%d API calls, want 0", got)
	}
}

func TestVPSResourceUpdateInstallationPending(t *testing.T) {
	api, actions := vpsTestUpdateAPI(t)
	state := vpsTestUpdateState(t, nil)

	resp := vpsTestUpdatePending(t, api, state, state, vpsPrivateInstallationPending)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	if got := vpsTestActionNames(actions.list()); !slices.Equal(got, []string{"POST /rebuild"}) {
		t.Errorf("got requests %q, want the reinstallation only", got)
	}
	if vpsTestPending(t, resp.Private) {
		t.Error("installation_pending is still set after the reinstallation")
	}
}

// vpsTestModifyPlanUpdate runs ModifyPlan from the state to the plan of
// config: config, with the values the plan modifiers would set from the
// state.
func vpsTestModifyPlanUpdate(t *testing.T, api *vpsTestAPI, state tfsdk.State, config, plan tfsdk.Plan, keys ...string) *resource.ModifyPlanResponse {
	t.Helper()
	r := &vpsResource{config: api.config(t)}
	req := resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: config.Schema, Raw: config.Raw},
		Plan:   plan,
		State:  state,
	}
	vpsTestNewPrivate(t, &req.Private, keys...)
	resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: plan.Schema, Raw: plan.Raw.Copy()}, Private: req.Private}
	r.ModifyPlan(context.Background(), req, resp)
	return resp
}

// vpsTestUpdateConfig is the configuration of the VPS of vpsTestUpdateState,
// with overrides (dotted paths).
func vpsTestUpdateConfig(t *testing.T, overrides map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	values := map[string]attr.Value{
		"plan_code":                    tfStr("vps-2025-model1"),
		"location.region":              tfStr("eu-west-sbg"),
		"display_name":                 tfStr("web-01"),
		"installation.from.image_name": tfStr("Debian 12"),
		"installation.ssh_key":         tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"),
	}
	for name, value := range overrides {
		values[name] = value
	}
	return vpsTestPlan(t, values)
}

func TestVPSResourceModifyPlanUpdate(t *testing.T) {
	reinstallWarning := "This apply reinstalls VPS " + vpsTestId + ", which erases its disk"
	pendingWarning := "The installation requested when the VPS was ordered is not applied yet: this apply reinstalls the VPS, which erases its disk"
	warnings := func(diags diag.Diagnostics) []string {
		var out []string
		for _, d := range diags.Warnings() {
			out = append(out, d.Summary()+": "+d.Detail())
		}
		return out
	}
	hasWarning := func(diags diag.Diagnostics, want string) bool {
		return slices.ContainsFunc(warnings(diags), func(w string) bool { return strings.Contains(w, want) })
	}

	t.Run("image name not available", func(t *testing.T) {
		api, actions := vpsTestUpdateAPI(t)
		state := vpsTestUpdateState(t, nil)
		config := vpsTestUpdateConfig(t, map[string]attr.Value{"installation.from.image_name": tfStr("Windows")})
		plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
			"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
				"image_id":   tfStr(vpsTestDebianId),
				"image_name": tfStr("Windows"),
			}),
			"ssh_key":                  tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"),
			"post_installation_script": vpsTfStringPtr(nil),
			"send_password_by_email":   types.BoolValue(true),
		})})
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan))
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected an error: Windows is not available")
		}
		d, ok := resp.Diagnostics.Errors()[0].(diag.DiagnosticWithPath)
		if !ok || d.Path().String() != "installation.from.image_name" {
			t.Errorf("error %v is not on installation.from.image_name", resp.Diagnostics.Errors()[0])
		}
		if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "Debian 12, Ubuntu 24.04") {
			t.Errorf("detail %q does not list the available images", detail)
		}
		if got := actions.list(); len(got) != 0 {
			t.Errorf("got action requests %q, want none", got)
		}
	})

	t.Run("image id not available", func(t *testing.T) {
		api, _ := vpsTestUpdateAPI(t)
		state := vpsTestUpdateState(t, nil)
		const unknownImage = "99999999-2222-4333-8444-555555555555"
		config := vpsTestUpdateConfig(t, map[string]attr.Value{
			"installation.from.image_name": vpsTfStringPtr(nil),
			"installation.from.image_id":   tfStr(unknownImage),
		})
		plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
			"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
				"image_id":   tfStr(unknownImage),
				"image_name": tfStr("Debian 12"),
			}),
			"ssh_key":                  tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"),
			"post_installation_script": vpsTfStringPtr(nil),
			"send_password_by_email":   types.BoolValue(true),
		})})
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan))
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected an error: the image id is not available")
		}
		d, ok := resp.Diagnostics.Errors()[0].(diag.DiagnosticWithPath)
		if !ok || d.Path().String() != "installation.from.image_id" {
			t.Errorf("error %v is not on installation.from.image_id", resp.Diagnostics.Errors()[0])
		}
		if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "Debian 12, Ubuntu 24.04") {
			t.Errorf("detail %q does not list the available images", detail)
		}
	})

	// A new plan code replaces the VPS: Terraform plans the new one again from
	// a null state. The image the former VPS does not offer is no error, and
	// no reinstallation is told.
	t.Run("replacement", func(t *testing.T) {
		api, actions := vpsTestUpdateAPI(t)
		state := vpsTestUpdateState(t, nil)
		config := vpsTestUpdateConfig(t, map[string]attr.Value{
			"plan_code":                    tfStr("vps-2027-model1"),
			"installation.from.image_name": tfStr("Ubuntu 26.04"),
		})
		plan := vpsTestUpdateState(t, map[string]attr.Value{
			"plan_code": tfStr("vps-2027-model1"),
			"installation": types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
				"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
					"image_id":   tfStr(vpsTestDebianId),
					"image_name": tfStr("Ubuntu 26.04"),
				}),
				"ssh_key":                  tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"),
				"post_installation_script": vpsTfStringPtr(nil),
				"send_password_by_email":   types.BoolValue(true),
			}),
		})
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan))
		if len(resp.Diagnostics) != 0 {
			t.Errorf("got diagnostics %v, want none", resp.Diagnostics)
		}
		if got := api.count("GET " + vpsTestBase + "/images/available"); got != 0 {
			t.Errorf("images/available read %d times, want 0", got)
		}
		if got := actions.list(); len(got) != 0 {
			t.Errorf("got action requests %q, want none", got)
		}
	})

	t.Run("reinstallation", func(t *testing.T) {
		api, _ := vpsTestUpdateAPI(t)
		state := vpsTestUpdateState(t, nil)
		config := vpsTestUpdateConfig(t, map[string]attr.Value{"installation.ssh_key": tfStr(vpsTestSshKey)})
		plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallation(tfStr(vpsTestSshKey))})
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan))
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected plan error: %v", resp.Diagnostics)
		}
		if !hasWarning(resp.Diagnostics, reinstallWarning) {
			t.Errorf("warnings %q, want %q", warnings(resp.Diagnostics), reinstallWarning)
		}
	})

	// The image the configuration does not set is null in the plan: the
	// reinstallation is from the configured one.
	t.Run("reinstallation from the image name", func(t *testing.T) {
		api, _ := vpsTestUpdateAPI(t)
		state := vpsTestUpdateState(t, map[string]attr.Value{"installation": types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
			"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
				"image_id":   tfStr(vpsTestDebianId),
				"image_name": tfStr("Debian 12"),
			}),
			"ssh_key":                  tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"),
			"post_installation_script": vpsTfStringPtr(nil),
			"send_password_by_email":   types.BoolValue(true),
		})})
		config := vpsTestUpdateConfig(t, map[string]attr.Value{"installation.from.image_name": tfStr("Ubuntu 24.04")})
		plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
			"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
				"image_id":   tfStr(vpsTestDebianId),
				"image_name": tfStr("Ubuntu 24.04"),
			}),
			"ssh_key":                  tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"),
			"post_installation_script": vpsTfStringPtr(nil),
			"send_password_by_email":   types.BoolValue(true),
		})})
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan))
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected plan error: %v", resp.Diagnostics)
		}
		vpsTestCheckValues(t, resp.Plan.Raw, map[string]string{
			"installation.from.image_name": "Ubuntu 24.04",
			"installation.from.image_id":   "<null>",
		})
	})

	t.Run("installation pending", func(t *testing.T) {
		api, actions := vpsTestUpdateAPI(t)
		state := vpsTestUpdateState(t, nil)
		config := vpsTestUpdateConfig(t, nil)
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(state), vpsPrivateInstallationPending)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected plan error: %v", resp.Diagnostics)
		}
		if !hasWarning(resp.Diagnostics, pendingWarning) {
			t.Errorf("warnings %q, want %q", warnings(resp.Diagnostics), pendingWarning)
		}
		if hasWarning(resp.Diagnostics, reinstallWarning) {
			t.Errorf("warnings %q: the reinstallation is told twice", warnings(resp.Diagnostics))
		}
		if got := vpsTestValue(t, resp.Plan.Raw, "current_state"); got != "<unknown>" {
			t.Errorf("current_state = %s, want <unknown>", got)
		}
		if !vpsTestPending(t, resp.Private) {
			t.Error("installation_pending is no longer set")
		}
		if got := actions.list(); len(got) != 0 {
			t.Errorf("got action requests %q, want none", got)
		}
	})

	t.Run("display name only", func(t *testing.T) {
		api, _ := vpsTestUpdateAPI(t)
		state := vpsTestUpdateState(t, nil)
		config := vpsTestUpdateConfig(t, map[string]attr.Value{"display_name": tfStr("web-02")})
		plan := vpsTestUpdateState(t, map[string]attr.Value{"display_name": tfStr("web-02")})
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan))
		if len(resp.Diagnostics) != 0 {
			t.Errorf("unexpected diagnostics: %v", resp.Diagnostics)
		}
		if got := vpsTestRequests(api); got != 0 {
			t.Errorf("%d API calls, want 0", got)
		}
	})
}

func TestVPSResourceValidateConfigSendPassword(t *testing.T) {
	for name, tc := range map[string]struct {
		values map[string]attr.Value
		ok     bool
	}{
		"false without key": {map[string]attr.Value{"installation.send_password_by_email": types.BoolValue(false)}, false},
		"false with key": {map[string]attr.Value{
			"installation.send_password_by_email": types.BoolValue(false),
			"installation.ssh_key":                tfStr(vpsTestSshKey),
		}, true},
		// An empty key is no key.
		"false with an empty key": {map[string]attr.Value{
			"installation.send_password_by_email": types.BoolValue(false),
			"installation.ssh_key":                tfStr(""),
		}, false},
		"false with unknown key": {map[string]attr.Value{
			"installation.send_password_by_email": types.BoolValue(false),
			"installation.ssh_key":                ovhtypes.TfStringValue{StringValue: types.StringUnknown()},
		}, true},
		"true without key": {map[string]attr.Value{"installation.send_password_by_email": types.BoolValue(true)}, true},
		"not set":          {nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			config := vpsTestCreateConfig(t, tc.values)
			resp := &resource.ValidateConfigResponse{}
			(&vpsResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config}, resp)
			if resp.Diagnostics.HasError() == tc.ok {
				t.Fatalf("errors %v, want ok = %t", resp.Diagnostics, tc.ok)
			}
			if tc.ok {
				return
			}
			d, isPath := resp.Diagnostics.Errors()[0].(diag.DiagnosticWithPath)
			if !isPath || d.Path().String() != "installation.send_password_by_email" {
				t.Errorf("error %v is not on installation.send_password_by_email", resp.Diagnostics.Errors()[0])
			}
			want := "Setting send_password_by_email to false needs installation.ssh_key: without an SSH key, the password is the only way to log in"
			if got := resp.Diagnostics.Errors()[0].Detail(); got != want {
				t.Errorf("detail %q, want %q", got, want)
			}
		})
	}
}

// A VPS whose order is not delivered yet has no id: nothing can be applied to
// it, and the plan checks nothing.
func TestVPSResourceUpdateNotDelivered(t *testing.T) {
	ordered := func(t *testing.T, overrides map[string]attr.Value) tfsdk.State {
		values := map[string]attr.Value{
			"id": vpsTfStringPtr(nil),
			"order": types.ObjectValueMust(vpsOrderAttrTypes(), map[string]attr.Value{
				"duration":     tfStr("P1M"),
				"pricing_mode": tfStr("default"),
				"order_id":     types.Int64Value(vpsTestOrderId),
				"options":      types.SetNull(types.StringType),
			}),
		}
		for name, value := range overrides {
			values[name] = value
		}
		return vpsTestUpdateState(t, values)
	}

	t.Run("update", func(t *testing.T) {
		api, _ := vpsTestUpdateAPI(t)
		state := ordered(t, nil)
		plan := ordered(t, map[string]attr.Value{"display_name": tfStr("web-02")})
		resp := vpsTestUpdatePending(t, api, state, plan, vpsPrivateInstallationPending)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected an error: the VPS is not delivered yet")
		}
		if got := resp.Diagnostics.Errors()[0].Summary(); got != "The VPS is not delivered yet" {
			t.Errorf("summary %q", got)
		}
		if got := vpsTestRequests(api); got != 0 {
			t.Errorf("%d API calls, want 0", got)
		}
		if !resp.State.Raw.Equal(state.Raw) {
			t.Error("the state must stay unchanged")
		}
	})

	t.Run("plan", func(t *testing.T) {
		api, _ := vpsTestUpdateAPI(t)
		state := ordered(t, nil)
		config := vpsTestUpdateConfig(t, map[string]attr.Value{"installation.ssh_key": tfStr(vpsTestSshKey)})
		plan := ordered(t, map[string]attr.Value{"installation": vpsTestInstallation(tfStr(vpsTestSshKey))})
		resp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan), vpsPrivateInstallationPending)
		if len(resp.Diagnostics) != 0 {
			t.Errorf("unexpected diagnostics: %v", resp.Diagnostics)
		}
		if got := vpsTestRequests(api); got != 0 {
			t.Errorf("%d API calls, want 0", got)
		}
	})
}

// A reinstallation starts the VPS: the power state of the plan is applied
// after it, even when it does not change.
func TestVPSResourceUpdateRebuildKeepsPowerState(t *testing.T) {
	for _, tc := range []struct {
		name, powerState, state, netboot string
		// netbootAfter is the netboot mode the reinstallation leaves.
		netbootAfter string
		want         []string
	}{
		{"shutoff", "SHUTOFF", "stopped", "local", "local", []string{"POST /rebuild", "POST /stop"}},
		{"rescue, netboot kept", "RESCUE", "rescued", "rescue", "rescue", []string{"POST /rebuild", "POST /reboot"}},
		{"rescue, netboot reset", "RESCUE", "rescued", "rescue", "local", []string{"POST /rebuild", "PUT ", "POST /reboot"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, actions := vpsTestUpdateAPI(t)
			api.change(vpsTestBase, func(vps map[string]any) {
				vps["state"], vps["netbootMode"] = tc.state, tc.netboot
			})
			api.handle("POST "+vpsTestBase+"/rebuild", func(body []byte) any {
				actions.add("POST "+vpsTestBase+"/rebuild", body)
				api.change(vpsTestBase, func(vps map[string]any) {
					vps["state"], vps["netbootMode"] = "running", tc.netbootAfter
				})
				return api.serveTask(7, "reinstallVm", "done")
			})
			state := vpsTestUpdateState(t, map[string]attr.Value{"power_state": tfStr(tc.powerState)})
			plan := vpsTestUpdateState(t, map[string]attr.Value{
				"power_state":  tfStr(tc.powerState),
				"installation": vpsTestInstallation(tfStr(vpsTestSshKey)),
			})

			resp := vpsTestUpdate(t, api, state, plan)
			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected update error: %v", resp.Diagnostics)
			}
			requests := actions.list()
			if got := vpsTestActionNames(requests); !slices.Equal(got, tc.want) {
				t.Errorf("got requests %q, want %q", got, tc.want)
			}
			if slices.Contains(tc.want, "PUT ") {
				vpsTestCheckBody(t, "PUT", vpsTestActionBody(t, requests, "PUT "), `{"netbootMode":"rescue"}`)
			}
			vpsTestCheckValues(t, resp.State.Raw, map[string]string{
				"power_state":               tc.powerState,
				"current_state.power_state": tc.powerState,
				"installation.ssh_key":      vpsTestSshKey,
			})
		})
	}
}

// order.options only applies to the order: a change is recorded in the state.
func TestVPSResourceUpdateOrderOptionsOnlyRecorded(t *testing.T) {
	api, _ := vpsTestUpdateAPI(t)
	order := func(options types.Set) attr.Value {
		return types.ObjectValueMust(vpsOrderAttrTypes(), map[string]attr.Value{
			"duration":     tfStr("P1M"),
			"pricing_mode": tfStr("default"),
			"order_id":     types.Int64Value(42),
			"options":      options,
		})
	}
	state := vpsTestUpdateState(t, map[string]attr.Value{"order": order(types.SetNull(types.StringType))})
	plan := vpsTestUpdateState(t, map[string]attr.Value{"order": order(types.SetValueMust(types.StringType, []attr.Value{
		types.StringValue("option-snapshot-2025-model1"),
	}))})

	resp := vpsTestUpdate(t, api, state, plan)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.Equal(plan.Raw) {
		t.Errorf("state = %v, want the plan %v", resp.State.Raw, plan.Raw)
	}
	if got := vpsTestRequests(api); got != 0 {
		t.Errorf("%d API calls, want 0", got)
	}
}

// vpsTestInstallationWith is vpsTestInstallation with the key and the script
// given, null when empty.
func vpsTestInstallationWith(sshKey, script string) attr.Value {
	value := func(s string) attr.Value {
		if s == "" {
			return vpsTfStringPtr(nil)
		}
		return tfStr(s)
	}
	return vpsTestInstallationOf(value(sshKey), value(script))
}

// vpsTestInstallationOf is vpsTestInstallation with these key and script values.
func vpsTestInstallationOf(sshKey, script attr.Value) attr.Value {
	return types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
		"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
			"image_id":   tfStr(vpsTestDebianId),
			"image_name": tfStr("Debian 12"),
		}),
		"ssh_key":                  sshKey,
		"post_installation_script": script,
		"send_password_by_email":   types.BoolValue(true),
	})
}

// A VPS Terraform installed (installation_known) has no key or script when the
// state has none: setting one reinstalls the VPS. Without the marker, as after
// an import or the migration of the state, the state does not know: setting
// one is only recorded (TestVPSResourceUpdateSshKeyAfterImport).
func TestVPSResourceInstallationKnown(t *testing.T) {
	reinstallWarning := "This apply reinstalls VPS " + vpsTestId + ", which erases its disk"
	for _, attribute := range []struct{ name, sshKey, script string }{
		{"ssh_key", vpsTestSshKey, ""},
		{"post_installation_script", "", "#!/bin/sh\ntrue\n"},
	} {
		t.Run(attribute.name+" added", func(t *testing.T) {
			api, actions := vpsTestUpdateAPI(t)
			state := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith("", "")})
			plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(attribute.sshKey, attribute.script)})
			config := vpsTestUpdateConfig(t, map[string]attr.Value{
				"installation.ssh_key":                  vpsTestInstallationWith(attribute.sshKey, attribute.script).(types.Object).Attributes()["ssh_key"],
				"installation.post_installation_script": vpsTestInstallationWith(attribute.sshKey, attribute.script).(types.Object).Attributes()["post_installation_script"],
			})

			planResp := vpsTestModifyPlanUpdate(t, api, state, config, tfsdk.Plan(plan), vpsPrivateInstallationKnown)
			if planResp.Diagnostics.HasError() {
				t.Fatalf("unexpected plan error: %v", planResp.Diagnostics)
			}
			if !slices.ContainsFunc(planResp.Diagnostics.Warnings(), func(d diag.Diagnostic) bool { return strings.Contains(d.Detail(), reinstallWarning) }) {
				t.Errorf("warnings %v, want %q", planResp.Diagnostics.Warnings(), reinstallWarning)
			}

			resp := vpsTestUpdatePending(t, api, state, plan, vpsPrivateInstallationKnown)
			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected update error: %v", resp.Diagnostics)
			}
			if got := vpsTestActionNames(actions.list()); !slices.Equal(got, []string{"POST /rebuild"}) {
				t.Errorf("got requests %q, want the reinstallation", got)
			}
			if !vpsTestHasKey(t, resp.Private, vpsPrivateInstallationKnown) {
				t.Error("installation_known is no longer set after the reinstallation")
			}
		})
	}

	t.Run("key set to empty then added back", func(t *testing.T) {
		api, actions := vpsTestUpdateAPI(t)
		withKey := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(vpsTestSshKey, "")})
		withoutKey := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationOf(tfStr(""), vpsTfStringPtr(nil))})

		removed := vpsTestUpdatePending(t, api, withKey, withoutKey, vpsPrivateInstallationKnown)
		if removed.Diagnostics.HasError() {
			t.Fatalf("unexpected update error: %v", removed.Diagnostics)
		}
		added := vpsTestUpdatePending(t, api, tfsdk.State{Schema: removed.State.Schema, Raw: removed.State.Raw},
			withKey, vpsTestPrivateKeys(t, removed.Private)...)
		if added.Diagnostics.HasError() {
			t.Fatalf("unexpected update error: %v", added.Diagnostics)
		}
		requests := actions.list()
		if got := vpsTestActionNames(requests); !slices.Equal(got, []string{"POST /rebuild", "POST /rebuild"}) {
			t.Errorf("got requests %q, want a reinstallation without the key, then one with it", got)
		}
		if len(requests) == 2 && (strings.Contains(requests[0], "publicSshKey") || !strings.Contains(requests[1], vpsTestSshKey)) {
			t.Errorf("got requests %q, want the key in the second reinstallation only", requests)
		}
	})

	// Created from image_name, the VPS has a null image_id in the state:
	// setting image_id instead reinstalls it.
	t.Run("image_id set instead of image_name", func(t *testing.T) {
		api, actions := vpsTestUpdateAPI(t)
		from := func(imageId attr.Value) attr.Value {
			return types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
				"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
					"image_id":   imageId,
					"image_name": tfStr("Debian 12"),
				}),
				"ssh_key":                  vpsTfStringPtr(nil),
				"post_installation_script": vpsTfStringPtr(nil),
				"send_password_by_email":   types.BoolValue(true),
			})
		}
		state := vpsTestUpdateState(t, map[string]attr.Value{"installation": from(vpsTfStringPtr(nil))})
		plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": from(tfStr(vpsTestUbuntuId))})
		resp := vpsTestUpdatePending(t, api, state, plan, vpsPrivateInstallationKnown)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected update error: %v", resp.Diagnostics)
		}
		requests := actions.list()
		if got := vpsTestActionNames(requests); !slices.Equal(got, []string{"POST /rebuild"}) {
			t.Fatalf("got requests %q, want the reinstallation", got)
		}
		vpsTestCheckBody(t, "rebuild", vpsTestActionBody(t, requests, "POST /rebuild"), `{"imageId":"`+vpsTestUbuntuId+`"}`)
	})

	// The migration of the state of the former ovh_vps sets no marker: a key
	// the state has none of is only recorded.
	t.Run("key added after the migration", func(t *testing.T) {
		api, actions := vpsTestUpdateAPI(t)
		vpsTestAddService(api)
		read := vpsTestRead(t, api, vpsTestUpgrade(t, vpsTestV0ImportedState))
		if read.Diagnostics.HasError() {
			t.Fatalf("unexpected read error: %v", read.Diagnostics)
		}
		state := tfsdk.State{Schema: read.State.Schema, Raw: read.State.Raw}
		var plan tfsdk.State = tfsdk.State{Schema: state.Schema, Raw: state.Raw.Copy()}
		if diags := plan.SetAttribute(context.Background(), path.Root("installation").AtName("ssh_key"), tfStr(vpsTestSshKey)); diags.HasError() {
			t.Fatalf("setting the key: %v", diags)
		}
		resp := vpsTestUpdate(t, api, state, plan)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected update error: %v", resp.Diagnostics)
		}
		if got := actions.list(); len(got) != 0 {
			t.Errorf("got action requests %q, want none", got)
		}
		vpsTestCheckValues(t, resp.State.Raw, map[string]string{"installation.ssh_key": vpsTestSshKey})
	})
}

// The acceptance test orders a VPS without key, then adds one: the key
// reinstalls the VPS.
func TestVPSResourceCreateThenAddSshKey(t *testing.T) {
	api, _, actions := vpsTestCreateSettingsAPI(t)
	created := vpsTestCreate(t, api, vpsTestCreatePlan(t, nil))
	if created.Diagnostics.HasError() {
		t.Fatalf("unexpected create error: %v", created.Diagnostics)
	}
	keys := vpsTestPrivateKeys(t, created.Private)
	if !slices.Contains(keys, vpsPrivateInstallationKnown) {
		t.Fatalf("private keys after the creation %q, want installation_known", keys)
	}

	state := tfsdk.State{Schema: created.State.Schema, Raw: created.State.Raw}
	plan := tfsdk.State{Schema: state.Schema, Raw: state.Raw.Copy()}
	if diags := plan.SetAttribute(context.Background(), path.Root("installation").AtName("ssh_key"), tfStr(vpsTestSshKey)); diags.HasError() {
		t.Fatalf("setting the key: %v", diags)
	}
	config := vpsTestCreateConfig(t, map[string]attr.Value{"installation.ssh_key": tfStr(vpsTestSshKey)})

	planResp := vpsTestModifyPlanUpdate(t, api, state, tfsdk.Plan(config), tfsdk.Plan(plan), keys...)
	if planResp.Diagnostics.HasError() {
		t.Fatalf("unexpected plan error: %v", planResp.Diagnostics)
	}
	if planResp.Diagnostics.WarningsCount() == 0 {
		t.Error("the plan does not warn of the reinstallation")
	}
	resp := vpsTestUpdatePending(t, api, state, tfsdk.State{Schema: planResp.Plan.Schema, Raw: planResp.Plan.Raw}, keys...)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	if got := vpsTestActionNames(actions.list()); !slices.Equal(got, []string{"POST /rebuild"}) {
		t.Errorf("got requests %q, want the reinstallation", got)
	}
}

// vpsTestCheckPlansConsistent checks that the plan made at apply time keeps
// every value the plan made at plan time knows, as Terraform requires.
func vpsTestCheckPlansConsistent(t *testing.T, atPlan, atApply tftypes.Value) {
	t.Helper()
	diffs, err := atPlan.Diff(atApply)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diffs {
		if d.Value1 != nil && d.Value1.IsFullyKnown() {
			t.Errorf("inconsistent final plan: %s planned %v, then %v", d.Path, d.Value1, d.Value2)
		}
	}
}

// A value of the installation unknown at plan time may reinstall the VPS: the
// plan warns, and plans unknown the image the configuration does not set, so
// that the plan made at apply time is consistent with it.
func TestVPSResourceModifyPlanUnknownInstallation(t *testing.T) {
	unknown := ovhtypes.TfStringValue{StringValue: types.StringUnknown()}
	mayWarning := "This apply may reinstall VPS " + vpsTestId + ", which erases its disk: installation depends on values known only at apply time"
	installation := func(imageName, sshKey, script attr.Value) attr.Value {
		return types.ObjectValueMust(vpsResourceInstallationAttrTypes(), map[string]attr.Value{
			"from": types.ObjectValueMust(vpsInstallationFromAttrTypes(), map[string]attr.Value{
				"image_id":   tfStr(vpsTestDebianId),
				"image_name": imageName,
			}),
			"ssh_key":                  sshKey,
			"post_installation_script": script,
			"send_password_by_email":   types.BoolValue(true),
		})
	}
	oldKey, oldScript := tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"), tfStr("#!/bin/sh\nold\n")
	debian := tfStr("Debian 12")

	for _, tc := range []struct {
		name string
		// attribute is the dotted path of the value unknown at plan time.
		attribute       string
		known           attr.Value
		atPlan, atApply attr.Value
	}{
		{"ssh_key", "installation.ssh_key", tfStr(vpsTestSshKey),
			installation(debian, unknown, oldScript), installation(debian, tfStr(vpsTestSshKey), oldScript)},
		{"post_installation_script", "installation.post_installation_script", tfStr("#!/bin/sh\nnew\n"),
			installation(debian, oldKey, unknown), installation(debian, oldKey, tfStr("#!/bin/sh\nnew\n"))},
		{"image_name", "installation.from.image_name", tfStr("Ubuntu 24.04"),
			installation(unknown, oldKey, oldScript), installation(tfStr("Ubuntu 24.04"), oldKey, oldScript)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, actions := vpsTestUpdateAPI(t)
			state := vpsTestUpdateState(t, map[string]attr.Value{"installation": installation(debian, oldKey, oldScript)})
			configAt := func(value attr.Value) tfsdk.Plan {
				return vpsTestUpdateConfig(t, map[string]attr.Value{
					"installation.ssh_key":                  oldKey,
					"installation.post_installation_script": oldScript,
					tc.attribute:                            value,
				})
			}

			atPlan := vpsTestModifyPlanUpdate(t, api, state, configAt(unknown), tfsdk.Plan(vpsTestUpdateState(t, map[string]attr.Value{"installation": tc.atPlan})))
			if atPlan.Diagnostics.HasError() {
				t.Fatalf("unexpected plan error: %v", atPlan.Diagnostics)
			}
			if !slices.ContainsFunc(atPlan.Diagnostics.Warnings(), func(d diag.Diagnostic) bool { return d.Detail() == mayWarning }) {
				t.Errorf("warnings %v, want %q", atPlan.Diagnostics.Warnings(), mayWarning)
			}
			if got := vpsTestValue(t, atPlan.Plan.Raw, "installation.from.image_id"); got != "<unknown>" {
				t.Errorf("installation.from.image_id planned %s, want <unknown>", got)
			}

			atApply := vpsTestModifyPlanUpdate(t, api, state, configAt(tc.known), tfsdk.Plan(vpsTestUpdateState(t, map[string]attr.Value{"installation": tc.atApply})))
			if atApply.Diagnostics.HasError() {
				t.Fatalf("unexpected apply plan error: %v", atApply.Diagnostics)
			}
			vpsTestCheckPlansConsistent(t, atPlan.Plan.Raw, atApply.Plan.Raw)
			if got := actions.list(); len(got) != 0 {
				t.Errorf("got action requests %q, want none", got)
			}
		})
	}
}

// A reinstallation API v1 accepted runs on, even when its wait ends: the state
// takes the new installation, and the next plan does not reinstall again.
func TestVPSResourceUpdateRebuildStillRunning(t *testing.T) {
	api, actions := vpsTestUpdateAPI(t)
	api.handle("POST "+vpsTestBase+"/rebuild", func(body []byte) any {
		actions.add("POST "+vpsTestBase+"/rebuild", body)
		return api.serveTask(7, "reinstallVm", "doing")
	})
	timeouts := types.ObjectValueMust(vpsTimeoutsAttrTypes(), map[string]attr.Value{
		"create": vpsTfStringPtr(nil),
		"delete": vpsTfStringPtr(nil),
		"update": tfStr("200ms"),
	})
	state := vpsTestUpdateState(t, map[string]attr.Value{"timeouts": timeouts})
	plan := vpsTestUpdateState(t, map[string]attr.Value{
		"timeouts":     timeouts,
		"installation": vpsTestInstallation(tfStr(vpsTestSshKey)),
		"power_state":  tfStr("SHUTOFF"),
	})

	resp := vpsTestUpdatePending(t, api, state, plan, vpsPrivateInstallationPending)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error: the reinstallation does not end in time")
	}
	if d := resp.Diagnostics.Errors()[0]; !strings.Contains(d.Summary(), "The reinstallation of VPS "+vpsTestId+" is still running") {
		t.Errorf("error %q: %q, want the reinstallation still running", d.Summary(), d.Detail())
	}
	if got := vpsTestActionNames(actions.list()); !slices.Equal(got, []string{"POST /rebuild"}) {
		t.Errorf("got requests %q, want the reinstallation only", got)
	}
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{
		"installation.ssh_key": vpsTestSshKey,
		"power_state":          "ACTIVE",
	})
	if vpsTestPending(t, resp.Private) {
		t.Error("installation_pending is still set: the next plan would reinstall the VPS again")
	}
	if !vpsTestHasKey(t, resp.Private, vpsPrivateInstallationKnown) {
		t.Error("installation_known is not set after the reinstallation")
	}
}

// API v1 answers 409 while another task runs on the VPS: the rename is tried
// again.
func TestVPSResourceUpdateDisplayNameRetriesConflict(t *testing.T) {
	api, actions := vpsTestUpdateAPI(t)
	calls := 0
	api.handle("PUT "+vpsTestBase, func(body []byte) any {
		calls++
		if calls == 1 {
			return vpsTestStatus{code: http.StatusConflict, message: "A task is already running"}
		}
		actions.add("PUT "+vpsTestBase, body)
		api.change(vpsTestBase, func(vps map[string]any) { vps["displayName"] = "web-02" })
		return nil
	})
	state := vpsTestUpdateState(t, nil)
	plan := vpsTestUpdateState(t, map[string]attr.Value{"display_name": tfStr("web-02")})

	resp := vpsTestUpdate(t, api, state, plan)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	if calls != 2 {
		t.Errorf("PUT called %d times, want 2", calls)
	}
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{"current_state.display_name": "web-02"})
}

// A change of an order setting the configuration sets, on a VPS already
// ordered, comes with one warning: Update only records it.
func TestVPSResourceModifyPlanWarnsOrderChanged(t *testing.T) {
	order := func(duration string, options types.Set) types.Object {
		return types.ObjectValueMust(vpsOrderAttrTypes(), map[string]attr.Value{
			"duration":     tfStr(duration),
			"pricing_mode": tfStr(vpsDefaultPricingMode),
			"order_id":     types.Int64Value(42),
			"options":      options,
		})
	}
	ordered := order(vpsDefaultDuration, vpsTestOptionsSet("option-auto-backup-2027-1-model1"))
	sevenBackups := vpsTestOptionsSet("option-auto-backup-2027-7-model1")
	cases := map[string]struct {
		state, plan types.Object
		config      map[string]attr.Value
		want        string // the detail of the warning, empty for none
	}{
		"options changed": {
			state:  ordered,
			plan:   order(vpsDefaultDuration, sevenBackups),
			config: map[string]attr.Value{"order.options": sevenBackups},
			want: "order.options changes after VPS " + vpsTestId + " is ordered: the order settings are used only to order the VPS, " +
				"so this apply orders nothing and changes nothing on the VPS. Order an option from the OVHcloud Control Panel.",
		},
		"duration changed": {
			state:  ordered,
			plan:   order("P12M", vpsTestOptionsSet("option-auto-backup-2027-1-model1")),
			config: map[string]attr.Value{"order.duration": tfStr("P12M")},
			want: "order.duration changes after VPS " + vpsTestId + " is ordered: the order settings are used only to order the VPS, " +
				"so this apply orders nothing and changes nothing on the VPS.",
		},
		"options and duration changed": {
			state:  ordered,
			plan:   order("P12M", sevenBackups),
			config: map[string]attr.Value{"order.options": sevenBackups, "order.duration": tfStr("P12M")},
			want: "order.options and order.duration change after VPS " + vpsTestId + " is ordered: the order settings are used only to order the VPS, " +
				"so this apply orders nothing and changes nothing on the VPS. Order an option from the OVHcloud Control Panel.",
		},
		"options set, none in the state": {
			state:  types.ObjectNull(vpsOrderAttrTypes()),
			plan:   order(vpsDefaultDuration, sevenBackups),
			config: map[string]attr.Value{"order.options": sevenBackups},
			want: "order.options changes after VPS " + vpsTestId + " is ordered: the order settings are used only to order the VPS, " +
				"so this apply orders nothing and changes nothing on the VPS. Order an option from the OVHcloud Control Panel.",
		},
		"imported, no order in the state nor the configuration": {
			state: types.ObjectNull(vpsOrderAttrTypes()),
			plan:  order(vpsDefaultDuration, types.SetNull(types.StringType)),
		},
		"imported, terms read from the billing": {
			state: order("P12M", types.SetNull(types.StringType)),
			plan:  order("P12M", types.SetNull(types.StringType)),
		},
		"options unchanged": {
			state:  ordered,
			plan:   ordered,
			config: map[string]attr.Value{"order.options": vpsTestOptionsSet("option-auto-backup-2027-1-model1")},
		},
		"options unknown": {
			state:  ordered,
			plan:   order(vpsDefaultDuration, types.SetUnknown(types.StringType)),
			config: map[string]attr.Value{"order.options": types.SetUnknown(types.StringType)},
		},
		"replacement": {
			state:  ordered,
			plan:   order(vpsDefaultDuration, sevenBackups),
			config: map[string]attr.Value{"order.options": sevenBackups, "plan_code": tfStr("vps-2027-model1")},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			api, actions := vpsTestUpdateAPI(t)
			state := vpsTestUpdateState(t, map[string]attr.Value{"order": c.state})
			planValues := map[string]attr.Value{"order": c.plan}
			if code, ok := c.config["plan_code"]; ok {
				planValues["plan_code"] = code
			}
			plan := vpsTestUpdateState(t, planValues)
			resp := vpsTestModifyPlanUpdate(t, api, state, vpsTestUpdateConfig(t, c.config), tfsdk.Plan(plan))
			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected error: %v", resp.Diagnostics)
			}
			var got []string
			for _, d := range resp.Diagnostics.Warnings() {
				if d.Summary() != "The order settings are not applied" {
					t.Errorf("unexpected warning %q: %s", d.Summary(), d.Detail())
					continue
				}
				got = append(got, d.Detail())
				if d, ok := d.(diag.DiagnosticWithPath); !ok || d.Path().String() != "order" {
					t.Errorf("warning %v is not on order", d)
				}
			}
			var want []string
			if c.want != "" {
				want = []string{c.want}
			}
			if !slices.Equal(got, want) {
				t.Errorf("warnings %q, want %q", got, want)
			}
			if got := actions.list(); len(got) != 0 {
				t.Errorf("got action requests %q, want none", got)
			}
		})
	}
}

// While its order is not delivered, a VPS warns of no order change: Update
// refuses any change.
func TestVPSResourceModifyPlanOrderNotDeliveredNoOrderWarning(t *testing.T) {
	api, _ := vpsTestUpdateAPI(t)
	options := vpsTestOptionsSet("option-auto-backup-2027-7-model1")
	state := vpsTestUpdateState(t, map[string]attr.Value{"id": vpsTfStringPtr(nil)})
	plan := vpsTestUpdateState(t, map[string]attr.Value{"id": vpsTfStringPtr(nil), "order.options": options})
	resp := vpsTestModifyPlanUpdate(t, api, state, vpsTestUpdateConfig(t, map[string]attr.Value{"order.options": options}), tfsdk.Plan(plan))
	if len(resp.Diagnostics) != 0 {
		t.Errorf("got diagnostics %v, want none", resp.Diagnostics)
	}
}

// The key and the script the configuration leaves out keep their state value:
// removing them plans nothing. An empty key reinstalls the VPS without a key;
// an empty script is only recorded.
func TestVPSResourcePlanSshKeyAndScript(t *testing.T) {
	const script = "#!/bin/sh\ntrue\n"
	reinstallWarning := "This apply reinstalls VPS " + vpsTestId + ", which erases its disk"
	prior := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(vpsTestSshKey, script)})
	for name, tc := range map[string]struct {
		sshKey, script attr.Value // nil: left out of the configuration
		reinstalls     bool
		// changes are the attributes the plan changes, current_state aside. A
		// reinstallation from image_name plans image_id null, and the script
		// the configuration leaves out null.
		changes []string
	}{
		"key and script removed":    {},
		"script removed":            {sshKey: tfStr(vpsTestSshKey)},
		"unchanged":                 {sshKey: tfStr(vpsTestSshKey), script: tfStr(script)},
		"key set to empty":          {sshKey: tfStr(""), reinstalls: true, changes: []string{"installation.from.image_id", "installation.post_installation_script", "installation.ssh_key"}},
		"key changed":               {sshKey: tfStr("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOther other"), reinstalls: true, changes: []string{"installation.from.image_id", "installation.post_installation_script", "installation.ssh_key"}},
		"script set to empty":       {script: tfStr(""), changes: []string{"installation.post_installation_script"}},
		"script changed":            {script: tfStr("#!/bin/sh\nfalse\n"), reinstalls: true, changes: []string{"installation.from.image_id", "installation.post_installation_script"}},
		"key removed, script empty": {script: tfStr(""), changes: []string{"installation.post_installation_script"}},
	} {
		t.Run(name, func(t *testing.T) {
			values := map[string]attr.Value{
				"plan_code":                    tfStr("vps-2025-model1"),
				"location.region":              tfStr("eu-west-sbg"),
				"display_name":                 tfStr("web-01"),
				"installation.from.image_name": tfStr("Debian 12"),
			}
			if tc.sshKey != nil {
				values["installation.ssh_key"] = tc.sshKey
			}
			if tc.script != nil {
				values["installation.post_installation_script"] = tc.script
			}
			plan := vpsTestPlan(t, values)
			config := tfsdk.Config{Schema: plan.Schema, Raw: plan.Raw}
			resp := vpsTestPlanThroughServer(t, prior, config)
			var warnings []string
			for _, d := range resp.Diagnostics {
				if d.Severity != tfprotov6.DiagnosticSeverityWarning {
					t.Fatalf("plan: %s: %s", d.Summary, d.Detail)
				}
				warnings = append(warnings, d.Detail)
			}
			if got := slices.Contains(warnings, reinstallWarning); got != tc.reinstalls {
				t.Errorf("reinstallation warning = %t, want %t: %q", got, tc.reinstalls, warnings)
			}
			planned, err := resp.PlannedState.Unmarshal(prior.Raw.Type())
			if err != nil {
				t.Fatal(err)
			}
			if got := vpsUpdatePlanned(planned, prior.Raw, config.Raw, false); got != tc.reinstalls {
				t.Errorf("update planned = %t, want %t", got, tc.reinstalls)
			}
			diffs, err := planned.Diff(prior.Raw)
			if err != nil {
				t.Fatal(err)
			}
			var changes []string
			for _, d := range diffs {
				// The leaf attributes only: a change also lists its objects.
				if p := vpsTestDottedPath(d.Path); !strings.HasPrefix(p, "current_state") && !slices.Contains(changes, p) &&
					d.Value1 != nil && !d.Value1.Type().Is(tftypes.Object{}) {
					changes = append(changes, p)
				}
			}
			if slices.Sort(changes); !slices.Equal(changes, tc.changes) {
				t.Errorf("plan changes %q, want %q", changes, tc.changes)
			}
		})
	}
}

// vpsTestDottedPath is a path of attribute names as a dotted string.
func vpsTestDottedPath(p *tftypes.AttributePath) string {
	var names []string
	for _, step := range p.Steps() {
		if name, ok := step.(tftypes.AttributeName); ok {
			names = append(names, string(name))
		}
	}
	return strings.Join(names, ".")
}

func TestVPSKeepStateWhenUnset(t *testing.T) {
	unknown := types.StringUnknown()
	for name, tc := range map[string]struct {
		config, state, plan, want types.String
	}{
		"left out":             {config: types.StringNull(), state: types.StringValue("k"), plan: unknown, want: types.StringValue("k")},
		"left out at creation": {config: types.StringNull(), state: types.StringNull(), plan: unknown, want: types.StringNull()},
		"set":                  {config: types.StringValue("n"), state: types.StringValue("k"), plan: types.StringValue("n"), want: types.StringValue("n")},
		"empty":                {config: types.StringValue(""), state: types.StringValue("k"), plan: types.StringValue(""), want: types.StringValue("")},
		"unknown at plan time": {config: unknown, state: types.StringValue("k"), plan: unknown, want: unknown},
	} {
		t.Run(name, func(t *testing.T) {
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			vpsKeepStateWhenUnset().PlanModifyString(context.Background(), planmodifier.StringRequest{
				ConfigValue: tc.config, StateValue: tc.state, PlanValue: tc.plan,
			}, resp)
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("planned %v, want %v", resp.PlanValue, tc.want)
			}
		})
	}
}

func TestVPSRebuildBody(t *testing.T) {
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		rebuild vpsRebuild
		want    string
	}{
		"key and script": {vpsRebuild{SshKey: str("k"), PostInstallScript: str("s"), SendPasswordByEmail: false},
			`{"imageId":"i","publicSshKey":"k","postInstallScript":"s","doNotSendPassword":true}`},
		"none":         {vpsRebuild{SendPasswordByEmail: true}, `{"imageId":"i"}`},
		"empty key":    {vpsRebuild{SshKey: str(""), SendPasswordByEmail: false}, `{"imageId":"i"}`},
		"empty script": {vpsRebuild{SshKey: str("k"), PostInstallScript: str(""), SendPasswordByEmail: true}, `{"imageId":"i","publicSshKey":"k","doNotSendPassword":false}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(tc.rebuild.body("i"))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("body %s, want %s", got, tc.want)
			}
		})
	}
}

// vpsTestCheckInstallationAsPlanned checks that the installation of the state
// is the planned one: Terraform refuses an apply whose result differs from a
// known planned value.
func vpsTestCheckInstallationAsPlanned(t *testing.T, state, plan tftypes.Value) {
	t.Helper()
	for _, name := range []string{"from.image_id", "from.image_name", "ssh_key", "post_installation_script", "send_password_by_email"} {
		dotted := "installation." + name
		if got, want := vpsTestValue(t, state, dotted), vpsTestValue(t, plan, dotted); got != want {
			t.Errorf("%s = %s after the update, planned %s", dotted, got, want)
		}
	}
}

// vpsTestUpdateWithConfig runs the Update of the resource from the state to the
// plan, with the configuration and a private state holding keys.
func vpsTestUpdateWithConfig(t *testing.T, api *vpsTestAPI, state tfsdk.State, plan tfsdk.Plan, config tfsdk.Plan, keys ...string) *resource.UpdateResponse {
	t.Helper()
	r := &vpsResource{config: api.config(t)}
	req := resource.UpdateRequest{
		Plan:   plan,
		Config: tfsdk.Config{Schema: config.Schema, Raw: config.Raw},
		State:  state,
	}
	vpsTestNewPrivate(t, &req.Private, keys...)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: state.Schema, Raw: state.Raw.Copy()}, Private: req.Private}
	r.Update(context.Background(), req, resp)
	return resp
}

// A script removed from the configuration is not run by a reinstallation
// planned for another reason: the plan sets it null, so that setting it back
// reinstalls the VPS. The key left out is kept.
func TestVPSResourceScriptRemovedThenReinstalled(t *testing.T) {
	const script = "#!/bin/sh\ntrue\n"
	const oldKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"
	reinstallWarning := "This apply reinstalls VPS " + vpsTestId + ", which erases its disk"
	api, actions := vpsTestUpdateAPI(t)
	state := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(oldKey, script)})

	// The key changes, the script is removed: the framework plans the
	// script of the state (vpsKeepStateWhenUnset).
	config := vpsTestUpdateConfig(t, map[string]attr.Value{"installation.ssh_key": tfStr(vpsTestSshKey)})
	planned := vpsTestModifyPlanUpdate(t, api, state, config,
		tfsdk.Plan(vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(vpsTestSshKey, script)})),
		vpsPrivateInstallationKnown)
	if planned.Diagnostics.HasError() {
		t.Fatalf("unexpected plan error: %v", planned.Diagnostics)
	}
	if !slices.ContainsFunc(planned.Diagnostics.Warnings(), func(d diag.Diagnostic) bool { return d.Detail() == reinstallWarning }) {
		t.Errorf("warnings %v, want %q", planned.Diagnostics.Warnings(), reinstallWarning)
	}
	if got := vpsTestValue(t, planned.Plan.Raw, "installation.post_installation_script"); got != "<null>" {
		t.Fatalf("installation.post_installation_script planned %s, want <null>", got)
	}

	resp := vpsTestUpdateWithConfig(t, api, state, planned.Plan, config, vpsPrivateInstallationKnown)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected update error: %v", resp.Diagnostics)
	}
	requests := actions.list()
	if got := vpsTestActionNames(requests); !slices.Equal(got, []string{"POST /rebuild"}) {
		t.Fatalf("got requests %q, want the reinstallation", got)
	}
	vpsTestCheckBody(t, "rebuild", vpsTestActionBody(t, requests, "POST /rebuild"),
		`{"imageId":"`+vpsTestDebianId+`","publicSshKey":"`+vpsTestSshKey+`","doNotSendPassword":false}`)
	vpsTestCheckInstallationAsPlanned(t, resp.State.Raw, planned.Plan.Raw)
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{
		"installation.ssh_key":                  vpsTestSshKey,
		"installation.post_installation_script": "<null>",
	})

	// Setting the script back reinstalls the VPS.
	reinstalled := tfsdk.State{Schema: resp.State.Schema, Raw: resp.State.Raw}
	back := vpsTestModifyPlanUpdate(t, api, reinstalled,
		vpsTestUpdateConfig(t, map[string]attr.Value{
			"installation.ssh_key":                  tfStr(vpsTestSshKey),
			"installation.post_installation_script": tfStr(script),
		}),
		tfsdk.Plan(vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(vpsTestSshKey, script)})),
		vpsTestPrivateKeys(t, resp.Private)...)
	if back.Diagnostics.HasError() {
		t.Fatalf("unexpected plan error: %v", back.Diagnostics)
	}
	if !slices.ContainsFunc(back.Diagnostics.Warnings(), func(d diag.Diagnostic) bool { return d.Detail() == reinstallWarning }) {
		t.Errorf("setting the script back: warnings %v, want %q", back.Diagnostics.Warnings(), reinstallWarning)
	}
}

// When the reinstallation is only possible, the script the configuration
// leaves out is planned unknown: the plan made at apply time sets it null if
// the VPS is reinstalled, or keeps it.
func TestVPSResourceScriptRemovedMayReinstall(t *testing.T) {
	const script = "#!/bin/sh\ntrue\n"
	const oldKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOld old"
	unknown := ovhtypes.TfStringValue{StringValue: types.StringUnknown()}
	api, _ := vpsTestUpdateAPI(t)
	state := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(oldKey, script)})

	atPlan := vpsTestModifyPlanUpdate(t, api, state,
		vpsTestUpdateConfig(t, map[string]attr.Value{"installation.ssh_key": unknown}),
		tfsdk.Plan(vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationOf(unknown, tfStr(script))})),
		vpsPrivateInstallationKnown)
	if atPlan.Diagnostics.HasError() {
		t.Fatalf("unexpected plan error: %v", atPlan.Diagnostics)
	}
	if got := vpsTestValue(t, atPlan.Plan.Raw, "installation.post_installation_script"); got != "<unknown>" {
		t.Fatalf("installation.post_installation_script planned %s, want <unknown>", got)
	}

	for name, tc := range map[string]struct {
		key, want string
	}{
		"reinstalled":     {vpsTestSshKey, "<null>"},
		"not reinstalled": {oldKey, script},
	} {
		t.Run(name, func(t *testing.T) {
			config := vpsTestUpdateConfig(t, map[string]attr.Value{"installation.ssh_key": tfStr(tc.key)})
			atApply := vpsTestModifyPlanUpdate(t, api, state, config,
				tfsdk.Plan(vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallationWith(tc.key, script)})),
				vpsPrivateInstallationKnown)
			if atApply.Diagnostics.HasError() {
				t.Fatalf("unexpected apply plan error: %v", atApply.Diagnostics)
			}
			vpsTestCheckPlansConsistent(t, atPlan.Plan.Raw, atApply.Plan.Raw)
			if got := vpsTestValue(t, atApply.Plan.Raw, "installation.post_installation_script"); got != tc.want {
				t.Errorf("installation.post_installation_script planned %s at apply, want %s", got, tc.want)
			}
			resp := vpsTestUpdateWithConfig(t, api, state, atApply.Plan, config, vpsPrivateInstallationKnown)
			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected update error: %v", resp.Diagnostics)
			}
			vpsTestCheckInstallationAsPlanned(t, resp.State.Raw, atApply.Plan.Raw)
		})
	}
}

// A reinstallation whose task cannot be read any more is not still running:
// the error tells it, and the state holds the new installation.
func TestVPSResourceUpdateRebuildWaitFails(t *testing.T) {
	api, actions := vpsTestUpdateAPI(t)
	api.handle("POST "+vpsTestBase+"/rebuild", func(body []byte) any {
		actions.add("POST "+vpsTestBase+"/rebuild", body)
		return map[string]any{"id": 7, "type": "reinstallVm", "state": "todo"}
	})
	api.handle("GET "+vpsTestTaskPath(7), func([]byte) any {
		return vpsTestStatus{code: http.StatusForbidden, message: "This call has not been granted"}
	})
	state := vpsTestUpdateState(t, nil)
	plan := vpsTestUpdateState(t, map[string]attr.Value{"installation": vpsTestInstallation(tfStr(vpsTestSshKey))})

	resp := vpsTestUpdatePending(t, api, state, plan, vpsPrivateInstallationPending)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error: the task of the reinstallation cannot be read")
	}
	d := resp.Diagnostics.Errors()[0]
	if want := "Error waiting for the reinstallation of VPS " + vpsTestId; d.Summary() != want {
		t.Errorf("error %q, want %q", d.Summary(), want)
	}
	for _, want := range []string{"accepted the reinstallation", "the state holds the new installation", "403", "This call has not been granted"} {
		if !strings.Contains(d.Detail(), want) {
			t.Errorf("detail %q lacks %q", d.Detail(), want)
		}
	}
	vpsTestCheckValues(t, resp.State.Raw, map[string]string{"installation.ssh_key": vpsTestSshKey})
	if vpsTestPending(t, resp.Private) {
		t.Error("installation_pending is still set: the next plan would reinstall the VPS again")
	}
	if !vpsTestHasKey(t, resp.Private, vpsPrivateInstallationKnown) {
		t.Error("installation_known is not set after the reinstallation")
	}
}
