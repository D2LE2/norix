package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure      = &sharedVariableResource{}
	_ resource.ResourceWithImportState    = &sharedVariableResource{}
	_ resource.ResourceWithValidateConfig = &sharedVariableResource{}
)

type sharedVariableResource struct {
	client *client.Client
}

type sharedVariableModel struct {
	ID            types.String `tfsdk:"id"`
	TeamID        types.String `tfsdk:"team_id"`
	ProjectID     types.String `tfsdk:"project_id"`
	EnvironmentID types.String `tfsdk:"environment_id"`
	Key           types.String `tfsdk:"key"`
	Value         types.String `tfsdk:"value"`
	Secret        types.Bool   `tfsdk:"secret"`
}

func (m sharedVariableModel) scope() client.VariableScope {
	return client.VariableScope{TeamID: m.TeamID.ValueString(), ProjectID: m.ProjectID.ValueString(), EnvironmentID: m.EnvironmentID.ValueString()}
}

func NewSharedVariableResource() resource.Resource { return &sharedVariableResource{} }

func (r *sharedVariableResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shared_variable"
}

func (r *sharedVariableResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	place := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: description,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A variable that several apps share: of a team, of a project, of an environment, or of the whole organization when none is given. An app gets a new value in its next deploy.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Its place and its name, as `terraform import` needs it.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team_id":        place("Only for this team."),
			"project_id":     place("Only for this project."),
			"environment_id": place("Only for this environment of the project. It needs `project_id`."),
			"key": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"value": schema.StringAttribute{
				Required:            true,
				Sensitive:           true,
				MarkdownDescription: "The plan hides it, but **the state has it in clear text**.",
			},
			"secret": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "The panel never shows the value again. Terraform then does not see a change that is made there.",
			},
		},
	}
}

func (r *sharedVariableResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m sharedVariableModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if !m.TeamID.IsNull() && !m.ProjectID.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("team_id"), "Two places", "Use team_id or project_id, not both.")
	}
	if !m.EnvironmentID.IsNull() && m.ProjectID.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("environment_id"), "Missing project", "environment_id needs project_id.")
	}
}

func (r *sharedVariableResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *sharedVariableResource) save(ctx context.Context, m sharedVariableModel) error {
	return r.client.SaveSharedVariable(ctx, m.scope(), client.SharedVariable{
		Key: m.Key.ValueString(), Value: m.Value.ValueString(), Secret: m.Secret.ValueBool(),
	})
}

func (r *sharedVariableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sharedVariableModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(variableID(plan.scope(), plan.Key.ValueString()))
	// Saving would replace the value that somebody wrote in the panel.
	_, exists, err := r.client.FindSharedVariable(ctx, plan.scope(), plan.Key.ValueString())
	if err == nil && exists {
		err = fmt.Errorf("it already exists: bring it in with terraform import and the id %s", plan.ID.ValueString())
	}
	if err == nil {
		err = r.save(ctx, plan)
	}
	if err != nil {
		resp.Diagnostics.AddError("Create variable failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sharedVariableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sharedVariableModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	entry, ok, err := r.client.FindSharedVariable(ctx, state.scope(), state.Key.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List variables failed", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Secret = types.BoolValue(entry.Secret)
	if !entry.Secret || state.Value.IsNull() {
		state.Value = types.StringValue(entry.Value)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sharedVariableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sharedVariableModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.save(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Update variable failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sharedVariableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sharedVariableModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSharedVariable(ctx, state.scope(), state.Key.ValueString()); err != nil {
		resp.Diagnostics.AddError("Delete variable failed", err.Error())
	}
}

func variableID(s client.VariableScope, key string) string {
	switch {
	case s.TeamID != "":
		return "team/" + s.TeamID + "/" + key
	case s.EnvironmentID != "":
		return "environment/" + s.ProjectID + "/" + s.EnvironmentID + "/" + key
	case s.ProjectID != "":
		return "project/" + s.ProjectID + "/" + key
	default:
		return "organization/" + key
	}
}

func parseVariableID(id string) (s client.VariableScope, key string, ok bool) {
	parts := strings.Split(id, "/")
	key = parts[len(parts)-1]
	switch {
	case parts[0] == "organization" && len(parts) == 2:
	case parts[0] == "team" && len(parts) == 3:
		s.TeamID = parts[1]
	case parts[0] == "project" && len(parts) == 3:
		s.ProjectID = parts[1]
	case parts[0] == "environment" && len(parts) == 4:
		s.ProjectID, s.EnvironmentID = parts[1], parts[2]
	default:
		return s, "", false
	}
	return s, key, key != ""
}

func (r *sharedVariableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	scope, key, ok := parseVariableID(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use organization/KEY, team/TEAM_ID/KEY, project/PROJECT_ID/KEY or environment/PROJECT_ID/ENVIRONMENT_ID/KEY")
		return
	}
	for name, value := range map[string]string{
		"id": req.ID, "key": key, "team_id": scope.TeamID, "project_id": scope.ProjectID, "environment_id": scope.EnvironmentID,
	} {
		if value != "" {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
		}
	}
}
