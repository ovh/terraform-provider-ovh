package ovh

import (
	"context"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

// CloudStorageBlockVolumeModel represents the Terraform model for the block storage resource
type CloudStorageBlockVolumeModel struct {
	ServiceName      ovhtypes.TfStringValue `tfsdk:"service_name"`
	Name             ovhtypes.TfStringValue `tfsdk:"name"`
	Size             types.Int64            `tfsdk:"size"`
	Region           ovhtypes.TfStringValue `tfsdk:"region"`
	AvailabilityZone ovhtypes.TfStringValue `tfsdk:"availability_zone"`
	VolumeType       ovhtypes.TfStringValue `tfsdk:"volume_type"`
	Encryption       types.Object           `tfsdk:"encryption"`
	CreateFrom       types.Object           `tfsdk:"create_from"`

	// Provider only: the API does not know it.
	ForceDestroy types.Bool `tfsdk:"force_destroy"`

	Id             ovhtypes.TfStringValue `tfsdk:"id"`
	Checksum       ovhtypes.TfStringValue `tfsdk:"checksum"`
	CreatedAt      ovhtypes.TfStringValue `tfsdk:"created_at"`
	UpdatedAt      ovhtypes.TfStringValue `tfsdk:"updated_at"`
	ResourceStatus ovhtypes.TfStringValue `tfsdk:"resource_status"`
	CurrentState   types.Object           `tfsdk:"current_state"`
}

// API response types
type CloudStorageBlockVolumeAPIResponse struct {
	Id             string                               `json:"id"`
	Checksum       string                               `json:"checksum"`
	CreatedAt      string                               `json:"createdAt"`
	UpdatedAt      string                               `json:"updatedAt"`
	ResourceStatus string                               `json:"resourceStatus"`
	CurrentState   *CloudStorageBlockVolumeCurrentState `json:"currentState,omitempty"`
	TargetSpec     *CloudStorageBlockVolumeTarget       `json:"targetSpec,omitempty"`
}

type CloudStorageBlockVolumeCurrentState struct {
	Location          *CloudStorageBlockVolumeLocation          `json:"location,omitempty"`
	Name              string                                    `json:"name,omitempty"`
	Size              int64                                     `json:"size,omitempty"`
	VolumeType        string                                    `json:"volumeType,omitempty"`
	Bootable          *bool                                     `json:"bootable,omitempty"`
	Status            string                                    `json:"status,omitempty"`
	Encryption        *CloudStorageBlockVolumeEncryption        `json:"encryption,omitempty"`
	AttachedInstances []CloudStorageBlockVolumeAttachedInstance `json:"attachedInstances,omitempty"`
}

type CloudStorageBlockVolumeEncryption struct {
	Enabled bool                                  `json:"enabled"`
	Kms     *CloudStorageBlockVolumeEncryptionKMS `json:"kms,omitempty"`
}

// CloudStorageBlockVolumeEncryptionKMS references a customer-managed OKMS key (CMK).
// Set at creation only; the API never allows updating it.
type CloudStorageBlockVolumeEncryptionKMS struct {
	DomainID     string `json:"domainId"`
	ServiceKeyID string `json:"serviceKeyId"`
}

type CloudStorageBlockVolumeAttachedInstance struct {
	Id string `json:"id"`
}

type CloudStorageBlockVolumeCreateFrom struct {
	BackupID   string `json:"backupId,omitempty"`
	SnapshotID string `json:"snapshotId,omitempty"`
	ImageID    string `json:"imageId,omitempty"`
}

type CloudStorageBlockVolumeTarget struct {
	Location   *CloudStorageBlockVolumeLocation   `json:"location,omitempty"`
	Name       string                             `json:"name,omitempty"`
	Size       int64                              `json:"size,omitempty"`
	VolumeType string                             `json:"volumeType,omitempty"`
	Encryption *CloudStorageBlockVolumeEncryption `json:"encryption,omitempty"`
	CreateFrom *CloudStorageBlockVolumeCreateFrom `json:"createFrom,omitempty"`
}

type CloudStorageBlockVolumeLocation struct {
	Region           string `json:"region,omitempty"`
	AvailabilityZone string `json:"availabilityZone,omitempty"`
}

// Create payload
type CloudStorageBlockVolumeCreatePayload struct {
	TargetSpec *CloudStorageBlockVolumeTarget `json:"targetSpec"`
}

// Update payload
type CloudStorageBlockVolumeUpdatePayload struct {
	Checksum   string                               `json:"checksum"`
	TargetSpec *CloudStorageBlockVolumeUpdateTarget `json:"targetSpec"`
}

// The update endpoint is a real PUT: a field absent from the body is cleared,
// not kept. Hence no omitempty on name/size. The API's update model accepts
// only these three; location, encryption and createFrom are immutable and are
// carried over from the stored row, so they must never be sent.
// volumeType keeps omitempty because "" is not a VolumeTypeEnum member: see ToUpdate.
type CloudStorageBlockVolumeUpdateTarget struct {
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	VolumeType string `json:"volumeType,omitempty"`
}

// nullableTfString returns a null TfStringValue for empty strings, so unset
// optional fields stay null in state instead of becoming "".
func nullableTfString(s string) ovhtypes.TfStringValue {
	if s == "" {
		return ovhtypes.TfStringValue{StringValue: types.StringNull()}
	}
	return ovhtypes.TfStringValue{StringValue: types.StringValue(s)}
}

// CreateFromAttrTypes returns the attribute types for the create_from object
func CreateFromAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"backup_id":   ovhtypes.TfStringType{},
		"snapshot_id": ovhtypes.TfStringType{},
		"image_id":    ovhtypes.TfStringType{},
	}
}

