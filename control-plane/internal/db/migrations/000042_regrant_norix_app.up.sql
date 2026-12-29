-- Repair / ensure norix_app table ACLs (labs sometimes lose GRANTs after role recreate or restore --no-acl).
-- Idempotent: safe to re-run via migrate.

GRANT USAGE ON SCHEMA public TO norix_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON
    organizations, users, sessions,
    projects, workloads,
    join_tokens, nodes,
    deployments, workload_logs,
    builds, build_logs, build_secrets, webhook_tokens,
    domain_routes, edge_snapshots,
    backups,
    workload_replicas,
    project_network, workload_egress_policies, network_dns_records, platform_certificates,
    metric_samples, log_segments, alert_rules, alert_events,
    managed_databases,
    sandboxes,
    pr_previews,
    wasm_functions,
    teams, team_roles, team_members, team_quotas, sso_providers, user_totp_secrets,
    oidc_login_states,
    workload_releases,
    user_api_tokens,
    compose_stacks, compose_stack_logs, compose_stack_variables,
    notification_channels, notification_outbox,
    variable_stores, variable_entries, workload_variable_refs,
    environments
TO norix_app;

GRANT SELECT, INSERT ON audit_events TO norix_app;
GRANT SELECT, INSERT ON usage_records TO norix_app;

-- Sequences used by app role inserts
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO norix_app;
