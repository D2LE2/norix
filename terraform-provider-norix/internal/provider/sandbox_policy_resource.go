package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const wholeOrganization = "organization"

var _ resource.ResourceWithImportState = &sandboxPolicyResource{}

type sandboxPolicyResource struct{ withClient }

type sandboxPolicyModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Isolation   types.String `tfsdk:"isolation"`
	Templates   []string     `tfsdk:"templates"`
	EgressMode  types.String `tfsdk:"egress_mode"`
	EgressAllow []string     `tfsdk:"egress_allow"`
	Opened      types.List   `tfsdk:"egress_addresses"`
	Approvals   types.Bool   `tfsdk:"approvals"`
}

func NewSandboxPolicyResource() resource.Resource { return &sandboxPolicyResource{} }

func (r *sandboxPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sandbox_policy"
}

func (r *sandboxPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "What the sandboxes of the organization, or of one project, can be (Beta). There is one for each, and it needs the token of an owner. How many sandboxes, processors and memory a team can have is in its quota, not here.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true, MarkdownDescription: "The id of the project, or `organization`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": fixedText("Only for this project. The rules of the organization still count there. Without it: for all of them.", false),
			"isolation":  schema.StringAttribute{Optional: true, MarkdownDescription: "The least: `require-gvisor` or `require-microvm`. If no node can, a new sandbox gets an error, and never less isolation."},
			"templates":  schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "The only ones: `python`, one of yours, `image:ghcr.io/acme/*`, `agent:*`."},
			"egress_mode": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("open"),
				MarkdownDescription: "The most of internet: `open` (the default), `restricted` or `deny`.",
			},
			"egress_allow":     schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "With `restricted`: the only addresses that a sandbox can open, such as `@python` or `*.example.com`."},
			"egress_addresses": schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The addresses that `egress_allow` means."},
			"approvals": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "What is not permitted can be asked to an owner.",
			},
		},
	}
}

func (r *sandboxPolicyResource) save(ctx context.Context, m *sandboxPolicyModel) error {
	asked := client.SandboxPolicy{
		ProjectID: m.ProjectID.ValueString(), Isolation: m.Isolation.ValueString(), Templates: m.Templates,
		EgressMode: m.EgressMode.ValueString(), EgressAllow: m.EgressAllow, Approvals: m.Approvals.ValueBool(),
	}
	if asked.Isolation == "" && len(asked.Templates) == 0 && asked.EgressMode == "open" {
		return fmt.Errorf("it has no rule: give an isolation, templates or an egress_mode")
	}
	saved, err := r.client.SetSandboxPolicy(ctx, asked)
	if err != nil {
		return err
	}
	m.ID = types.StringValue(wholeOrganization)
	if asked.ProjectID != "" {
		m.ID = types.StringValue(asked.ProjectID)
	}
	m.Opened, _ = types.ListValueFrom(ctx, types.StringType, append([]string{}, saved.EgressAllow...))
	return nil
}

func (r *sandboxPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sandboxPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Saving would replace the rules that somebody wrote.
	_, exists, err := r.client.FindSandboxPolicy(ctx, plan.ProjectID.ValueString())
	if err == nil && exists {
		id := plan.ProjectID.ValueString()
		if id == "" {
			id = wholeOrganization
		}
		err = fmt.Errorf("there are rules already: bring them in with terraform import and the id %s", id)
	}
	if err == nil {
		err = r.save(ctx, &plan)
	}
	if err != nil {
		resp.Diagnostics.AddError("Save rules failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sandboxPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sandboxPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	saved, ok, err := r.client.FindSandboxPolicy(ctx, state.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List rules failed", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Isolation = types.StringNull()
	if saved.Isolation != "" {
		state.Isolation = types.StringValue(saved.Isolation)
	}
	if len(state.Templates)+len(saved.Templates) > 0 {
		state.Templates = saved.Templates
	}
	state.EgressMode, state.Approvals = types.StringValue(saved.EgressMode), types.BoolValue(saved.Approvals)
	var before []string
	if !state.Opened.IsNull() {
		resp.Diagnostics.Append(state.Opened.ElementsAs(ctx, &before, false)...)
	}
	// "@python" is saved as its addresses: it is a change only when they are not the ones of the last time.
	if !slices.Equal(before, saved.EgressAllow) {
		state.EgressAllow = saved.EgressAllow
	}
	state.Opened, _ = types.ListValueFrom(ctx, types.StringType, append([]string{}, saved.EgressAllow...))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sandboxPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sandboxPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.save(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Save rules failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sandboxPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sandboxPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SetSandboxPolicy(ctx, client.SandboxPolicy{ProjectID: state.ProjectID.ValueString()}); err != nil {
		resp.Diagnostics.AddError("Delete rules failed", err.Error())
	}
}

func (r *sandboxPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	if req.ID != wholeOrganization {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), req.ID)...)
	}
}
