package ovh

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func blockVolumeConfigType(t *testing.T) tftypes.Object {
	t.Helper()

	ctx := context.Background()
	schemaResponse := &resource.SchemaResponse{}
	NewCloudStorageBlockVolumeResource().Schema(ctx, resource.SchemaRequest{}, schemaResponse)

	configType, isObject := schemaResponse.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !isObject {
		t.Fatalf("schema type is not an object")
	}
	return configType
}

// objectWithNullDefaults fills every attribute left out of setAttributes with null, as Terraform
// does for an attribute absent from the configuration.
func objectWithNullDefaults(objectType tftypes.Object, setAttributes map[string]tftypes.Value) tftypes.Value {
	attributeValues := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for attributeName, attributeType := range objectType.AttributeTypes {
		attributeValues[attributeName] = tftypes.NewValue(attributeType, nil)
	}
	for attributeName, attributeValue := range setAttributes {
		attributeValues[attributeName] = attributeValue
	}
	return tftypes.NewValue(objectType, attributeValues)
}

// validateBlockVolumeConfig runs the framework validation that Terraform triggers at plan time:
// attribute validators, ConfigValidators and ValidateConfig.
func validateBlockVolumeConfig(t *testing.T, rootAttributes func(configType tftypes.Object) map[string]tftypes.Value) []*tfprotov6.Diagnostic {
	t.Helper()

	configType := blockVolumeConfigType(t)
	setAttributes := map[string]tftypes.Value{
		"name":   tftypes.NewValue(tftypes.String, "volume"),
		"region": tftypes.NewValue(tftypes.String, "GRA11"),
	}
	for attributeName, attributeValue := range rootAttributes(configType) {
		setAttributes[attributeName] = attributeValue
	}

	config, err := tfprotov6.NewDynamicValue(configType, objectWithNullDefaults(configType, setAttributes))
	if err != nil {
		t.Fatalf("build config: %v", err)
	}

	server := providerserver.NewProtocol6(&OvhProvider{})()
	response, err := server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: "ovh_cloud_storage_block_volume",
		Config:   &config,
	})
	if err != nil {
		t.Fatalf("ValidateResourceConfig: %v", err)
	}
	return response.Diagnostics
}

func createFromValue(configType tftypes.Object, sourceIDs map[string]tftypes.Value) tftypes.Value {
	return objectWithNullDefaults(configType.AttributeTypes["create_from"].(tftypes.Object), sourceIDs)
}

func knownTerraformString(value string) tftypes.Value {
	return tftypes.NewValue(tftypes.String, value)
}

func knownSize(sizeInGB int64) tftypes.Value {
	return tftypes.NewValue(tftypes.Number, sizeInGB)
}

