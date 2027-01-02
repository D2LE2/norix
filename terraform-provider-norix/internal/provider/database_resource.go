package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int32default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure   = &databaseResource{}
	_ resource.ResourceWithImportState = &databaseResource{}
)

type databaseResource struct {
	client *client.Client
}

type databaseModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	EnvironmentID  types.String `tfsdk:"environment_id"`
	Name           types.String `tfsdk:"name"`
	Engine         types.String `tfsdk:"engine"`
	BackupSchedule types.String `tfsdk:"backup_schedule"`
	BackupKeep     types.Int32  `tfsdk:"backup_keep"`
	MemoryLimitMB  types.Int64  `tfsdk:"memory_limit_mb"`
	ConnectionURI  types.String `tfsdk:"connection_uri"`
	NodeID         types.String `tfsdk:"node_id"`
	Status         types.String `tfsdk:"status"`
}

func NewDatabaseResource() resource.Resource { return &databaseResource{} }

func (r *databaseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database"
}

func (r *databaseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A database that Norix runs on a node. Creating it waits until it accepts connections. " +
			"**Changing its project, its environment, its name or its engine makes a new and empty one**: add `lifecycle { prevent_destroy = true }` to the ones that matter. " +
			"Destroying it leaves its volume and its backups on the node.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"project_id": schema.StringAttribute{Required: true, PlanModifiers: fixed},
			"environment_id": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Production when it is not given.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"name":   schema.StringAttribute{Required: true, PlanModifiers: fixed},
			"engine": schema.StringAttribute{Required: true, PlanModifiers: fixed, MarkdownDescription: "`postgres`, `mysql`, `mariadb` or `redis`."},
			"backup_schedule": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				MarkdownDescription: "Five fields of crontab in UTC, such as `0 3 * * *`. **Empty: no automatic backups.**",
			},
			"backup_keep": schema.Int32Attribute{
				Optional: true, Computed: true, Default: int32default.StaticInt32(7),
				MarkdownDescription: "Automatic backups that stay, from 1 to 100.",
			},
			"memory_limit_mb": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(0),
				MarkdownDescription: "The most memory that it can use, 64 or more. It changes without stopping the database. **0: no limit.**",
			},
			"connection_uri": schema.StringAttribute{
				Computed: true, Sensitive: true, PlanModifiers: keep,
				MarkdownDescription: "With the password, for an app of the same environment on the same node. **The state has it in clear text.**",
			},
			"node_id": schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"status":  schema.StringAttribute{Computed: true},
		},
	}
}

func (r *databaseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

const enginePrefix = "MANAGED_DATABASE_ENGINE_"

func (m *databaseModel) fromAPI(d client.Database) {
	m.ID = types.StringValue(d.ID)
	m.ProjectID = types.StringValue(d.ProjectID)
	m.EnvironmentID = types.StringValue(d.EnvironmentID)
	m.Name = types.StringValue(d.Name)
	m.Engine = types.StringValue(strings.ToLower(strings.TrimPrefix(d.Engine, enginePrefix)))
	m.BackupSchedule = types.StringValue(d.BackupSchedule)
	m.BackupKeep = types.Int32Value(d.BackupKeep)
	m.MemoryLimitMB = types.Int64Value(d.MemoryLimitMB)
	m.NodeID = types.StringValue(d.NodeID)
	m.Status = types.StringValue(d.Status)
}

func (r *databaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keep := plan.BackupKeep.ValueInt32()
	created, err := r.client.CreateDatabase(ctx, client.Database{
		ProjectID: plan.ProjectID.ValueString(), EnvironmentID: plan.EnvironmentID.ValueString(), Name: plan.Name.ValueString(),
		Engine: enginePrefix + strings.ToUpper(plan.Engine.ValueString()), BackupSchedule: plan.BackupSchedule.ValueString(),
		MemoryLimitMB: plan.MemoryLimitMB.ValueInt64(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Create database failed", err.Error())
		return
	}
	// The state is saved first, so a failure after this does not lose the database.
	plan.fromAPI(created)
	plan.ConnectionURI = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if created.BackupKeep != keep {
		if _, err := r.client.SetDatabaseBackups(ctx, created.ID, created.BackupSchedule, keep); err != nil {
			resp.Diagnostics.AddError("Set backups failed", err.Error())
			return
		}
	}
	ready, err := r.client.WaitDatabase(ctx, created.ProjectID, created.ID, 2*time.Second)
	if err != nil {
		resp.Diagnostics.AddError("Database not ready", err.Error())
		return
	}
	uri, err := r.client.DatabaseURI(ctx, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Read the address failed", err.Error())
		return
	}
	plan.fromAPI(ready)
	plan.ConnectionURI = types.StringValue(uri)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, ok, err := r.client.FindDatabase(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List databases failed", err.Error())
		return
	}
	if !ok || d.Status == "deleting" {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fromAPI(d)
	if state.ConnectionURI.IsNull() { // Only once: each read is in the audit log of the panel.
		uri, err := r.client.DatabaseURI(ctx, d.ID)
		if err != nil {
			resp.Diagnostics.AddError("Read the address failed", err.Error())
			return
		}
		state.ConnectionURI = types.StringValue(uri)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Only the backups and the memory can change without a new database.
func (r *databaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state databaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.MemoryLimitMB.Equal(state.MemoryLimitMB) {
		if _, err := r.client.SetDatabaseMemory(ctx, plan.ID.ValueString(), plan.MemoryLimitMB.ValueInt64()); err != nil {
			resp.Diagnostics.AddError("Set the memory failed", err.Error())
			return
		}
	}
	d, err := r.client.SetDatabaseBackups(ctx, plan.ID.ValueString(), plan.BackupSchedule.ValueString(), plan.BackupKeep.ValueInt32())
	if err != nil {
		resp.Diagnostics.AddError("Set backups failed", err.Error())
		return
	}
	plan.fromAPI(d)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if err := r.client.DeleteDatabase(ctx, state.ProjectID.ValueString(), state.ID.ValueString(), 2*time.Second); err != nil {
		resp.Diagnostics.AddError("Delete database failed", err.Error())
	}
}

func (r *databaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, id, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || id == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Use project_id/database_id")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
