package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/xiron902224/norix/terraform-provider-norix/internal/client"
)

var (
	_ resource.Resource                = &domainResource{}
	_ resource.ResourceWithConfigure   = &domainResource{}
	_ resource.ResourceWithImportState = &domainResource{}
)

type domainResource struct {
	client *client.Client
}

type domainModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	WorkloadID types.String `tfsdk:"workload_id"`
	Hostname   types.String `tfsdk:"hostname"`
	TLSMode    types.String `tfsdk:"tls_mode"`
	Status     types.String `tfsdk:"status"`
	HTTPSURL   types.String `tfsdk:"https_url"`
}

func NewDomainResource() resource.Resource { return &domainResource{} }

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Assign a hostname to a workload (AssignDomain / UnassignDomain).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Needed to ListDomains on Read.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"workload_id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"hostname": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"tls_mode": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(""),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"status":    schema.StringAttribute{Computed: true},
			"https_url": schema.StringAttribute{Computed: true},
		},
	}
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	route, err := r.client.AssignDomain(ctx, plan.WorkloadID.ValueString(), plan.Hostname.ValueString(), plan.TLSMode.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Assign domain failed", err.Error())
		return
	}
	plan.ID = types.StringValue(route.ID)
	plan.Status = types.StringValue(route.Status)
	plan.HTTPSURL = types.StringValue(route.HTTPSURL)
	if route.TLSMode != "" {
		plan.TLSMode = types.StringValue(route.TLSMode)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	routes, err := r.client.ListDomains(ctx, state.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List domains failed", err.Error())
		return
	}
	route, ok := client.FindDomain(routes, state.ID.ValueString())
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	state.WorkloadID = types.StringValue(route.WorkloadID)
	state.Hostname = types.StringValue(route.Hostname)
	state.TLSMode = types.StringValue(route.TLSMode)
	state.Status = types.StringValue(route.Status)
	state.HTTPSURL = types.StringValue(route.HTTPSURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update not supported", "norix_domain changes force replacement")
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.UnassignDomain(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Unassign domain failed", err.Error())
	}
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// project_id/domain_id
	id := req.ID
	var projectID, domainID string
	for i := 0; i < len(id); i++ {
		if id[i] == '/' {
			projectID = id[:i]
			domainID = id[i+1:]
			break
		}
	}
	if projectID == "" || domainID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Use project_id/domain_id")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), domainID)...)
}
