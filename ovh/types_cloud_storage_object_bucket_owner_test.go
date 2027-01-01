package ovh

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

func TestCloudStorageObjectBucketMergeWith_OwnerUserId(t *testing.T) {
	owner := func(v types.String) ovhtypes.TfStringValue { return ovhtypes.TfStringValue{StringValue: v} }
	for name, tt := range map[string]struct {
		prior    types.String
		returned string
		want     types.String
	}{
		"kept when the API omits it":         {prior: types.StringValue("12345"), want: types.StringValue("12345")},
		"stays null when it was never set":   {prior: types.StringNull(), want: types.StringNull()},
		"null when unknown and not returned": {prior: types.StringUnknown(), want: types.StringNull()},
		"read back when the API returns it":  {prior: types.StringNull(), returned: "67890", want: types.StringValue("67890")},
	} {
		t.Run(name, func(t *testing.T) {
			model := CloudStorageObjectBucketModel{OwnerUserId: owner(tt.prior)}
			model.MergeWith(context.Background(), &CloudStorageObjectBucketAPIResponse{
				TargetSpec: &CloudStorageObjectBucketAPITargetSpec{Name: "bucket", OwnerUserId: tt.returned},
			})
			if !model.OwnerUserId.StringValue.Equal(tt.want) {
				t.Fatalf("owner_user_id = %v, want %v", model.OwnerUserId, tt.want)
			}
		})
	}
}
