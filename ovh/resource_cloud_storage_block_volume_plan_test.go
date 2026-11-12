package ovh

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func blockVolumeSchemaAttributes(t *testing.T) map[string]schema.Attribute {
	t.Helper()

	schemaResponse := &resource.SchemaResponse{}
	NewCloudStorageBlockVolumeResource().Schema(context.Background(), resource.SchemaRequest{}, schemaResponse)
	return schemaResponse.Schema.Attributes
}

// proposeNewStateLikeTerraformCore mirrors the proposed new state Terraform core sends to
// PlanResourceChange: a computed attribute left null in the configuration keeps its prior value.
func proposeNewStateLikeTerraformCore(t *testing.T, attributes map[string]schema.Attribute, objectType tftypes.Object, configValue, priorValue tftypes.Value) tftypes.Value {
	t.Helper()

	var configAttributes, priorAttributes map[string]tftypes.Value
	if err := configValue.As(&configAttributes); err != nil {
		t.Fatalf("read config object: %v", err)
	}
	if err := priorValue.As(&priorAttributes); err != nil {
		t.Fatalf("read prior state object: %v", err)
	}

	proposedAttributes := make(map[string]tftypes.Value, len(attributes))
	for attributeName, attribute := range attributes {
		attributeType := objectType.AttributeTypes[attributeName]
		configAttribute := configAttributes[attributeName]
		priorAttribute, hasPriorAttribute := priorAttributes[attributeName]
		if !hasPriorAttribute {
			priorAttribute = tftypes.NewValue(attributeType, nil)
		}

		nestedAttribute, isSingleNested := attribute.(schema.SingleNestedAttribute)
		switch {
		case configAttribute.IsNull() && attribute.IsComputed():
			proposedAttributes[attributeName] = priorAttribute
		case isSingleNested && !configAttribute.IsNull() && configAttribute.IsKnown():
			proposedAttributes[attributeName] = proposeNewStateLikeTerraformCore(t, nestedAttribute.Attributes, attributeType.(tftypes.Object), configAttribute, priorAttribute)
		default:
			proposedAttributes[attributeName] = configAttribute
		}
	}
	return tftypes.NewValue(objectType, proposedAttributes)
}