// BlockVolumeEncryptionAttrTypes returns the attribute types for the encryption object
func BlockVolumeEncryptionAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled": types.BoolType,
		"kms":     types.ObjectType{AttrTypes: BlockVolumeEncryptionKMSAttrTypes()},
	}
}

// BlockVolumeEncryptionKMSAttrTypes returns the attribute types for the encryption.kms object
func BlockVolumeEncryptionKMSAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"domain_id":      ovhtypes.TfStringType{},
		"service_key_id": ovhtypes.TfStringType{},
	}
}

// The plan leaves enabled and kms unknown when the config omits them; a response
// without encryption must not keep them unknown after apply.
func blockVolumeEncryptionWithUnknownsAsNull(encryption types.Object) types.Object {
	attrs := maps.Clone(encryption.Attributes())
	if attrs["enabled"].IsUnknown() {
		attrs["enabled"] = types.BoolNull()
	}
	if attrs["kms"].IsUnknown() {
		attrs["kms"] = types.ObjectNull(BlockVolumeEncryptionKMSAttrTypes())
	}

	obj, _ := types.ObjectValue(BlockVolumeEncryptionAttrTypes(), attrs)
	return obj
}

// buildBlockVolumeEncryptionKMSObject builds the encryption.kms object value from the API
// representation, returning a null object when kms is not set (plain/OMK volumes).
func buildBlockVolumeEncryptionKMSObject(kms *CloudStorageBlockVolumeEncryptionKMS) types.Object {
	if kms == nil {
		return types.ObjectNull(BlockVolumeEncryptionKMSAttrTypes())
	}

	obj, _ := types.ObjectValue(
		BlockVolumeEncryptionKMSAttrTypes(),
		map[string]attr.Value{
			"domain_id":      ovhtypes.TfStringValue{StringValue: types.StringValue(kms.DomainID)},
			"service_key_id": ovhtypes.TfStringValue{StringValue: types.StringValue(kms.ServiceKeyID)},
		},
	)
	return obj
}

