package ovh

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

func blockVolumeUpdateTargetSpecKeys(t *testing.T, payload *CloudStorageBlockVolumeUpdatePayload) (map[string]json.RawMessage, string) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal update payload: %v", err)
	}

	var body struct {
		Checksum   string                     `json:"checksum"`
		TargetSpec map[string]json.RawMessage `json:"targetSpec"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal update payload: %v", err)
	}

	return body.TargetSpec, body.Checksum
}

func TestCloudStorageBlockVolumeToUpdate_SendsOnlyMutableFields(t *testing.T) {
	model := CloudStorageBlockVolumeModel{
		Name:             ovhtypes.NewTfStringValue("test-volume"),
		Size:             types.Int64Value(20),
		Region:           ovhtypes.NewTfStringValue("GRA9"),
		AvailabilityZone: ovhtypes.NewTfStringValue("eu-west-gra-a"),
		VolumeType:       ovhtypes.NewTfStringValue("CLASSIC"),
		Encryption: types.ObjectValueMust(
			BlockVolumeEncryptionAttrTypes(),
			map[string]attr.Value{
				"enabled": types.BoolValue(true),
				"kms":     types.ObjectNull(BlockVolumeEncryptionKMSAttrTypes()),
			},
		),
		CreateFrom: types.ObjectValueMust(
			CreateFromAttrTypes(),
			map[string]attr.Value{
				"backup_id":   ovhtypes.NewTfStringValue("backup-1"),
				"snapshot_id": ovhtypes.TfStringValue{StringValue: types.StringNull()},
				"image_id":    ovhtypes.TfStringValue{StringValue: types.StringNull()},
			},
		),
	}

	spec, checksum := blockVolumeUpdateTargetSpecKeys(t, model.ToUpdate("checksum-123"))

	if checksum != "checksum-123" {
		t.Fatalf("unexpected checksum: got %q", checksum)
	}

	got := make([]string, 0, len(spec))
	for k := range spec {
		got = append(got, k)
	}
	sort.Strings(got)

	want := []string{"name", "size", "volumeType"}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected targetSpec keys: got %v, want %v", got, want)
	}

	if string(spec["name"]) != `"test-volume"` {
		t.Fatalf("unexpected targetSpec.name: got %s", spec["name"])
	}
	if string(spec["size"]) != "20" {
		t.Fatalf("unexpected targetSpec.size: got %s", spec["size"])
	}
	if string(spec["volumeType"]) != `"CLASSIC"` {
		t.Fatalf("unexpected targetSpec.volumeType: got %s", spec["volumeType"])
	}
}

func TestCloudStorageBlockVolumeToUpdate_AlwaysCarriesNameAndSize(t *testing.T) {
	model := CloudStorageBlockVolumeModel{
		Name:       ovhtypes.NewTfStringValue(""),
		Size:       types.Int64Value(0),
		VolumeType: ovhtypes.NewTfStringValue("HIGH_SPEED"),
	}

	spec, _ := blockVolumeUpdateTargetSpecKeys(t, model.ToUpdate("checksum-123"))

	for _, key := range []string{"name", "size"} {
		if _, ok := spec[key]; !ok {
			t.Fatalf("targetSpec.%s must always be on the wire: a real PUT clears an absent field", key)
		}
	}
}

func TestCloudStorageBlockVolumeToUpdate_OmitsEmptyVolumeType(t *testing.T) {
	model := CloudStorageBlockVolumeModel{
		Name:       ovhtypes.NewTfStringValue("test-volume"),
		Size:       types.Int64Value(20),
		VolumeType: ovhtypes.TfStringValue{StringValue: types.StringNull()},
		CurrentState: types.ObjectValueMust(
			BlockVolumeCurrentStateAttrTypes(),
			map[string]attr.Value{
				"location": types.ObjectValueMust(
					map[string]attr.Type{"region": ovhtypes.TfStringType{}, "availability_zone": ovhtypes.TfStringType{}},
					map[string]attr.Value{
						"region":            ovhtypes.NewTfStringValue("GRA9"),
						"availability_zone": ovhtypes.NewTfStringValue("eu-west-gra-a"),
					},
				),
				"name":               ovhtypes.NewTfStringValue("test-volume"),
				"size":               types.Int64Value(20),
				"volume_type":        ovhtypes.NewTfStringValue("CLASSIC"),
				"bootable":           types.BoolValue(false),
				"status":             ovhtypes.NewTfStringValue("available"),
				"encryption":         types.ObjectNull(BlockVolumeEncryptionAttrTypes()),
				"attached_instances": types.ListNull(types.ObjectType{AttrTypes: BlockVolumeAttachedInstanceAttrTypes()}),
			},
		),
	}

	spec, _ := blockVolumeUpdateTargetSpecKeys(t, model.ToUpdate("checksum-123"))

	if v, ok := spec["volumeType"]; ok {
		t.Fatalf("empty volume_type must not reach the PUT (not a VolumeTypeEnum member), got %s", v)
	}
}

func TestCloudStorageBlockVolumeSchema_EncryptionEnabledRequiresReplace(t *testing.T) {
	r := &cloudStorageBlockVolumeResource{}
	var resp resource.SchemaResponse

	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)

	encryptionAttr, ok := resp.Schema.Attributes["encryption"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("expected encryption attribute to be SingleNestedAttribute, got %T", resp.Schema.Attributes["encryption"])
	}

	enabledAttr, ok := encryptionAttr.Attributes["enabled"].(schema.BoolAttribute)
	if !ok {
		t.Fatalf("expected encryption.enabled attribute to be BoolAttribute, got %T", encryptionAttr.Attributes["enabled"])
	}

	if len(enabledAttr.PlanModifiers) == 0 {
		t.Fatal("expected encryption.enabled to have RequiresReplace plan modifier")
	}
}

func blockVolumeSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	(&cloudStorageBlockVolumeResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp.Schema
}

// size defaults to the source size with create_from.backup_id or snapshot_id,
// so an omitted size must plan as the stored value instead of a diff.
func TestCloudStorageBlockVolumeSchema_SizeIsOptionalComputedAndKeepsState(t *testing.T) {
	sizeAttr, ok := blockVolumeSchema(t).Attributes["size"].(schema.Int64Attribute)
	if !ok {
		t.Fatal("expected size to be an Int64Attribute")
	}
	if sizeAttr.Required || !sizeAttr.Optional || !sizeAttr.Computed {
		t.Fatalf("expected size Optional+Computed, got Required=%t Optional=%t Computed=%t", sizeAttr.Required, sizeAttr.Optional, sizeAttr.Computed)
	}
	if len(sizeAttr.PlanModifiers) == 0 {
		t.Fatal("expected size to keep its state value when unset (UseStateForUnknown)")
	}
}

// The API fills encryption.kms from the source, so a configured
// encryption without kms must accept the key the API returns.
func TestCloudStorageBlockVolumeSchema_EncryptionKMSIsComputed(t *testing.T) {
	encryptionAttr := blockVolumeSchema(t).Attributes["encryption"].(schema.SingleNestedAttribute)
	kmsAttr, ok := encryptionAttr.Attributes["kms"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatal("expected encryption.kms to be a SingleNestedAttribute")
	}
	if !kmsAttr.Optional || !kmsAttr.Computed {
		t.Fatalf("expected encryption.kms Optional+Computed, got Optional=%t Computed=%t", kmsAttr.Optional, kmsAttr.Computed)
	}
}

func TestCloudStorageBlockVolumeToCreate_OmitsUnknownSize(t *testing.T) {
	model := CloudStorageBlockVolumeModel{
		Name:             ovhtypes.NewTfStringValue("restored"),
		Size:             types.Int64Unknown(),
		Region:           ovhtypes.NewTfStringValue("GRA9"),
		AvailabilityZone: ovhtypes.TfStringValue{StringValue: types.StringUnknown()},
		VolumeType:       ovhtypes.TfStringValue{StringValue: types.StringUnknown()},
		Encryption:       types.ObjectUnknown(BlockVolumeEncryptionAttrTypes()),
		CreateFrom: types.ObjectValueMust(
			CreateFromAttrTypes(),
			map[string]attr.Value{
				"backup_id":   ovhtypes.NewTfStringValue("backup-1"),
				"snapshot_id": ovhtypes.TfStringValue{StringValue: types.StringNull()},
				"image_id":    ovhtypes.TfStringValue{StringValue: types.StringNull()},
			},
		),
	}

	raw, err := json.Marshal(model.ToCreate())
	if err != nil {
		t.Fatalf("marshal create payload: %v", err)
	}
	var body struct {
		TargetSpec map[string]json.RawMessage `json:"targetSpec"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal create payload: %v", err)
	}

	for _, key := range []string{"size", "volumeType", "encryption"} {
		if v, ok := body.TargetSpec[key]; ok {
			t.Fatalf("targetSpec.%s must be left to the source when unset, got %s", key, v)
		}
	}
	if string(body.TargetSpec["createFrom"]) != `{"backupId":"backup-1"}` {
		t.Fatalf("unexpected targetSpec.createFrom: got %s", body.TargetSpec["createFrom"])
	}
}