func TestCloudStorageBlockVolumePlanRequiresReplace(t *testing.T) {
	configType := blockVolumeConfigType(t)
	schemaAttributes := blockVolumeSchemaAttributes(t)
	encryptionType := configType.AttributeTypes["encryption"].(tftypes.Object)
	kmsType := encryptionType.AttributeTypes["kms"].(tftypes.Object)
	nullKms := tftypes.NewValue(kmsType, nil)

	encryptionValue := func(enabled bool, kms tftypes.Value) tftypes.Value {
		return tftypes.NewValue(encryptionType, map[string]tftypes.Value{
			"enabled": tftypes.NewValue(tftypes.Bool, enabled),
			"kms":     kms,
		})
	}
	kmsValue := func(domainID, serviceKeyID string) tftypes.Value {
		return tftypes.NewValue(kmsType, map[string]tftypes.Value{
			"domain_id":      knownTerraformString(domainID),
			"service_key_id": knownTerraformString(serviceKeyID),
		})
	}

	kmsFilledFromSource := kmsValue("domain-1", "key-1")

	encryptionEnabledPath := tftypes.NewAttributePath().WithAttributeName("encryption").WithAttributeName("enabled")
	encryptionKmsPath := tftypes.NewAttributePath().WithAttributeName("encryption").WithAttributeName("kms")
	kmsDomainIDPath := encryptionKmsPath.WithAttributeName("domain_id")
	kmsServiceKeyIDPath := encryptionKmsPath.WithAttributeName("service_key_id")

	testCases := []struct {
		name                    string
		priorEncryption         tftypes.Value
		configName              string
		configSizeInGB          int64
		configEncryption        tftypes.Value
		expectedRequiresReplace []*tftypes.AttributePath
		expectedPlannedKms      *tftypes.Value
	}{
		{
			name:               "rename an encrypted volume without kms in config",
			priorEncryption:    encryptionValue(true, nullKms),
			configName:         "b",
			configSizeInGB:     10,
			configEncryption:   encryptionValue(true, nullKms),
			expectedPlannedKms: &nullKms,
		},
		{
			name:               "resize an encrypted volume without kms in config",
			priorEncryption:    encryptionValue(true, nullKms),
			configName:         "a",
			configSizeInGB:     20,
			configEncryption:   encryptionValue(true, nullKms),
			expectedPlannedKms: &nullKms,
		},
		{
			name:               "rename a volume whose kms came from its source, kms left out of config",
			priorEncryption:    encryptionValue(true, kmsFilledFromSource),
			configName:         "b",
			configSizeInGB:     10,
			configEncryption:   encryptionValue(true, nullKms),
			expectedPlannedKms: &kmsFilledFromSource,
		},
		{
			name:                    "disable encryption",
			priorEncryption:         encryptionValue(true, nullKms),
			configName:              "a",
			configSizeInGB:          10,
			configEncryption:        encryptionValue(false, nullKms),
			expectedRequiresReplace: []*tftypes.AttributePath{encryptionEnabledPath},
		},
		{
			name:                    "add a kms key",
			priorEncryption:         encryptionValue(true, nullKms),
			configName:              "a",
			configSizeInGB:          10,
			configEncryption:        encryptionValue(true, kmsValue("domain-1", "key-1")),
			expectedRequiresReplace: []*tftypes.AttributePath{encryptionKmsPath, kmsDomainIDPath, kmsServiceKeyIDPath},
		},
		{
			name:                    "change the kms service key",
			priorEncryption:         encryptionValue(true, kmsValue("domain-1", "key-1")),
			configName:              "a",
			configSizeInGB:          10,
			configEncryption:        encryptionValue(true, kmsValue("domain-1", "key-2")),
			expectedRequiresReplace: []*tftypes.AttributePath{encryptionKmsPath, kmsServiceKeyIDPath},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			priorState := objectWithNullDefaults(configType, map[string]tftypes.Value{
				"service_name":    knownTerraformString("project-1"),
				"name":            knownTerraformString("a"),
				"size":            knownSize(10),
				"region":          knownTerraformString("GRA11"),
				"volume_type":     knownTerraformString("CLASSIC"),
				"encryption":      testCase.priorEncryption,
				"id":              knownTerraformString("volume-1"),
				"checksum":        knownTerraformString("checksum-1"),
				"resource_status": knownTerraformString("READY"),
			})
			config := objectWithNullDefaults(configType, map[string]tftypes.Value{
				"service_name": knownTerraformString("project-1"),
				"name":         knownTerraformString(testCase.configName),
				"size":         knownSize(testCase.configSizeInGB),
				"region":       knownTerraformString("GRA11"),
				"volume_type":  knownTerraformString("CLASSIC"),
				"encryption":   testCase.configEncryption,
			})
			proposedNewState := proposeNewStateLikeTerraformCore(t, schemaAttributes, configType, config, priorState)

			planResponse := planBlockVolumeChange(t, configType, priorState, config, proposedNewState)

			for _, diagnostic := range planResponse.Diagnostics {
				if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
					t.Fatalf("PlanResourceChange error %s: %s", diagnostic.Summary, diagnostic.Detail)
				}
			}
			if !sameAttributePaths(planResponse.RequiresReplace, testCase.expectedRequiresReplace) {
				t.Fatalf("expected RequiresReplace %v, got %v", describeAttributePaths(testCase.expectedRequiresReplace), describeAttributePaths(planResponse.RequiresReplace))
			}

			if testCase.expectedPlannedKms == nil {
				return
			}
			plannedState, err := planResponse.PlannedState.Unmarshal(configType)
			if err != nil {
				t.Fatalf("read planned state: %v", err)
			}
			plannedKms, _, err := tftypes.WalkAttributePath(plannedState, encryptionKmsPath)
			if err != nil {
				t.Fatalf("read planned encryption.kms: %v", err)
			}
			if !plannedKms.(tftypes.Value).Equal(*testCase.expectedPlannedKms) {
				t.Fatalf("expected planned encryption.kms %v, got %v", *testCase.expectedPlannedKms, plannedKms)
			}
		})
	}
}

// planBlockVolumeChange needs no configured provider: Configure leaves the client unset when
// ProviderData is nil, and planning an update never calls the API.
func planBlockVolumeChange(t *testing.T, configType tftypes.Object, priorState, config, proposedNewState tftypes.Value) *tfprotov6.PlanResourceChangeResponse {
	t.Helper()

	toDynamicValue := func(value tftypes.Value) *tfprotov6.DynamicValue {
		dynamicValue, err := tfprotov6.NewDynamicValue(configType, value)
		if err != nil {
			t.Fatalf("build dynamic value: %v", err)
		}
		return &dynamicValue
	}

	server := providerserver.NewProtocol6(&OvhProvider{})()
	response, err := server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "ovh_cloud_storage_block_volume",
		PriorState:       toDynamicValue(priorState),
		Config:           toDynamicValue(config),
		ProposedNewState: toDynamicValue(proposedNewState),
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	return response
}

func sameAttributePaths(actualPaths, expectedPaths []*tftypes.AttributePath) bool {
	if len(actualPaths) != len(expectedPaths) {
		return false
	}
	for _, expectedPath := range expectedPaths {
		found := false
		for _, actualPath := range actualPaths {
			if actualPath.Equal(expectedPath) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func describeAttributePaths(paths []*tftypes.AttributePath) []string {
	descriptions := make([]string, 0, len(paths))
	for _, attributePath := range paths {
		descriptions = append(descriptions, attributePath.String())
	}
	return descriptions
}