func TestCloudStorageBlockVolumeValidateConfig(t *testing.T) {
	unknownString := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)

	testCases := []struct {
		name                  string
		rootAttributes        func(configType tftypes.Object) map[string]tftypes.Value
		expectedErrorSummary  string
		expectedErrorDetail   string
		expectedWarningDetail string
	}{
		{
			name:                 "no size and no source",
			rootAttributes:       func(tftypes.Object) map[string]tftypes.Value { return nil },
			expectedErrorSummary: "Missing Attribute Configuration",
		},
		{
			name: "no size and an empty create_from",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": createFromValue(configType, nil)}
			},
			expectedErrorSummary: "Missing Attribute Configuration",
		},
		{
			name: "size only",
			rootAttributes: func(tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"size": knownSize(10)}
			},
		},
		{
			name: "size and an empty create_from",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"size": knownSize(10), "create_from": createFromValue(configType, nil)}
			},
		},
		{
			name: "unknown size",
			rootAttributes: func(tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"size": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue)}
			},
		},
		{
			name: "backup_id without size",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": createFromValue(configType, map[string]tftypes.Value{"backup_id": knownTerraformString("backup-1")})}
			},
		},
		{
			name: "snapshot_id without size",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": createFromValue(configType, map[string]tftypes.Value{"snapshot_id": knownTerraformString("snapshot-1")})}
			},
		},
		{
			name: "image_id with size",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{
					"size":        knownSize(10),
					"create_from": createFromValue(configType, map[string]tftypes.Value{"image_id": knownTerraformString("image-1")}),
				}
			},
		},
		{
			name: "image_id without size",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": createFromValue(configType, map[string]tftypes.Value{"image_id": knownTerraformString("image-1")})}
			},
			expectedErrorDetail: `Attribute "size" must be specified when "create_from.image_id" is specified`,
		},
		{
			name: "backup_id and snapshot_id",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": createFromValue(configType, map[string]tftypes.Value{
					"backup_id":   knownTerraformString("backup-1"),
					"snapshot_id": knownTerraformString("snapshot-1"),
				})}
			},
			expectedErrorDetail: "These attributes cannot be configured together",
		},
		{
			name: "snapshot_id and image_id with size",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{
					"size": knownSize(10),
					"create_from": createFromValue(configType, map[string]tftypes.Value{
						"snapshot_id": knownTerraformString("snapshot-1"),
						"image_id":    knownTerraformString("image-1"),
					}),
				}
			},
			expectedErrorDetail: "These attributes cannot be configured together",
		},
		{
			name: "encryption with backup_id",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				encryptionType := configType.AttributeTypes["encryption"].(tftypes.Object)
				return map[string]tftypes.Value{
					"encryption":  objectWithNullDefaults(encryptionType, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, true)}),
					"create_from": createFromValue(configType, map[string]tftypes.Value{"backup_id": knownTerraformString("backup-1")}),
				}
			},
			expectedWarningDetail: "With create_from.backup_id, the source decides the encryption",
		},
		{
			name: "encryption with snapshot_id",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				encryptionType := configType.AttributeTypes["encryption"].(tftypes.Object)
				return map[string]tftypes.Value{
					"encryption":  objectWithNullDefaults(encryptionType, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, true)}),
					"create_from": createFromValue(configType, map[string]tftypes.Value{"snapshot_id": knownTerraformString("snapshot-1")}),
				}
			},
			expectedWarningDetail: "With create_from.snapshot_id, the source decides the encryption",
		},
		{
			name: "encryption with image_id",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				encryptionType := configType.AttributeTypes["encryption"].(tftypes.Object)
				return map[string]tftypes.Value{
					"size":        knownSize(10),
					"encryption":  objectWithNullDefaults(encryptionType, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, true)}),
					"create_from": createFromValue(configType, map[string]tftypes.Value{"image_id": knownTerraformString("image-1")}),
				}
			},
		},
		{
			name: "unknown create_from",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": tftypes.NewValue(configType.AttributeTypes["create_from"], tftypes.UnknownValue)}
			},
		},
		{
			name: "unknown source IDs without size",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": createFromValue(configType, map[string]tftypes.Value{
					"backup_id":   unknownString,
					"snapshot_id": unknownString,
					"image_id":    unknownString,
				})}
			},
		},
		{
			name: "unknown image_id without size",
			rootAttributes: func(configType tftypes.Object) map[string]tftypes.Value {
				return map[string]tftypes.Value{"create_from": createFromValue(configType, map[string]tftypes.Value{"image_id": unknownString})}
			},
			expectedErrorSummary: "Missing Attribute Configuration",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var errorDiagnostics, warningDiagnostics []*tfprotov6.Diagnostic
			for _, diagnostic := range validateBlockVolumeConfig(t, testCase.rootAttributes) {
				switch diagnostic.Severity {
				case tfprotov6.DiagnosticSeverityError:
					errorDiagnostics = append(errorDiagnostics, diagnostic)
				case tfprotov6.DiagnosticSeverityWarning:
					warningDiagnostics = append(warningDiagnostics, diagnostic)
				}
			}

			expectsError := testCase.expectedErrorSummary != "" || testCase.expectedErrorDetail != ""
			if !expectsError && len(errorDiagnostics) > 0 {
				t.Fatalf("expected no error, got %s: %s", errorDiagnostics[0].Summary, errorDiagnostics[0].Detail)
			}
			if expectsError && !hasDiagnosticMatching(errorDiagnostics, testCase.expectedErrorSummary, testCase.expectedErrorDetail) {
				t.Fatalf("expected an error with summary %q and detail containing %q, got %v", testCase.expectedErrorSummary, testCase.expectedErrorDetail, describeDiagnostics(errorDiagnostics))
			}

			if testCase.expectedWarningDetail == "" && len(warningDiagnostics) > 0 {
				t.Fatalf("expected no warning, got %v", describeDiagnostics(warningDiagnostics))
			}
			if testCase.expectedWarningDetail != "" && !hasDiagnosticMatching(warningDiagnostics, "", testCase.expectedWarningDetail) {
				t.Fatalf("expected a warning with detail containing %q, got %v", testCase.expectedWarningDetail, describeDiagnostics(warningDiagnostics))
			}
		})
	}
}

func hasDiagnosticMatching(diagnostics []*tfprotov6.Diagnostic, expectedSummary, expectedDetailPart string) bool {
	for _, diagnostic := range diagnostics {
		summaryMatches := expectedSummary == "" || diagnostic.Summary == expectedSummary
		if summaryMatches && strings.Contains(diagnostic.Detail, expectedDetailPart) {
			return true
		}
	}
	return false
}

func describeDiagnostics(diagnostics []*tfprotov6.Diagnostic) []string {
	descriptions := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		descriptions = append(descriptions, diagnostic.Summary+": "+diagnostic.Detail)
	}
	return descriptions
}