// ToCreate converts the Terraform model to the API create payload
func (m *CloudStorageBlockVolumeModel) ToCreate() *CloudStorageBlockVolumeCreatePayload {
	target := &CloudStorageBlockVolumeTarget{
		Location:   &CloudStorageBlockVolumeLocation{Region: m.Region.ValueString()},
		Name:       m.Name.ValueString(),
		Size:       m.Size.ValueInt64(),
		VolumeType: m.VolumeType.ValueString(),
	}

	if !m.AvailabilityZone.IsNull() && !m.AvailabilityZone.IsUnknown() {
		target.Location.AvailabilityZone = m.AvailabilityZone.ValueString()
	}

	if !m.Encryption.IsNull() && !m.Encryption.IsUnknown() {
		attrs := m.Encryption.Attributes()
		if enabledVal, ok := attrs["enabled"]; ok {
			if boolVal, ok := enabledVal.(types.Bool); ok && !boolVal.IsNull() && !boolVal.IsUnknown() {
				target.Encryption = &CloudStorageBlockVolumeEncryption{
					Enabled: boolVal.ValueBool(),
				}
			}
		}

		if target.Encryption != nil {
			if kmsVal, ok := attrs["kms"]; ok {
				if kmsObj, ok := kmsVal.(types.Object); ok && !kmsObj.IsNull() && !kmsObj.IsUnknown() {
					kmsAttrs := kmsObj.Attributes()

					var domainID, serviceKeyID string
					if v, ok := kmsAttrs["domain_id"]; ok {
						if strVal, ok := v.(ovhtypes.TfStringValue); ok && !strVal.IsNull() && !strVal.IsUnknown() {
							domainID = strVal.ValueString()
						}
					}
					if v, ok := kmsAttrs["service_key_id"]; ok {
						if strVal, ok := v.(ovhtypes.TfStringValue); ok && !strVal.IsNull() && !strVal.IsUnknown() {
							serviceKeyID = strVal.ValueString()
						}
					}

					if domainID != "" || serviceKeyID != "" {
						target.Encryption.Kms = &CloudStorageBlockVolumeEncryptionKMS{
							DomainID:     domainID,
							ServiceKeyID: serviceKeyID,
						}
					}
				}
			}
		}
	}

	if !m.CreateFrom.IsNull() && !m.CreateFrom.IsUnknown() {
		attrs := m.CreateFrom.Attributes()
		createFrom := &CloudStorageBlockVolumeCreateFrom{}
		hasCreateFrom := false

		if backupIDVal, ok := attrs["backup_id"]; ok {
			if strVal, ok := backupIDVal.(ovhtypes.TfStringValue); ok && !strVal.IsNull() && !strVal.IsUnknown() && strVal.ValueString() != "" {
				createFrom.BackupID = strVal.ValueString()
				hasCreateFrom = true
			}
		}

		if snapshotIDVal, ok := attrs["snapshot_id"]; ok {
			if strVal, ok := snapshotIDVal.(ovhtypes.TfStringValue); ok && !strVal.IsNull() && !strVal.IsUnknown() && strVal.ValueString() != "" {
				createFrom.SnapshotID = strVal.ValueString()
				hasCreateFrom = true
			}
		}

		if imageIDVal, ok := attrs["image_id"]; ok {
			if strVal, ok := imageIDVal.(ovhtypes.TfStringValue); ok && !strVal.IsNull() && !strVal.IsUnknown() && strVal.ValueString() != "" {
				createFrom.ImageID = strVal.ValueString()
				hasCreateFrom = true
			}
		}

		if hasCreateFrom {
			target.CreateFrom = createFrom
		}
	}

	return &CloudStorageBlockVolumeCreatePayload{TargetSpec: target}
}