func TestCloudStorageBlockVolumeMergeWith_ReadsSizeAndEncryptionFromSource(t *testing.T) {
	model := CloudStorageBlockVolumeModel{
		Size:       types.Int64Unknown(),
		Encryption: types.ObjectUnknown(BlockVolumeEncryptionAttrTypes()),
		CreateFrom: types.ObjectValueMust(
			CreateFromAttrTypes(),
			map[string]attr.Value{
				"backup_id":   ovhtypes.TfStringValue{StringValue: types.StringNull()},
				"snapshot_id": ovhtypes.NewTfStringValue("snapshot-1"),
				"image_id":    ovhtypes.TfStringValue{StringValue: types.StringNull()},
			},
		),
	}

	response := &CloudStorageBlockVolumeAPIResponse{
		Id:             "volume-1",
		ResourceStatus: "READY",
		TargetSpec: &CloudStorageBlockVolumeTarget{
			Location:   &CloudStorageBlockVolumeLocation{Region: "GRA9"},
			Name:       "restored",
			Size:       50,
			VolumeType: "HIGH_SPEED",
			Encryption: &CloudStorageBlockVolumeEncryption{
				Enabled: true,
				Kms:     &CloudStorageBlockVolumeEncryptionKMS{DomainID: "domain-1", ServiceKeyID: "key-1"},
			},
			CreateFrom: &CloudStorageBlockVolumeCreateFrom{SnapshotID: "snapshot-1"},
		},
	}

	model.MergeWith(context.Background(), response)

	if model.Size.ValueInt64() != 50 {
		t.Fatalf("expected size from targetSpec, got %s", model.Size)
	}

	wantEncryption := types.ObjectValueMust(
		BlockVolumeEncryptionAttrTypes(),
		map[string]attr.Value{
			"enabled": types.BoolValue(true),
			"kms": types.ObjectValueMust(
				BlockVolumeEncryptionKMSAttrTypes(),
				map[string]attr.Value{
					"domain_id":      ovhtypes.NewTfStringValue("domain-1"),
					"service_key_id": ovhtypes.NewTfStringValue("key-1"),
				},
			),
		},
	)
	if !model.Encryption.Equal(wantEncryption) {
		t.Fatalf("expected encryption from the source, got %s", model.Encryption)
	}
}

