package provider

import (
	"context"
	"os"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.Provider = &norixProvider{}

type norixProvider struct {
	version string
}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &norixProvider{version: version}
	}
}

func (p *norixProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "norix"
	resp.Version = p.version
}

func (p *norixProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Norix projects, workloads, domains, and nodes via the control-plane Connect API (PAT).",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Control plane base URL. Defaults to `NORIX_API` / `NORIX_URL` or `http://127.0.0.1:8080`.",
			},
			"token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "PAT (`norix_pat_…`). Defaults to `NORIX_TOKEN`.",
			},
		},
	}
}

func (p *norixProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "http://127.0.0.1:8080"
	if v := os.Getenv("NORIX_API"); v != "" {
		endpoint = v
	} else if v := os.Getenv("NORIX_URL"); v != "" {
		endpoint = v
	}
	if !config.Endpoint.IsNull() && !config.Endpoint.IsUnknown() && config.Endpoint.ValueString() != "" {
		endpoint = config.Endpoint.ValueString()
	}

	token := os.Getenv("NORIX_TOKEN")
	if !config.Token.IsNull() && !config.Token.IsUnknown() && config.Token.ValueString() != "" {
		token = config.Token.ValueString()
	}

	api, err := client.New(endpoint, token)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Norix client", err.Error())
		return
	}
	resp.DataSourceData = api
	resp.ResourceData = api
}

func (p *norixProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewProjectResource,
		NewWorkloadResource,
		NewDomainResource,
		NewNodeResource,
		NewJoinTokenResource,
		NewDatabaseResource,
		NewSharedVariableResource,
		NewSandboxTemplateResource,
		NewSandboxPoolResource,
		NewSandboxPolicyResource,
	}
}

func (p *norixProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewNodesDataSource,
		NewSandboxTemplatesDataSource,
	}
}
