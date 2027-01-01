package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int32default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int32planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &workloadResource{}
	_ resource.ResourceWithConfigure   = &workloadResource{}
	_ resource.ResourceWithImportState = &workloadResource{}
)

type workloadResource struct {
	client *client.Client
}

type workloadModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Name           types.String `tfsdk:"name"`
	ImageOrSource  types.String `tfsdk:"image_or_source"`
	SourceKind     types.String `tfsdk:"source_kind"`
	GitURL         types.String `tfsdk:"git_url"`
	GitRef         types.String `tfsdk:"git_ref"`
	DockerfilePath types.String `tfsdk:"dockerfile_path"`
	CPUShares      types.Int32  `tfsdk:"cpu_shares"`
	MemoryLimitMB  types.Int64  `tfsdk:"memory_limit_mb"`
	ContainerPort  types.Int32  `tfsdk:"container_port"`
	ReplicaCount   types.Int32  `tfsdk:"replica_count"`
	IdleSeconds    types.Int32  `tfsdk:"idle_seconds"`
	EnvVars        types.Map    `tfsdk:"env_vars"`
	Status         types.String `tfsdk:"status"`
	Endpoint       types.String `tfsdk:"endpoint"`
}

func NewWorkloadResource() resource.Resource { return &workloadResource{} }

func (r *workloadResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workload"
}

func (r *workloadResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Norix workload (image or git source). Creating or changing it also deploys it, and waits until it runs.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name":            schema.StringAttribute{Required: true},
			"image_or_source": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"source_kind":     schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("image")},
			"git_url":         schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"git_ref":         schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"dockerfile_path": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"cpu_shares":      schema.Int32Attribute{Optional: true, Computed: true, Default: int32default.StaticInt32(1024)},
			"memory_limit_mb": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(512)},
			"container_port":  schema.Int32Attribute{Optional: true, Computed: true, Default: int32default.StaticInt32(80)},
			"replica_count":   schema.Int32Attribute{Optional: true, Computed: true, Default: int32default.StaticInt32(1)},
			"idle_seconds": schema.Int32Attribute{
				Optional: true, Computed: true,
				PlanModifiers:       []planmodifier.Int32{int32planmodifier.UseStateForUnknown()},
				MarkdownDescription: "The app stops after this time without visits, and wakes up with the next one: from 60 to 86400, or 0 to be always on. Only an app with one replica and no volume. Without this setting, Terraform leaves the one of the panel, which is 0 in a new app.",
			},
			"env_vars": schema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "All the variables of the app: one that is not here is removed. Without this setting, Terraform does not touch the ones of the panel. The plan hides the values, but **the state has them in clear text**. The server never returns them, so Terraform only sees a change of a value when it is made here.",
			},
			"status":   schema.StringAttribute{Computed: true},
			"endpoint": schema.StringAttribute{Computed: true},
		},
	}
}

func (r *workloadResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *workloadResource) toAPI(m workloadModel) client.Workload {
	return client.Workload{
		EnvVars:        stringMap(m.EnvVars),
		ID:             m.ID.ValueString(),
		ProjectID:      m.ProjectID.ValueString(),
		Name:           m.Name.ValueString(),
		ImageOrSource:  m.ImageOrSource.ValueString(),
		SourceKind:     m.SourceKind.ValueString(),
		GitURL:         m.GitURL.ValueString(),
		GitRef:         m.GitRef.ValueString(),
		DockerfilePath: m.DockerfilePath.ValueString(),
		CPUShares:      m.CPUShares.ValueInt32(),
		MemoryLimitMB:  m.MemoryLimitMB.ValueInt64(),
		ContainerPort:  m.ContainerPort.ValueInt32(),
		ReplicaCount:   m.ReplicaCount.ValueInt32(),
	}
}

// stringMap is nil when the setting is not in the configuration.
func stringMap(m types.Map) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}
	out := map[string]string{}
	for key, value := range m.Elements() {
		out[key] = value.(types.String).ValueString()
	}
	return out
}

// The server returns this in place of a secret.
const hiddenValue = "********"

// mergeHidden is what the server has, with the values that it hides taken from the state.
func mergeHidden(state types.Map, remote map[string]string) types.Map {
	if state.IsNull() { // Terraform does not manage them.
		return state
	}
	known := state.Elements()
	out := map[string]attr.Value{}
	for key, value := range remote {
		out[key] = types.StringValue(value)
		if old, ok := known[key]; ok && value == hiddenValue {
			out[key] = old
		}
	}
	return types.MapValueMust(types.StringType, out)
}