// ToUpdate converts the Terraform model to the API update payload
func (m *CloudStorageBlockVolumeModel) ToUpdate(checksum string) *CloudStorageBlockVolumeUpdatePayload {
	// volume_type is Optional+Computed with UseStateForUnknown, so the plan value
	// is empty only when the stored targetSpec.volumeType is already empty (no
	// type pinned). Omitting it then is a faithful no-op; sending "" would be a
	// rejected enum value, and substituting current_state.volume_type would pin a
	// type the plan does not carry and fail the apply-consistency check.
	return &CloudStorageBlockVolumeUpdatePayload{
		Checksum: checksum,
		TargetSpec: &CloudStorageBlockVolumeUpdateTarget{
			Name:       m.Name.ValueString(),
			Size:       m.Size.ValueInt64(),
			VolumeType: m.VolumeType.ValueString(),
		},
	}
}

// BlockVolumeAttachedInstanceAttrTypes returns the attribute types for an attached instance object
func BlockVolumeAttachedInstanceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id": ovhtypes.TfStringType{},
	}
}

// BlockVolumeCurrentStateAttrTypes returns the attribute types for the current_state object
func BlockVolumeCurrentStateAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"location":           types.ObjectType{AttrTypes: map[string]attr.Type{"region": ovhtypes.TfStringType{}, "availability_zone": ovhtypes.TfStringType{}}},
		"name":               ovhtypes.TfStringType{},
		"size":               types.Int64Type,
		"volume_type":        ovhtypes.TfStringType{},
		"bootable":           types.BoolType,
		"status":             ovhtypes.TfStringType{},
		"encryption":         types.ObjectType{AttrTypes: BlockVolumeEncryptionAttrTypes()},
		"attached_instances": types.ListType{ElemType: types.ObjectType{AttrTypes: BlockVolumeAttachedInstanceAttrTypes()}},
	}
}

