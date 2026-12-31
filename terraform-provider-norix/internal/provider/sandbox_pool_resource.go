package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithImportState = &sandboxPoolResource{}

type sandboxPoolResource struct{ withClient }

type sandboxPoolModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Template  types.String `tfsdk:"template"`
	Isolation types.String `tfsdk:"isolation"`
	CPU       types.Int64  `tfsdk:"cpu"`
	MemoryMB  types.Int64  `tfsdk:"memory_mb"`
	DiskMB    types.Int64  `tfsdk:"disk_mb"`
	Size      types.Int64  `tfsdk:"size"`
}

func NewSandboxPoolResource() resource.Resource { return &sandboxPoolResource{} }

func (r *sandboxPoolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sandbox_pool"
}

func (r *sandboxPoolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	isolation := fixedText("`best-available`, `require-microvm`, `require-gvisor` or `allow-container`. Without it, the one of the template and of the rules.", false)
	isolation.Computed = true
	isolation.PlanModifiers = append([]planmodifier.String{stringplanmodifier.UseStateForUnknown()}, isolation.PlanModifiers...)
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sandboxes that are already started and wait for somebody (Beta). They use memory and count in the quota of the team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true, MarkdownDescription: "What makes it different from the others, as `terraform import` needs it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": fixedText("The project whose sandboxes come from it.", true),
			"template":   fixedText("`python`, or a template of yours. With only its name, always its last version: then use `norix_sandbox_template.x.name`.", true),
			"isolation":  isolation,
			"cpu":        filledNumber("Processors of each one."),
			"memory_mb":  filledNumber("Memory of each one."),
			"disk_mb":    filledNumber("Disk of each one."),
			"size":       schema.Int64Attribute{Required: true, MarkdownDescription: "How many are kept ready, from 1 to 32."},
		},
	}
}

func (m *sandboxPoolModel) pool() client.SandboxPool {
	return client.SandboxPool{
		ProjectID: m.ProjectID.ValueString(), Template: m.Template.ValueString(), Isolation: m.Isolation.ValueString(),
		CPU: m.CPU.ValueInt64(), MemoryMB: m.MemoryMB.ValueInt64(), DiskMB: m.DiskMB.ValueInt64(), Size: m.Size.ValueInt64(),
	}
}

func poolID(p client.SandboxPool) string {
	return fmt.Sprintf("%s/%s/%s/%d/%d/%d", p.ProjectID, p.Template, p.Isolation, p.CPU, p.MemoryMB, p.DiskMB)
}

func (m *sandboxPoolModel) fill(p client.SandboxPool) {
	m.ID, m.ProjectID, m.Template, m.Isolation = types.StringValue(poolID(p)), types.StringValue(p.ProjectID), types.StringValue(p.Template), types.StringValue(p.Isolation)
	m.CPU, m.MemoryMB, m.DiskMB, m.Size = types.Int64Value(p.CPU), types.Int64Value(p.MemoryMB), types.Int64Value(p.DiskMB), types.Int64Value(p.Size)
}

func (r *sandboxPoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sandboxPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	saved, err := r.client.SetSandboxPool(ctx, plan.pool())
	if err != nil {
		resp.Diagnostics.AddError("Save pool failed", err.Error())
		return
	}
	plan.fill(saved)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sandboxPoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sandboxPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pools, err := r.client.ListSandboxPools(ctx, state.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List pools failed", err.Error())
		return
	}
	for _, pool := range pools {
		if poolID(pool) == state.ID.ValueString() {
			state.fill(pool)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *sandboxPoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sandboxPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	saved, err := r.client.SetSandboxPool(ctx, plan.pool())
	if err != nil {
		resp.Diagnostics.AddError("Save pool failed", err.Error())
		return
	}
	plan.fill(saved)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sandboxPoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sandboxPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pool := state.pool()
	pool.Size = 0
	if _, err := r.client.SetSandboxPool(ctx, pool); err != nil {
		resp.Diagnostics.AddError("Delete pool failed", err.Error())
	}
}

func (r *sandboxPoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, _, ok := strings.Cut(req.ID, "/")
	if !ok || strings.Count(req.ID, "/") < 5 {
		resp.Diagnostics.AddError("Invalid import ID", "Use PROJECT_ID/TEMPLATE/ISOLATION/CPU/MEMORY_MB/DISK_MB")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
