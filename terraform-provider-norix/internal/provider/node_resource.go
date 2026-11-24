package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/xiron902224/norix/terraform-provider-norix/internal/client"
)

var (
	_ resource.Resource                = &nodeResource{}
	_ resource.ResourceWithConfigure   = &nodeResource{}
	_ resource.ResourceWithImportState = &nodeResource{}
)

// nodeResource manages schedule metadata for an already-enrolled agent node.
// Create is not supported (agents enroll with a join token); import by node id.
type nodeResource struct {
	client *client.Client
}

type nodeModel struct {
	ID     types.String `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Status types.String `tfsdk:"status"`
	Role   types.String `tfsdk:"role"`
	Zone   types.String `tfsdk:"zone"`
}

func NewNodeResource() resource.Resource { return &nodeResource{} }

func (r *nodeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node"
}

func (r *nodeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage schedule fields (`role`, `zone`) on an enrolled Norix node. Import with node id; create join tokens with `norix_join_token`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				MarkdownDescription: "Existing node id (from `data.norix_nodes` or agent enroll).",
			},
			"name":   schema.StringAttribute{Computed: true},
			"status": schema.StringAttribute{Computed: true},
			"role":   schema.StringAttribute{Optional: true, Computed: true},
			"zone":   schema.StringAttribute{Optional: true, Computed: true},
		},
	}
}

func (r *nodeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", fmt.Sprintf("%T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *nodeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nodeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	node, err := r.client.UpdateNodeSchedule(ctx, plan.ID.ValueString(), plan.Role.ValueString(), plan.Zone.ValueString(), nil)
	if err != nil {
		// If schedule update fails because node missing, try read-only adopt.
		items, listErr := r.client.ListNodes(ctx)
		if listErr != nil {
			resp.Diagnostics.AddError("Create/adopt node failed", err.Error()+"; list: "+listErr.Error())
			return
		}
		found, ok := client.FindNode(items, plan.ID.ValueString())
		if !ok {
			resp.Diagnostics.AddError("Node not found", "Import an enrolled node id, or use norix_join_token + agent enroll first. "+err.Error())
			return
		}
		plan.Name = types.StringValue(found.Name)
		plan.Status = types.StringValue(found.Status)
		plan.Role = types.StringValue(found.Role)
		plan.Zone = types.StringValue(found.Zone)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	plan.Name = types.StringValue(node.Name)
	plan.Status = types.StringValue(node.Status)
	plan.Role = types.StringValue(node.Role)
	plan.Zone = types.StringValue(node.Zone)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nodeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state nodeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	items, err := r.client.ListNodes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("List nodes failed", err.Error())
		return
	}
	node, ok := client.FindNode(items, state.ID.ValueString())
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Name = types.StringValue(node.Name)
	state.Status = types.StringValue(node.Status)
	state.Role = types.StringValue(node.Role)
	state.Zone = types.StringValue(node.Zone)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *nodeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan nodeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	node, err := r.client.UpdateNodeSchedule(ctx, plan.ID.ValueString(), plan.Role.ValueString(), plan.Zone.ValueString(), nil)
	if err != nil {
		resp.Diagnostics.AddError("Update node schedule failed", err.Error())
		return
	}
	plan.Name = types.StringValue(node.Name)
	plan.Status = types.StringValue(node.Status)
	plan.Role = types.StringValue(node.Role)
	plan.Zone = types.StringValue(node.Zone)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nodeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state nodeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteNode(ctx, state.ID.ValueString()); err != nil {
		// Fallback for older control planes without DeleteNode (#221).
		if revErr := r.client.RevokeNodeToken(ctx, state.ID.ValueString()); revErr != nil {
			resp.Diagnostics.AddError("Delete node failed", err.Error())
		}
	}
}

func (r *nodeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
