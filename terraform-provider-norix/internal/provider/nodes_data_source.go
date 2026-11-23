package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/xiron902224/norix/terraform-provider-norix/internal/client"
)

var (
	_ datasource.DataSource              = &nodesDataSource{}
	_ datasource.DataSourceWithConfigure = &nodesDataSource{}
)

type nodesDataSource struct {
	client *client.Client
}

type nodesDataSourceModel struct {
	ID    types.String   `tfsdk:"id"`
	Nodes []nodeDSModel  `tfsdk:"nodes"`
}

type nodeDSModel struct {
	ID     types.String `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Status types.String `tfsdk:"status"`
	Role   types.String `tfsdk:"role"`
	Zone   types.String `tfsdk:"zone"`
}

func NewNodesDataSource() datasource.DataSource { return &nodesDataSource{} }

func (d *nodesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_nodes"
}

func (d *nodesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "List enrolled Norix nodes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"nodes": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":     schema.StringAttribute{Computed: true},
						"name":   schema.StringAttribute{Computed: true},
						"status": schema.StringAttribute{Computed: true},
						"role":   schema.StringAttribute{Computed: true},
						"zone":   schema.StringAttribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *nodesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *nodesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	items, err := d.client.ListNodes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("List nodes failed", err.Error())
		return
	}
	out := nodesDataSourceModel{
		ID:    types.StringValue(d.client.Endpoint()),
		Nodes: make([]nodeDSModel, 0, len(items)),
	}
	for _, n := range items {
		out.Nodes = append(out.Nodes, nodeDSModel{
			ID:     types.StringValue(n.ID),
			Name:   types.StringValue(n.Name),
			Status: types.StringValue(n.Status),
			Role:   types.StringValue(n.Role),
			Zone:   types.StringValue(n.Zone),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}
