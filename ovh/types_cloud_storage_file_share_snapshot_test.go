package ovh

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

// The current_state attr types are shared between the resource and both data sources, so a
// field added to one side only produces a runtime "Missing Object Attribute Value" error.
func TestCloudStorageFileShareSnapshotSchemaMatchesAttrTypes(t *testing.T) {
	ctx := context.Background()
	wantCurrentState := types.ObjectType{AttrTypes: FileShareSnapshotCurrentStateAttrTypes()}

	var resourceResp resource.SchemaResponse
	(&cloudStorageFileShareSnapshotResource{}).Schema(ctx, resource.SchemaRequest{}, &resourceResp)
	if resourceResp.Diagnostics.HasError() {
		t.Fatalf("resource schema diagnostics: %v", resourceResp.Diagnostics)
	}
	if got := resourceResp.Schema.Attributes["current_state"].GetType(); !got.Equal(wantCurrentState) {
		t.Errorf("resource current_state type mismatch:\n got: %v\nwant: %v", got, wantCurrentState)
	}

	var dataSourceResp datasource.SchemaResponse
	(&cloudStorageFileShareSnapshotDataSource{}).Schema(ctx, datasource.SchemaRequest{}, &dataSourceResp)
	if dataSourceResp.Diagnostics.HasError() {
		t.Fatalf("data source schema diagnostics: %v", dataSourceResp.Diagnostics)
	}
	if got := dataSourceResp.Schema.Attributes["current_state"].GetType(); !got.Equal(wantCurrentState) {
		t.Errorf("data source current_state type mismatch:\n got: %v\nwant: %v", got, wantCurrentState)
	}

	var listResp datasource.SchemaResponse
	(&cloudStorageFileShareSnapshotsDataSource{}).Schema(ctx, datasource.SchemaRequest{}, &listResp)
	if listResp.Diagnostics.HasError() {
		t.Fatalf("list data source schema diagnostics: %v", listResp.Diagnostics)
	}
	wantList := types.ListType{ElemType: types.ObjectType{AttrTypes: fileShareSnapshotListItemAttrTypes()}}
	if got := listResp.Schema.Attributes["share_snapshots"].GetType(); !got.Equal(wantList) {
		t.Errorf("list data source share_snapshots type mismatch:\n got: %v\nwant: %v", got, wantList)
	}
}

func TestCloudStorageFileShareSnapshotCurrentStateReadsStatus(t *testing.T) {
	statuses := []string{"AVAILABLE", "UNMANAGE_STARTING", "SOME_FUTURE_MANILA_STATUS"}

	for _, status := range statuses {
		t.Run(status, func(t *testing.T) {
			response := &CloudStorageFileShareSnapshotAPIResponse{
				CurrentState: &CloudStorageFileShareSnapshotCurrentState{Status: status},
			}

			resourceModel := CloudStorageFileShareSnapshotModel{}
			resourceModel.MergeWith(context.Background(), response)
			if got := resourceModel.CurrentState.Attributes()["status"].(ovhtypes.TfStringValue).ValueString(); got != status {
				t.Errorf("resource current_state.status: expected %q, got %q", status, got)
			}

			dataSourceModel := cloudStorageFileShareSnapshotDataSourceModel{}
			mapFileShareSnapshotToDataSourceModel(response, &dataSourceModel)
			if got := dataSourceModel.CurrentState.Attributes()["status"].(ovhtypes.TfStringValue).ValueString(); got != status {
				t.Errorf("data source current_state.status: expected %q, got %q", status, got)
			}
		})
	}
}