// keepEmpty hides the value that the server gives to an empty setting: Terraform would see a change.
func keepEmpty(planned types.String, got, serverDefault string) types.String {
	if got == serverDefault && planned.ValueString() == "" && !planned.IsNull() {
		return planned
	}
	return types.StringValue(got)
}

// deploy runs the saved workload. The state is already stored, so a failure does not lose it.
func (r *workloadResource) deploy(ctx context.Context, m *workloadModel, saved client.Workload, state *tfsdk.State, diags *diag.Diagnostics) {
	r.fromAPI(m, saved)
	diags.Append(state.Set(ctx, m)...)
	if diags.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	running, err := r.client.Deploy(ctx, saved, 2*time.Second)
	if err != nil {
		diags.AddError("Deploy failed", err.Error())
		return
	}
	r.fromAPI(m, running)
	diags.Append(state.Set(ctx, m)...)
}

func (r *workloadResource) fromAPI(m *workloadModel, w client.Workload) {
	m.ID = types.StringValue(w.ID)
	m.ProjectID = types.StringValue(w.ProjectID)
	m.Name = types.StringValue(w.Name)
	if w.SourceKind != "git" || m.ImageOrSource.IsNull() { // Each build of a Git workload has a new image.
		m.ImageOrSource = types.StringValue(w.ImageOrSource)
	}
	m.SourceKind = types.StringValue(w.SourceKind)
	m.GitURL = types.StringValue(w.GitURL)
	m.GitRef = keepEmpty(m.GitRef, w.GitRef, "main")
	m.DockerfilePath = keepEmpty(m.DockerfilePath, w.DockerfilePath, "Dockerfile")
	m.CPUShares = types.Int32Value(w.CPUShares)
	m.MemoryLimitMB = types.Int64Value(w.MemoryLimitMB)
	m.ContainerPort = types.Int32Value(w.ContainerPort)
	m.ReplicaCount = types.Int32Value(w.ReplicaCount)
	m.IdleSeconds = types.Int32Value(w.Idle.Seconds)
	m.Status = types.StringValue(w.Status)
	m.Endpoint = types.StringValue(w.Endpoint)
}

func (r *workloadResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workloadModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreateWorkload(ctx, r.toAPI(plan))
	if err != nil {
		resp.Diagnostics.AddError("Create workload failed", err.Error())
		return
	}
	if seconds := plan.IdleSeconds.ValueInt32(); seconds > 0 {
		if err := r.client.SetIdle(ctx, created.ID, seconds); err != nil {
			r.fromAPI(&plan, created)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Set idle_seconds failed", err.Error())
			return
		}
	}
	r.deploy(ctx, &plan, created, &resp.State, &resp.Diagnostics)
}

func (r *workloadResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workloadModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	items, err := r.client.ListWorkloads(ctx, state.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List workloads failed", err.Error())
		return
	}
	w, ok := client.FindWorkload(items, state.ID.ValueString())
	if !ok || w.Removing() {
		resp.State.RemoveResource(ctx)
		return
	}
	r.fromAPI(&state, w)
	state.EnvVars = mergeHidden(state.EnvVars, w.EnvVars)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *workloadResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan workloadModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// An app with this option cannot have more replicas: off goes before the other changes, and on after them.
	idle := func(now bool) bool {
		if plan.IdleSeconds.IsUnknown() || !now {
			return true
		}
		err := r.client.SetIdle(ctx, plan.ID.ValueString(), plan.IdleSeconds.ValueInt32())
		if err != nil {
			resp.Diagnostics.AddError("Set idle_seconds failed", err.Error())
		}
		return err == nil
	}
	off := plan.IdleSeconds.ValueInt32() == 0
	if !idle(off) {
		return
	}
	updated, err := r.client.UpdateWorkload(ctx, r.toAPI(plan))
	if err != nil {
		resp.Diagnostics.AddError("Update workload failed", err.Error())
		return
	}
	if !idle(!off) {
		return
	}
	r.deploy(ctx, &plan, updated, &resp.State, &resp.Diagnostics)
}

func (r *workloadResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workloadModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteWorkload(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Delete workload failed", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if err := r.client.WaitWorkloadGone(ctx, state.ProjectID.ValueString(), state.ID.ValueString(), 3*time.Second); err != nil {
		resp.Diagnostics.AddError("Delete workload not confirmed", err.Error())
	}
}

func (r *workloadResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import format: projectID/workloadID
	id := req.ID
	var projectID, workloadID string
	for i := 0; i < len(id); i++ {
		if id[i] == '/' {
			projectID = id[:i]
			workloadID = id[i+1:]
			break
		}
	}
	if projectID == "" || workloadID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Use project_id/workload_id")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), workloadID)...)
}
