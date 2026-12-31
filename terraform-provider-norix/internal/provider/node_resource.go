package provider

import (
	"context"
	"fmt"
	"maps"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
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
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	Status   types.String `tfsdk:"status"`
	Role     types.String `tfsdk:"role"`
	Zone     types.String `tfsdk:"zone"`
	Labels   types.Map    `tfsdk:"labels"`
	Cordoned types.Bool   `tfsdk:"cordoned"`
}

func NewNodeResource() resource.Resource { return &nodeResource{} }

func (r *nodeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node"
}

func (r *nodeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "What the scheduler knows about a node that is already connected. What you do not write here stays as it is. **Destroying it removes the node from Norix**; to only forget it in Terraform, use a `removed` block. Connect a server with `norix_join_token`.",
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
			"role":   schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "`worker` or `edge`."},
			"zone":   schema.StringAttribute{Optional: true, Computed: true},
			"labels": schema.MapAttribute{
				ElementType: types.StringType, Optional: true, Computed: true,
				MarkdownDescription: "All its labels: one that is not here is removed.",
			},
			"cordoned": schema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "It takes no new apps. The ones that it has stay.",
			},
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

// apply changes only what the configuration has. The API replaces the role, the zone and the labels
// together, so the others are sent back as they are.
func (r *nodeResource) apply(ctx context.Context, plan nodeModel) (nodeModel, error) {
	items, err := r.client.ListNodes(ctx)
	if err != nil {
		return plan, err
	}
	node, ok := client.FindNode(items, plan.ID.ValueString())
	if !ok {
		return plan, fmt.Errorf("no node has this id: use one of data.norix_nodes, or connect a server with norix_join_token first")
	}
	role, zone, labels := node.Role, node.Zone, node.Labels
	if !plan.Role.IsUnknown() {
		role = plan.Role.ValueString()
	}
	if !plan.Zone.IsUnknown() {
		zone = plan.Zone.ValueString()
	}
	if !plan.Labels.IsUnknown() {
		labels = stringMap(plan.Labels)
	}
	if role != node.Role || zone != node.Zone || !maps.Equal(labels, node.Labels) {
		if node, err = r.client.UpdateNodeSchedule(ctx, node.ID, role, zone, labels); err != nil {
			return plan, err
		}
	}
	if !plan.Cordoned.IsUnknown() && plan.Cordoned.ValueBool() != node.Cordoned {
		if node, err = r.client.CordonNode(ctx, node.ID, plan.Cordoned.ValueBool()); err != nil {
			return plan, err
		}
	}
	plan.fromAPI(node)
	return plan, nil
}

func (m *nodeModel) fromAPI(node client.Node) {
	labels := map[string]attr.Value{}
	for key, value := range node.Labels {
		labels[key] = types.StringValue(value)
	}
	m.Name = types.StringValue(node.Name)
	m.Status = types.StringValue(node.Status)
	m.Role = types.StringValue(node.Role)
	m.Zone = types.StringValue(node.Zone)
	m.Labels = types.MapValueMust(types.StringType, labels)
	m.Cordoned = types.BoolValue(node.Cordoned)
}

func (r *nodeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nodeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan, err := r.apply(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Node not changed", err.Error())
		return
	}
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
	state.fromAPI(node)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *nodeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan nodeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan, err := r.apply(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Node not changed", err.Error())
		return
	}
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