func blockVolumeKMSObject(domainID, serviceKeyID string) types.Object {
	return types.ObjectValueMust(
		BlockVolumeEncryptionKMSAttrTypes(),
		map[string]attr.Value{
			"domain_id":      ovhtypes.NewTfStringValue(domainID),
			"service_key_id": ovhtypes.NewTfStringValue(serviceKeyID),
		},
	)
}

func TestCloudStorageBlockVolumePlan_EncryptionKMS(t *testing.T) {
	ctx := context.Background()

	var schemaResponse resource.SchemaResponse
	(&cloudStorageBlockVolumeResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	volumeType := schemaResponse.Schema.Type().TerraformType(ctx).(tftypes.Object)
	encryptionType := volumeType.AttributeTypes["encryption"].(tftypes.Object)
	kmsType := encryptionType.AttributeTypes["kms"].(tftypes.Object)

	kmsNull := tftypes.NewValue(kmsType, nil)
	keyInState := tftypes.NewValue(kmsType, map[string]tftypes.Value{
		"domain_id":      tftypes.NewValue(tftypes.String, "11111111-1111-1111-1111-111111111111"),
		"service_key_id": tftypes.NewValue(tftypes.String, "22222222-2222-2222-2222-222222222222"),
	})
	otherKey := tftypes.NewValue(kmsType, map[string]tftypes.Value{
		"domain_id":      tftypes.NewValue(tftypes.String, "33333333-3333-3333-3333-333333333333"),
		"service_key_id": tftypes.NewValue(tftypes.String, "44444444-4444-4444-4444-444444444444"),
	})

	volumeValue := func(name string, encryptionEnabled bool, kms tftypes.Value, attributesFilledByTheAPI map[string]tftypes.Value) tftypes.Value {
		attributes := make(map[string]tftypes.Value, len(volumeType.AttributeTypes))
		for attributeName, attributeType := range volumeType.AttributeTypes {
			attributes[attributeName] = tftypes.NewValue(attributeType, nil)
		}
		attributes["service_name"] = tftypes.NewValue(tftypes.String, "project")
		attributes["name"] = tftypes.NewValue(tftypes.String, name)
		attributes["size"] = tftypes.NewValue(tftypes.Number, 10)
		attributes["region"] = tftypes.NewValue(tftypes.String, "GRA9")
		attributes["encryption"] = tftypes.NewValue(encryptionType, map[string]tftypes.Value{
			"enabled": tftypes.NewValue(tftypes.Bool, encryptionEnabled),
			"kms":     kms,
		})
		maps.Copy(attributes, attributesFilledByTheAPI)
		return tftypes.NewValue(volumeType, attributes)
	}
	attributesFilledByTheAPI := map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, "volume-id"),
		"availability_zone": tftypes.NewValue(tftypes.String, "any"),
		"volume_type":       tftypes.NewValue(tftypes.String, "CLASSIC"),
		"checksum":          tftypes.NewValue(tftypes.String, "checksum"),
		"resource_status":   tftypes.NewValue(tftypes.String, "READY"),
	}

	tests := []struct {
		name                    string
		stateEncryptionEnabled  bool
		stateKMS                tftypes.Value
		configEncryptionEnabled bool
		configKMS               tftypes.Value
		wantPlannedKMS          tftypes.Value
		wantReplacement         bool
	}{
		{
			name:                    "key filled by the API from a source backup or snapshot, omitted in config",
			stateEncryptionEnabled:  true,
			stateKMS:                keyInState,
			configEncryptionEnabled: true,
			configKMS:               kmsNull,
			wantPlannedKMS:          keyInState,
		},
		{
			name:           "no key anywhere",
			stateKMS:       kmsNull,
			configKMS:      kmsNull,
			wantPlannedKMS: kmsNull,
		},
		{
			name:                    "configured key unchanged",
			stateEncryptionEnabled:  true,
			stateKMS:                keyInState,
			configEncryptionEnabled: true,
			configKMS:               keyInState,
			wantPlannedKMS:          keyInState,
		},
		{
			name:                    "configured key changed",
			stateEncryptionEnabled:  true,
			stateKMS:                keyInState,
			configEncryptionEnabled: true,
			configKMS:               otherKey,
			wantPlannedKMS:          otherKey,
			wantReplacement:         true,
		},
		{
			name:                    "key added to a volume without one",
			stateEncryptionEnabled:  true,
			stateKMS:                kmsNull,
			configEncryptionEnabled: true,
			configKMS:               otherKey,
			wantPlannedKMS:          otherKey,
			wantReplacement:         true,
		},
		{
			name:                    "encryption enabled on a plain volume",
			stateKMS:                kmsNull,
			configEncryptionEnabled: true,
			configKMS:               kmsNull,
			wantPlannedKMS:          kmsNull,
			wantReplacement:         true,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			proposedKMS := testCase.configKMS
			if proposedKMS.IsNull() {
				proposedKMS = testCase.stateKMS
			}
			priorState, err := tfprotov6.NewDynamicValue(volumeType,
				volumeValue("original", testCase.stateEncryptionEnabled, testCase.stateKMS, attributesFilledByTheAPI))
			if err != nil {
				t.Fatal(err)
			}
			proposedNewState, err := tfprotov6.NewDynamicValue(volumeType,
				volumeValue("renamed", testCase.configEncryptionEnabled, proposedKMS, attributesFilledByTheAPI))
			if err != nil {
				t.Fatal(err)
			}
			config, err := tfprotov6.NewDynamicValue(volumeType,
				volumeValue("renamed", testCase.configEncryptionEnabled, testCase.configKMS, nil))
			if err != nil {
				t.Fatal(err)
			}

			planResponse, err := providerserver.NewProtocol6(&OvhProvider{})().PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
				TypeName:         "ovh_cloud_storage_block_volume",
				PriorState:       &priorState,
				ProposedNewState: &proposedNewState,
				Config:           &config,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, diagnostic := range planResponse.Diagnostics {
				t.Fatalf("plan diagnostic: %s: %s", diagnostic.Summary, diagnostic.Detail)
			}

			plannedState, err := planResponse.PlannedState.Unmarshal(volumeType)
			if err != nil {
				t.Fatal(err)
			}
			plannedKMS, _, err := tftypes.WalkAttributePath(plannedState, tftypes.NewAttributePath().WithAttributeName("encryption").WithAttributeName("kms"))
			if err != nil {
				t.Fatal(err)
			}
			if !plannedKMS.(tftypes.Value).Equal(testCase.wantPlannedKMS) {
				t.Fatalf("planned encryption.kms: got %s, want %s", plannedKMS, testCase.wantPlannedKMS)
			}
			if gotReplacement := len(planResponse.RequiresReplace) > 0; gotReplacement != testCase.wantReplacement {
				t.Fatalf("replacement: got %t (paths %v), want %t", gotReplacement, planResponse.RequiresReplace, testCase.wantReplacement)
			}
		})
	}
}

