package provider

import (
	"context"
	"fmt"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSourceWithConfigure = &sandboxTemplatesDataSource{}

type sandboxTemplatesDataSource struct{ client *client.Client }

type sandboxTemplatesModel struct {
	ProjectID types.String        `tfsdk:"project_id"`
	Templates []sandboxTemplateDS `tfsdk:"templates"`
}

type sandboxTemplateDS struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Name      types.String `tfsdk:"name"`
	Version   types.Int64  `tfsdk:"version"`
	State     types.String `tfsdk:"state"`
	Tier      types.String `tfsdk:"tier"`
}

func NewSandboxTemplatesDataSource() datasource.DataSource { return &sandboxTemplatesDataSource{} }

func (d *sandboxTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sandbox_templates"
}

func (d *sandboxTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	text := schema.StringAttribute{Computed: true}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The templates for sandboxes (Beta), with all their versions.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{Optional: true, MarkdownDescription: "Only the ones of this project."},
			"templates": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": text, "project_id": text, "name": text, "version": schema.Int64Attribute{Computed: true}, "tier": text,
					"state": schema.StringAttribute{Computed: true, MarkdownDescription: "`building`, `ready` or `failed`."},
				}},
			},
		},
	}
}

func (d *sandboxTemplatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type", fmt.Sprintf("%T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *sandboxTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model sandboxTemplatesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	items, err := d.client.ListSandboxTemplates(ctx, model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("List templates failed", err.Error())
		return
	}
	model.Templates = make([]sandboxTemplateDS, 0, len(items))
	for _, it := range items {
		model.Templates = append(model.Templates, sandboxTemplateDS{
			ID: types.StringValue(it.ID), ProjectID: types.StringValue(it.ProjectID), Name: types.StringValue(it.Name),
			Version: types.Int64Value(it.Version), State: types.StringValue(it.State), Tier: types.StringValue(it.Tier),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
