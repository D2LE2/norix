package provider

import (
	"context"
	"maps"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestMergeHidden(t *testing.T) {
	state := types.MapValueMust(types.StringType, map[string]attr.Value{
		"TOKEN": types.StringValue("real"), "GONE": types.StringValue("x"), "NORIX_AUTOSCALE": types.StringValue("1"),
	})
	got := stringMap(mergeHidden(state, map[string]string{"TOKEN": hiddenValue, "NORIX_AUTOSCALE": "0", "ADDED": hiddenValue}))
	want := map[string]string{"TOKEN": "real", "NORIX_AUTOSCALE": "0", "ADDED": hiddenValue}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if !mergeHidden(types.MapNull(types.StringType), map[string]string{"A": hiddenValue}).IsNull() {
		t.Fatal("variables that Terraform does not manage reached the state")
	}
}

func TestSecretsAreSensitive(t *testing.T) {
	var workload, join resource.SchemaResponse
	NewWorkloadResource().Schema(context.Background(), resource.SchemaRequest{}, &workload)
	NewJoinTokenResource().Schema(context.Background(), resource.SchemaRequest{}, &join)
	if !workload.Schema.Attributes["env_vars"].IsSensitive() || !join.Schema.Attributes["token"].IsSensitive() {
		t.Fatal("a secret would be in the plan")
	}
}

func TestVersion(t *testing.T) {
	var resp provider.MetadataResponse
	New("1.2.3")().Metadata(context.Background(), provider.MetadataRequest{}, &resp)
	if resp.Version != "1.2.3" {
		t.Fatalf("version = %q", resp.Version)
	}
}
