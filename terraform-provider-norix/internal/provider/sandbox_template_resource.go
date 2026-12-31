package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// withClient is what every resource of the sandboxes has.
type withClient struct{ client *client.Client }

func (r *withClient) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// A size or an isolation that Norix fills when it is not given. Another one is another resource.
func filledNumber(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Optional: true, Computed: true, MarkdownDescription: description,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown(), int64planmodifier.RequiresReplace()},
	}
}

func fixedText(description string, required bool) schema.StringAttribute {
	return schema.StringAttribute{
		Required: required, Optional: !required, MarkdownDescription: description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

func fixedList(description string) schema.ListAttribute {
	return schema.ListAttribute{
		Optional: true, ElementType: types.StringType, MarkdownDescription: description,
		PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
	}
}

var _ resource.ResourceWithImportState = &sandboxTemplateResource{}

type sandboxTemplateResource struct{ withClient }

type sandboxTemplateModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	Name         types.String `tfsdk:"name"`
	From         types.String `tfsdk:"from"`
	Run          []string     `tfsdk:"run"`
	StartCommand types.String `tfsdk:"start_command"`
	ReadyCommand types.String `tfsdk:"ready_command"`
	Isolation    types.String `tfsdk:"isolation"`
	CPU          types.Int64  `tfsdk:"cpu"`
	MemoryMB     types.Int64  `tfsdk:"memory_mb"`
	DiskMB       types.Int64  `tfsdk:"disk_mb"`
	Env          types.Map    `tfsdk:"env"`
	EgressAllow  []string     `tfsdk:"egress_allow"`
	Outside      types.Bool   `tfsdk:"outside"`
	Version      types.Int64  `tfsdk:"version"`
	Reference    types.String `tfsdk:"reference"`
	Tier         types.String `tfsdk:"tier"`
}

func NewSandboxTemplateResource() resource.Resource { return &sandboxTemplateResource{} }

func (r *sandboxTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sandbox_template"
}

func (r *sandboxTemplateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: description, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	from := fixedText("What it starts with: `blank` (the default), `python`, `node`, `go`, another template, or an image such as `image:debian:12-slim`.", false)
	from.Computed, from.Default = true, stringdefault.StaticString("blank")
	resp.Schema = schema.Schema{
		MarkdownDescription: "One version of a template for sandboxes (Beta). A version never changes: any change here builds the next one, and removes this. With `create_before_destroy`, there is always one that is ready. The build is part of `apply`, and can take some minutes.",
		Attributes: map[string]schema.Attribute{
			"id":            computed("The id of this version."),
			"project_id":    fixedText("The project that can use it.", true),
			"name":          fixedText("Its name. Two resources with the same name are two versions.", true),
			"from":          from,
			"run":           fixedList("Commands for `sh`, one after the other. The first one that fails ends the build."),
			"start_command": fixedText("A program that is already running in its sandboxes. Only in a micro-VM.", false),
			"ready_command": fixedText("The program is ready when this command ends well.", false),
			"isolation":     fixedText("`best-available` (the default), `require-microvm`, `require-gvisor` or `allow-container`. `tier` has the result.", false),
			"cpu":           filledNumber("Processors of the build and of its sandboxes."),
			"memory_mb":     filledNumber("Memory of the build and of its sandboxes."),
			"disk_mb":       filledNumber("Disk of the build and of its sandboxes."),
			"env": schema.MapAttribute{
				Optional: true, ElementType: types.StringType, PlanModifiers: []planmodifier.Map{mapplanmodifier.RequiresReplace()},
				MarkdownDescription: "Variables. Do not put a secret: everybody who starts from the template can read it, and it is in the state.",
			},
			"egress_allow": fixedList("The only addresses that the build can open, such as `@python` or `example.com:443`. Without it, all of them."),
			"outside": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false), PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
				MarkdownDescription: "Also keep it, encrypted, in the place of the backups, so other nodes can start from it.",
			},
			"version": schema.Int64Attribute{
				Computed: true, MarkdownDescription: "The number of this version.", PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"reference": computed("`name@version`, to start from exactly this one."),
			"tier":      computed("The isolation that it has: `microvm`, `gvisor` or `container`."),
		},
	}
}

// fill writes what the server says. The rest was only in the request.
func (m *sandboxTemplateModel) fill(t client.SandboxTemplate) {
	optional := func(value string) types.String {
		if value == "" {
			return types.StringNull()
		}
		return types.StringValue(value)
	}
	m.ID, m.ProjectID, m.Name, m.From = types.StringValue(t.ID), types.StringValue(t.ProjectID), types.StringValue(t.Name), types.StringValue(t.Base)
	if len(m.Run)+len(t.Steps) > 0 {
		m.Run = t.Steps
	}
	m.StartCommand, m.ReadyCommand = optional(t.StartCommand), optional(t.ReadyCommand)
	m.CPU, m.MemoryMB, m.DiskMB = types.Int64Value(t.CPU), types.Int64Value(t.MemoryMB), types.Int64Value(t.DiskMB)
	m.Outside, m.Version, m.Tier = types.BoolValue(t.Outside), types.Int64Value(t.Version), types.StringValue(t.Tier)
	m.Reference = types.StringValue(t.Name + "@" + strconv.FormatInt(t.Version, 10))
}

func (r *sandboxTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sandboxTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	env := map[string]string{}
	if !plan.Env.IsNull() {
		resp.Diagnostics.Append(plan.Env.ElementsAs(ctx, &env, false)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	asked := client.SandboxTemplate{
		ProjectID: plan.ProjectID.ValueString(), Name: plan.Name.ValueString(), Base: plan.From.ValueString(), Steps: plan.Run,
		StartCommand: plan.StartCommand.ValueString(), ReadyCommand: plan.ReadyCommand.ValueString(), Isolation: plan.Isolation.ValueString(),
		CPU: plan.CPU.ValueInt64(), MemoryMB: plan.MemoryMB.ValueInt64(), DiskMB: plan.DiskMB.ValueInt64(),
		Env: env, EgressAllow: plan.EgressAllow, Outside: plan.Outside.ValueBool(),
	}
	if len(plan.EgressAllow) > 0 {
		asked.EgressMode = "restricted"
	}
	built, err := r.client.BuildSandboxTemplate(ctx, asked)
	if err != nil {
		if built.ID != "" { // Terraform would not know about it.
			_ = r.client.DeleteSandboxTemplate(context.WithoutCancel(ctx), built.ProjectID, built.Name, built.Version)
		}
		resp.Diagnostics.AddError("Build template failed", err.Error())
		return
	}
	plan.fill(built)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sandboxTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sandboxTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	items, err := r.client.ListSandboxTemplates(ctx, state.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List templates failed", err.Error())
		return
	}
	for _, item := range items {
		if item.ID == state.ID.ValueString() && item.State == "ready" {
			state.fill(item)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

// Update has nothing to do: every change is another version.
func (r *sandboxTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.State.Raw = req.Plan.Raw
}

func (r *sandboxTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sandboxTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSandboxTemplate(ctx, state.ProjectID.ValueString(), state.Name.ValueString(), state.Version.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Delete template failed", err.Error())
	}
}

func (r *sandboxTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, id, ok := strings.Cut(req.ID, "/")
	if !ok || project == "" || id == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Use PROJECT_ID/TEMPLATE_ID. norix sandbox template ls has the ids.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