// MergeWith merges API response data into the Terraform model
func (m *CloudStorageBlockVolumeModel) MergeWith(ctx context.Context, response *CloudStorageBlockVolumeAPIResponse) {
	m.Id = ovhtypes.TfStringValue{StringValue: types.StringValue(response.Id)}
	m.Checksum = ovhtypes.TfStringValue{StringValue: types.StringValue(response.Checksum)}
	m.CreatedAt = ovhtypes.TfStringValue{StringValue: types.StringValue(response.CreatedAt)}
	m.UpdatedAt = ovhtypes.TfStringValue{StringValue: types.StringValue(response.UpdatedAt)}
	m.ResourceStatus = ovhtypes.TfStringValue{StringValue: types.StringValue(response.ResourceStatus)}

	// Build current_state from API currentState
	if response.CurrentState != nil {
		locObj, _ := types.ObjectValue(
			map[string]attr.Type{"region": ovhtypes.TfStringType{}, "availability_zone": ovhtypes.TfStringType{}},
			map[string]attr.Value{
				"region":            ovhtypes.TfStringValue{StringValue: types.StringValue(response.CurrentState.Location.Region)},
				"availability_zone": ovhtypes.TfStringValue{StringValue: types.StringValue(response.CurrentState.Location.AvailabilityZone)},
			},
		)

		bootableVal := types.BoolValue(false)
		if response.CurrentState.Bootable != nil {
			bootableVal = types.BoolValue(*response.CurrentState.Bootable)
		}

		attachedInstanceObjType := types.ObjectType{AttrTypes: BlockVolumeAttachedInstanceAttrTypes()}
		var attachedInstancesVal types.List
		if response.CurrentState.AttachedInstances != nil {
			elems := make([]attr.Value, len(response.CurrentState.AttachedInstances))
			for i, ai := range response.CurrentState.AttachedInstances {
				obj, _ := types.ObjectValue(
					BlockVolumeAttachedInstanceAttrTypes(),
					map[string]attr.Value{
						"id": ovhtypes.TfStringValue{StringValue: types.StringValue(ai.Id)},
					},
				)
				elems[i] = obj
			}
			attachedInstancesVal, _ = types.ListValue(attachedInstanceObjType, elems)
		} else {
			attachedInstancesVal = types.ListNull(attachedInstanceObjType)
		}

		var encryptionObj types.Object
		if response.CurrentState.Encryption != nil {
			encryptionObj, _ = types.ObjectValue(
				BlockVolumeEncryptionAttrTypes(),
				map[string]attr.Value{
					"enabled": types.BoolValue(response.CurrentState.Encryption.Enabled),
					"kms":     buildBlockVolumeEncryptionKMSObject(response.CurrentState.Encryption.Kms),
				},
			)
		} else {
			encryptionObj = types.ObjectNull(BlockVolumeEncryptionAttrTypes())
		}

		currentStateObj, _ := types.ObjectValue(
			BlockVolumeCurrentStateAttrTypes(),
			map[string]attr.Value{
				"location":           locObj,
				"name":               ovhtypes.TfStringValue{StringValue: types.StringValue(response.CurrentState.Name)},
				"size":               types.Int64Value(response.CurrentState.Size),
				"volume_type":        ovhtypes.TfStringValue{StringValue: types.StringValue(response.CurrentState.VolumeType)},
				"bootable":           bootableVal,
				"status":             ovhtypes.TfStringValue{StringValue: types.StringValue(response.CurrentState.Status)},
				"encryption":         encryptionObj,
				"attached_instances": attachedInstancesVal,
			},
		)

		m.CurrentState = currentStateObj
	} else {
		m.CurrentState = types.ObjectNull(BlockVolumeCurrentStateAttrTypes())
	}

	// Set root-level fields from targetSpec
	if response.TargetSpec != nil {
		if response.TargetSpec.Location != nil {
			m.Region = ovhtypes.TfStringValue{StringValue: types.StringValue(response.TargetSpec.Location.Region)}
			m.AvailabilityZone = ovhtypes.TfStringValue{StringValue: types.StringValue(response.TargetSpec.Location.AvailabilityZone)}
		}
		m.Name = ovhtypes.TfStringValue{StringValue: types.StringValue(response.TargetSpec.Name)}
		m.Size = types.Int64Value(response.TargetSpec.Size)
		if response.TargetSpec.VolumeType != "" {
			m.VolumeType = ovhtypes.TfStringValue{StringValue: types.StringValue(response.TargetSpec.VolumeType)}
		}

		if response.TargetSpec.Encryption != nil {
			encryptionObj, _ := types.ObjectValue(
				BlockVolumeEncryptionAttrTypes(),
				map[string]attr.Value{
					"enabled": types.BoolValue(response.TargetSpec.Encryption.Enabled),
					"kms":     buildBlockVolumeEncryptionKMSObject(response.TargetSpec.Encryption.Kms),
				},
			)
			m.Encryption = encryptionObj
		} else if m.Encryption.IsUnknown() {
			m.Encryption = types.ObjectNull(BlockVolumeEncryptionAttrTypes())
		} else if !m.Encryption.IsNull() {
			m.Encryption = blockVolumeEncryptionWithUnknownsAsNull(m.Encryption)
		}

		// Preserve create_from in state if it was set. Unset fields must stay
		// null (not "") to match the plan and avoid inconsistent-result errors.
		cf := response.TargetSpec.CreateFrom
		if cf != nil && (cf.BackupID != "" || cf.SnapshotID != "" || cf.ImageID != "") {
			createFromObj, _ := types.ObjectValue(
				CreateFromAttrTypes(),
				map[string]attr.Value{
					"backup_id":   nullableTfString(cf.BackupID),
					"snapshot_id": nullableTfString(cf.SnapshotID),
					"image_id":    nullableTfString(cf.ImageID),
				},
			)
			m.CreateFrom = createFromObj
		} else if m.CreateFrom.IsNull() || m.CreateFrom.IsUnknown() {
			m.CreateFrom = types.ObjectNull(CreateFromAttrTypes())
		}
	}
}