func TestCloudStorageBlockVolumeMergeWith_EncryptionKMS(t *testing.T) {
	planWithKMSOmitted := types.ObjectValueMust(
		BlockVolumeEncryptionAttrTypes(),
		map[string]attr.Value{
			"enabled": types.BoolValue(true),
			"kms":     types.ObjectUnknown(BlockVolumeEncryptionKMSAttrTypes()),
		},
	)
	inheritedKey := &CloudStorageBlockVolumeEncryptionKMS{
		DomainID:     "11111111-1111-1111-1111-111111111111",
		ServiceKeyID: "22222222-2222-2222-2222-222222222222",
	}

	tests := []struct {
		name                 string
		targetSpecEncryption *CloudStorageBlockVolumeEncryption
		wantKMS              types.Object
	}{
		{
			name:                 "API returns the inherited key",
			targetSpecEncryption: &CloudStorageBlockVolumeEncryption{Enabled: true, Kms: inheritedKey},
			wantKMS:              blockVolumeKMSObject(inheritedKey.DomainID, inheritedKey.ServiceKeyID),
		},
		{
			name:                 "API returns encryption without a key",
			targetSpecEncryption: &CloudStorageBlockVolumeEncryption{Enabled: true},
			wantKMS:              types.ObjectNull(BlockVolumeEncryptionKMSAttrTypes()),
		},
		{
			name:                 "API returns no encryption",
			targetSpecEncryption: nil,
			wantKMS:              types.ObjectNull(BlockVolumeEncryptionKMSAttrTypes()),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := CloudStorageBlockVolumeModel{Encryption: planWithKMSOmitted}

			model.MergeWith(context.Background(), &CloudStorageBlockVolumeAPIResponse{
				TargetSpec: &CloudStorageBlockVolumeTarget{
					Location:   &CloudStorageBlockVolumeLocation{Region: "GRA9"},
					Encryption: tc.targetSpecEncryption,
				},
			})

			attrs := model.Encryption.Attributes()
			if !attrs["kms"].Equal(tc.wantKMS) {
				t.Fatalf("encryption.kms: got %s, want %s", attrs["kms"], tc.wantKMS)
			}
			if !attrs["enabled"].Equal(types.BoolValue(true)) {
				t.Fatalf("encryption.enabled: got %s, want true", attrs["enabled"])
			}
		})
	}
}
