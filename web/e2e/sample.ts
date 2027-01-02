import type { Page } from '@playwright/test'

/** The same data and the same hour every time, so that nothing changes by itself (#320, #601). */
export const NOW = new Date('2026-12-20T10:00:00Z')
const ago = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000).toISOString()
const seconds = (minutes: number) => Math.floor(NOW.getTime() / 1000) + minutes * 60

const MB = 1048576

const PROJECTS = [{ id: 'p1', name: 'Shop' }, { id: 'p2', name: 'Internal tools' }]
const ENVIRONMENTS = [{ id: 'e1', projectId: 'p1', name: 'Production', slug: 'production', isolated: false }, { id: 'e2', projectId: 'p1', name: 'Staging', slug: 'staging', isolated: true }]
const NODES = [
  { id: 'n1', name: 'fra-1', status: 'online', lastSeenAt: ago(0), role: 'worker', zone: 'eu', labels: { disk: 'ssd' }, cpuUsagePercent: 20, memoryFreeMb: '2400', diskFreeMb: '2970', diskTotalMb: '81920', diskAlert: 'critical', diskUse: { dataMb: '21400', imagesMb: '16900', removableMb: '17600' }, capabilities: { dockerSocket: true, memoryTotalMb: '4000', cpuCores: 2, hostname: 'fra-1', agentVersion: '1.0.0' }, sandboxTiers: ['container', 'gvisor'] },
  { id: 'n2', name: 'a-node-with-a-very-long-name-that-has-to-fit', status: 'offline', lastSeenAt: ago(95), role: 'worker', zone: 'eu', cpuUsagePercent: 0, memoryFreeMb: '900', capabilities: { dockerSocket: true, memoryTotalMb: '2000', cpuCores: 2, hostname: 'fra-2', agentVersion: '0.9.0' } },
]
const image = (name: string, mb: number, app = '') => ({ name, sizeBytes: String(mb * 1048576), freesBytes: String(mb * 1048576), ...(app ? { appId: app, appName: 'web' } : {}) })
const CLEANUP = { id: 'c2', nodeId: 'n1', status: 'done', listOnly: true, createdAt: ago(1), finishedAt: ago(1), images: [image('norix/web:3f1c2a90', 6200, 'a1'), image('norix/web:77ab01de', 5900, 'a1'), image('ghcr.io/acme/reports-with-a-long-name:2026-11-02', 3100)] }
const APP = {
  id: 'a1', projectId: 'p1', name: 'web', runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:1.29', sourceKind: 'image', status: 'running', desiredGeneration: '2', ready: true,
  endpoint: 'http://203.0.113.4:30001', containerPort: 80, replicaCount: 2, memoryLimitMb: '256', cpuShares: 1024, maxSurge: 1, updateStrategy: 'rolling', scheduleStrategy: 'spread',
  assignedNodeId: 'n1', environmentId: 'e1', envVars: { TOKEN: '********', GREETING: 'hello', DB_PASSWORD: '${secret:vault:kv/web#DB_PASSWORD}' }, probeSpecJson: '{}', volumeMounts: [{ name: 'files', mountPath: '/files' }],
  volumeBackupsJson: JSON.stringify([{ id: 'b1', name: 'files', status: 'failed', error: 'no space left', created_at: ago(300) }]),
  placements: [{ index: 0, nodeName: 'fra-1', status: 'running', ready: true }, { index: 1, nodeName: 'fra-1', status: 'running', ready: true }],
}
const MAILER = { ...APP, id: 'a2', name: 'mailer', status: 'failed', lastError: 'manifest unknown', volumeMounts: [], volumeBackupsJson: '[]', placements: [] }
const DATABASE = {
  id: 'd1', projectId: 'p1', environmentId: 'e1', environmentName: 'Production', engine: 'MANAGED_DATABASE_ENGINE_POSTGRES', name: 'orders', status: 'ready', nodeId: 'n1',
  connectionUri: 'postgres://norix:***@norix-mdb-d1:5432/orders', hostPort: 20001, backupSchedule: '0 3 * * *', backupKeep: 7, containerId: 'abc', lastBackupAt: String(seconds(-420)), nextBackupAt: String(seconds(1020)),
}
const DOMAIN = {
  id: 'dom1', hostname: 'shop.example.com', status: 'active', last_error: '', tls_mode: 'acme', url: 'https://shop.example.com', app_id: 'a1', app_name: 'web', app_status: 'running', project_id: 'p1',
  node: 'fra-1', no_proxy: false, address: '203.0.113.4', dns: 'ok', found: ['203.0.113.4'], certificate: 'ok',
}
const run = (id: string, status: string, minutes: number, more = {}) => ({ id, jobId: 'j1', status, attempt: 1, nodeName: 'fra-1', scheduledAt: ago(minutes), createdAt: ago(minutes), startedAt: ago(minutes), finishedAt: ago(minutes - 2), ...more })
const RUNS = [run('r3', 'failed', 420, { reason: 'exit', error: 'it ended with code 3', exitCode: 3, attempt: 2 }), run('r2', 'succeeded', 900, { manual: true, scheduledAt: '' }), run('r1', 'succeeded', 1860)]
const JOB = {
  id: 'j1', projectId: 'p1', environmentId: 'e1', name: 'nightly-report', workloadId: 'a1', workloadName: 'web', command: 'bin/report --send', schedule: '0 3 * * *', timeZone: 'Europe/Madrid',
  concurrencyPolicy: 'forbid', maxRetries: 1, timeoutSeconds: 3600, variableNames: ['REPORT_TO'], nextAt: '2026-12-21T02:00:00Z', lastRun: RUNS[0],
}
const STACK = {
  id: 's1', projectId: 'p1', name: 'todo', gitUrl: 'https://github.com/acme/todo.git', gitRef: 'main', composePath: 'compose.yml', assignedNodeId: 'n1', desiredAction: 'up', status: 'running',
  publicServices: ['web'], domains: { web: 'todo.example.com' }, services: [{ name: 'web', state: 'running', ports: '80/tcp' }, { name: 'cache', state: 'running' }, { name: 'migrate', state: 'exited', exitCode: 0 }],
}
const resource = (kind: string, id: string, name: string, more: object) => ({ kind, id, name, environment_id: 'e1', source: '', from_git: false, status: 'running', domain: '', address: '', nodes: 'fra-1', changed_at: ago(60), ...more })
const deployment = (version: number, status: string, more = {}) => ({ id: `v${version}`, version, status, live: false, source: 'deploy', image: `nginx:1.${version}`, release_id: `r${version}`, at: ago(3000 - version * 60), ...more })
const points = Array.from({ length: 50 }, (_, i) => ({ at: seconds(i - 50), cpu: i === 20 ? 81 : 20 + (i % 5) * 3, memory_free_mb: 2048 - i * 10 }))
const usage = (memory: number, limit: number, free = 1638) => {
  const points = Array.from({ length: 50 }, (_, i) => ({ at: seconds(i - 50), cpu: i === 20 ? 31 : 12 + (i % 5) * 2, memory: (memory - 50 + i) * MB }))
  return {
    now: { cpu: 19, cpu_node: 'fra-1', memory: memory * MB, memory_limit: limit * MB, memory_node: 'fra-1', node_memory: 4000 * MB }, points,
    cpu_peak: { at: points[20].at, value: 34 }, memory_peak: { at: points[40].at, value: (memory + 3) * MB }, old_node: null, room: { node: 'fra-1', free_mb: free },
  }
}
const TEAM = { id: 't1', name: 'Default', slug: 'default', isDefault: true }

const REST: Record<string, unknown> = {
  home: {
    projects: [{ ...PROJECTS[0], environments: 2, resources: 4, failing: 1, busy: 0, running: 3 }, { ...PROJECTS[1], environments: 1, resources: 0, failing: 0, busy: 0, running: 0 }],
    attention: [{ kind: 'app', id: 'a2', project_id: 'p1', name: 'mailer', detail: 'manifest unknown', answers: true, since: ago(30) }, { kind: 'node', id: 'n2', project_id: '', name: NODES[1].name, detail: '', answers: false, since: ago(95) }],
    deployments: [{ id: 'd1', workload_id: 'a2', project_id: 'p1', name: 'mailer', place: 'Shop / Production', status: 'failed', at: ago(30) }],
  },
  tasks: { tasks: [] },
  'projects/p1': {
    ...PROJECTS[0], environments: ENVIRONMENTS,
    resources: [
      resource('app', 'a1', 'web', { source: 'https://github.com/acme/web.git', from_git: true, domain: 'shop.example.com' }), resource('app', 'a2', 'mailer', { source: 'ghcr.io/acme/mailer:2', status: 'failed' }),
      resource('database', 'd1', 'orders', { source: 'postgres', status: 'ready' }), resource('compose', 's1', 'todo', { source: 'https://github.com/acme/todo.git', changed_at: null }), resource('job', 'j1', 'nightly-report', { source: 'web', status: 'failed', changed_at: ago(420) }),
    ],
  },
  'projects/p1/connections': { connections: [{ app_id: 'a1', database_id: 'd1' }] },
  'apps/a1/deployments': { deployments: [deployment(3, 'failed'), deployment(2, 'running', { live: true }), deployment(1, 'running')] },
  'assistants/examples': { apps: [{ name: 'web', status: 'running', replicas: 2, scale: true, sleep: false, previous: true }, { name: 'mailer', status: 'failed', replicas: 1, scale: true, sleep: false, previous: false }, { name: 'docs', status: 'running', replicas: 1, scale: true, sleep: true, previous: false }] },
  'apps/a1/usage': usage(236, 256),
  'apps/a2/usage': { now: null, points: [], cpu_peak: null, memory_peak: null, old_node: null, room: null },
  'databases/d1/usage': usage(310, 0),
  'compose/s1/usage': { ...usage(432, 0), services: [{ name: 'web', cpu: 9, memory: 372 * MB, memory_limit: 0 }, { name: 'cache', cpu: 1, memory: 60 * MB, memory_limit: 64 * MB }] },
  domains: { domains: [DOMAIN, { ...DOMAIN, id: 'dom2', hostname: 'a-long-name-for-a-domain.staging.example.com', dns: 'missing', found: [], certificate: '' }] },
  'domains/dom1': DOMAIN,
  'domain-proof': { enabled: false },
  'nodes/n1/resources': { resources: [{ kind: 'app', id: 'a1', project_id: 'p1', name: 'web', status: 'running', replicas: 2, memory_mb: 256, stays: true }] },
  people: {
    me: 'u1', people: [{ id: 'u1', name: 'Ana', email: 'ana@example.com', role: 'owner', sso: false, two_step: true, created_at: ago(9000) }, { id: 'u2', name: 'Luis', email: 'luis.with.a.long.name@example.com', role: 'member', sso: true, two_step: false, created_at: ago(5000) }],
    invitations: [{ id: 'i1', email: 'eva@example.com', role: 'member', expires_at: ago(-4000), expired: false }],
  },
  metrics: {
    period: 'hour', step: 60,
    nodes: [
      { id: 'n1', name: 'fra-1', status: 'online', cpu: 23, memory_total_mb: 4096, memory_free_mb: 1536, disk_free_mb: 20480, last_seen: seconds(0), points: points.filter((_, i) => i < 25 || i > 31), cpu_peak: { at: seconds(-30), value: 84 }, memory_peak: { at: seconds(-1), value: 2540 } },
      { id: 'n2', name: NODES[1].name, status: 'offline', cpu: 0, memory_total_mb: 2048, memory_free_mb: 900, disk_free_mb: 1000, last_seen: seconds(-42), points: points.slice(0, 8), cpu_peak: { at: seconds(-46), value: 32 }, memory_peak: { at: seconds(-43), value: 70 } },
    ],
    apps: [
      { id: 'a1', name: 'web', project_id: 'p1', project: 'Shop', environment: 'Production', cpu: 31, memory: 239 * MB, memory_limit: 256 * MB },
      { id: 'a2', name: 'mailer', project_id: 'p1', project: 'Shop', environment: 'Production', cpu: 0.4, memory: 88 * MB, memory_limit: 256 * MB },
      { kind: 'database', id: 'd1', name: 'orders', project_id: 'p1', project: 'Shop', environment: 'Production', cpu: 2, memory: 310 * MB, memory_limit: 0 },
      { kind: 'compose', id: 's1', name: 'todo', project_id: 'p1', project: 'Shop', environment: 'Production', cpu: 10, memory: 436 * MB, memory_limit: 0, services: 3, low: true },
    ].toSorted((a, b) => b.memory - a.memory),
    failures: [{ id: 1, kind: 'deploy.failed', resource_type: 'workload', resource_id: 'a2', project_id: 'p1', name: 'mailer', at: ago(30) }],
  },
  'ops/backups': { backups: [
    { ID: 'b1', Filename: 'norix-one.sql', SizeBytes: 2048, Status: 'completed', Message: '', CreatedBy: 'ana@example.com', CreatedAt: ago(1000) },
    { ID: 'b2', Filename: 'norix-two.sql', SizeBytes: 0, Status: 'failed', Message: 'pg_dump failed: no space left on device', CreatedBy: 'ana@example.com', CreatedAt: ago(2000) },
  ] },
  'ops/destination': { source: '', service: '', endpoint: '', bucket: '', access_key_id: '', problem: '' },
  'git/connections': { connections: [
    { id: 'g1', provider: 'github', address: 'https://github.com', account: 'acme', ready: true, choose_url: 'https://github.com/apps/norix-ab12/installations/new' },
    { id: 'g2', provider: 'gitea', address: 'https://git.example.com', account: 'ana', ready: true, choose_url: '' },
  ] },
  'git/connections/g1/repositories': { total: 3, repositories: [
    { id: 1, name: 'acme/web', private: true, default_branch: 'main', clone_url: 'https://github.com/acme/web.git' }, { id: 2, name: 'acme/docs', private: false, default_branch: 'main', clone_url: 'https://github.com/acme/docs.git' },
    { id: 3, name: 'acme/a-repository-with-a-very-long-name-that-has-to-fit', private: true, default_branch: 'trunk', clone_url: 'https://github.com/acme/a-repository-with-a-very-long-name-that-has-to-fit.git' },
  ] },
  'git/connections/g2/repositories': { total: 1, repositories: [{ id: 9, name: 'ana/tools', private: false, default_branch: 'main', clone_url: 'https://git.example.com/ana/tools.git' }] },
  'git/connections/g1/branches': { branches: ['main', 'dev'] },
  'apps/a1/git': { link: null },
  'webhooks/workloads/a1': { webhooks: [] },
  status: { status: 'ok', version: '1.0.0', public_url: 'https://panel.example.com' },
}
const volumeOp = (id: string, minutes: number, more = {}) => ({ id, kind: 'backup', volumeName: 'files', status: 'done', sizeBytes: '7340032', sha256: '9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08', scheduled: true, nodeName: 'fra-1', createdAt: ago(minutes), finishedAt: ago(minutes - 1), ...more })
const drainNode = (nodeName: string, sent: number, more = {}) => ({ nodeId: nodeName, nodeName, sent: String(sent), ...more })
const DRAINS = [
  { id: 'dr1', name: 'grafana', kind: 'otlp', target: 'https://otlp.example.com', logs: true, metrics: true, enabled: true, nodes: [drainNode('fra-1', 1204331), drainNode(NODES[1].name, 840020)] },
  { id: 'dr2', name: 'siem', projectId: 'p1', workloadId: 'a1', kind: 'syslog', target: 'logs.example.com:6514', logs: true, enabled: true, nodes: [drainNode('fra-1', 52000), drainNode(NODES[1].name, 31000, { dropped: '140', waitingBytes: String(12 * 1048576), lastError: 'the destination does not answer' })] },
]
const audit = (id: number, minutes: number, actorName: string, action: string, resourceName = '') => ({ id: String(id), at: String(seconds(-minutes)), actorName, actorEmail: actorName ? `${actorName.toLowerCase()}@example.com` : '', action, resourceName })
const sandbox = (id: string, name: string, minutes: number, more = {}) => ({
  id, name, projectId: 'p1', template: 'python', status: 'ready', state: 'SANDBOX_STATE_RUNNING', memoryMb: 512, cpu: 1, diskMb: 5120, egressMode: 'restricted', tier: 'gvisor', nodeId: 'n1', nodeName: 'fra-1', expiresAt: String(seconds(minutes)), ...more,
})
const SANDBOXES = [
  sandbox('sb1', 'try-script', 41, { egressAllow: ['pypi.org:443', 'files.pythonhosted.org:443'], secretNames: ['API_KEY'], ports: [{ port: 8000, access: 'token', url: 'https://8000-sb1.sandbox.example.com' }] }),
  sandbox('sb2', 'helper', 1300, { template: 'agent:aider', agent: 'aider', memoryMb: 1024 }),
  sandbox('sb3', 'report', 25, { template: 'go', tier: 'container', nodeName: NODES[1].name, state: 'SANDBOX_STATE_STOPPED' }),
  sandbox('sb4', 'old', 120, { state: 'SANDBOX_STATE_FAILED', stateMessage: 'it wrote more than its disk' }),
]
const template = (id: string, name: string, version: number, state: string, minutes: number, more = {}) => ({
  id, projectId: 'p1', name, version, state, base: 'python', steps: ['pip install pandas', 'mkdir /root/work'], tier: 'microvm', cpu: 1, memoryMb: 512, diskMb: 5120, nodeName: 'fra-1', createdAt: String(seconds(-minutes)), ...more,
})
const TEMPLATES = [
  template('t3', 'tools', 2, 'building', 1), template('t2', 'tools', 1, 'ready', 5000),
  template('t5', 'web', 2, 'failed', 30, { base: 'image:node:24-slim', steps: ['npm install -g serve', 'serve --version --wrong'], message: 'the command 2 ended with the code 1' }), template('t4', 'web', 1, 'ready', 9000),
]
const LOGS: Record<string, string> = {
  t3: '$ pip install pandas\nCollecting pandas\n', t5: '$ npm install -g serve\nadded 84 packages in 6s\n$ serve --version --wrong\nerror: unknown option --wrong\n', t2: '$ pip install pandas\nSuccessfully installed pandas\n$ mkdir /root/work\n',
}
const tokens = (input: number, cached: number, output: number, more = {}) => ({ requests: '12', input: String(input), cached: String(cached), output: String(output), ...more })
const budget = (id: string, scope: string, period: string, limit: number, used: number, more = {}) => ({ id, scope, period, unit: 'tokens', limit, used, resetsAt: String(seconds(600)), ...more })
/** One that works, one with little left, one without a budget left and one whose key was refused. */
export const MODELS = [
  { id: 'm1', name: 'Anthropic', provider: 'anthropic', address: 'https://api.anthropic.com/v1', state: 'works', sandboxes: 2, month: tokens(1_240_000, 8_100_000, 312_000, { usd: 14.2, unknownRequests: '2', unknownTokens: '9000' }), nearestBudgetId: 'b2',
    budgets: [budget('b1', 'organization', 'day', 2_000_000, 640_000), budget('b2', 'sandbox', 'day', 500_000, 310_000), budget('b3', 'project', 'month', 50, 14.2, { projectId: 'p1', unit: 'usd' })],
    prices: [{ model: 'large-model', input: 3, cached: 0.3, output: 15 }] },
  { id: 'm2', name: 'office', provider: 'compatible', address: 'http://192.168.1.20:11434/v1', state: 'low', sandboxes: 1, requestsPerMinute: 60, month: tokens(900_000, 0, 840_000), nearestBudgetId: 'b4', budgets: [budget('b4', 'organization', 'day', 2_000_000, 1_740_000)] },
  { id: 'm3', name: 'OpenAI', provider: 'openai', address: 'https://api.openai.com/v1', state: 'used_up', month: tokens(1_900_000, 50_000, 100_000), nearestBudgetId: 'b5', budgets: [budget('b5', 'organization', 'day', 2_000_000, 2_050_000)] },
  { id: 'm4', name: 'old', provider: 'openai', address: 'https://api.openai.com/v1', state: 'key_refused' },
]
const MODEL_USAGE: Record<string, object[]> = {
  day: [3, 2, 1, 0].map((days) => ({ day: new Date(NOW.getTime() - days * 86_400_000).toISOString().slice(0, 10), tokens: tokens(200_000 + days * 40_000, 900_000 - days * 200_000, 60_000, { usd: 1.77, unknownRequests: days ? '0' : '2' }) })),
  sandbox: [{ sandboxId: 'sb2', sandboxName: 'helper', projectId: 'p1', tokens: tokens(900_000, 7_000_000, 250_000, { usd: 8.5, unknownRequests: '2' }) }, { sandboxId: 'gone', sandboxName: 'last-week', projectId: 'p9', tokens: tokens(340_000, 1_100_000, 62_000, { usd: 2.28 }) }],
  project: [{ projectId: 'p1', tokens: tokens(1_240_000, 8_100_000, 312_000, { usd: 14.2 }) }],
  model: [{ model: 'large-model', tokens: tokens(1_240_000, 8_100_000, 312_000, { usd: 14.2 }) }],
}
const snapshot = (id: string, name: string, more = {}) => ({ id, projectId: 'p1', name, sandboxId: 'sb1', nodeName: 'fra-1', nodeNames: ['fra-1'], state: 'ready', tier: 'microvm', cpu: 1, memoryMb: 1024, diskMb: 5120, sizeBytes: String(1200 * 1048576), expiresAt: String(seconds(29 * 1440)), ...more })
const volume = (id: string, name: string, more = {}) => ({ id, projectId: 'p1', name, nodeName: 'fra-1', tier: 'container', sizeMb: 1024, state: 'ready', ...more })
const RPC: Record<string, unknown> = {
  'MetricsService/ListLogDrains': { drains: DRAINS },
  'AuditService/ListAuditEvents': { more: true, events: [audit(9, 2, 'Ana', 'workload.deployed', 'web'), audit(8, 40, 'Luis', 'application_variable.upsert', 'mailer'), audit(7, 95, '', 'edge.active'), audit(6, 300, 'Ana', 'user.invited', 'eva@example.com'), audit(5, 400, 'Ana', 'something.new', 'orders')] },
  'AuditService/ListAuditSinks': { sinks: [
    { id: 'si1', name: 'siem', kind: 'webhook', target: 'https://siem.example.com', enabled: true, sent: '4100', lastSentAt: String(seconds(0)) },
    { id: 'si2', name: 'archive', kind: 's3', target: 'https://s3.example.com/my-audit', enabled: true, waiting: '340', lastError: 'the bucket "my-audit" does not exist there' },
  ] },
  'AuthService/GetBootstrapStatus': { configured: true },
  'AuthService/ListPersonalAccessTokens': { tokens: [{ id: 'k1', name: 'laptop', tokenPrefix: 'norix_pat_ab12', scopes: ['read'], createdAt: ago(5000), expiresAt: ago(-90_000), lastUsedAt: ago(60) }, { id: 'k2', name: 'Claude Code', tokenPrefix: 'norix_pat_cd34', scopes: ['read', 'assistant'], createdAt: ago(5000), lastUsedAt: ago(60) }] },
  'ProjectService/ListProjects': { projects: PROJECTS },
  'ProjectService/ListEnvironments': { environments: ENVIRONMENTS },
  'ProjectService/ListAppTemplates': { templates: [{ id: 'umami', name: 'Umami', category: 'Analytics', image: 'umami:2', containerPort: 3000 }, { id: 'gitea', name: 'Gitea', category: 'Code', image: 'gitea:1', containerPort: 3000 }] },
  'ProjectService/ListNotificationChannels': { emailReady: true, channels: [{ id: 'c1', name: 'Guard', kind: 'slack', targetHint: 'https://hooks.slack.com/…', events: ['deploy.failed', 'node.down'], enabled: true }] },
  'JobService/ListJobs': { jobs: [JOB] },
  'JobService/GetJob': { job: JOB },
  'JobService/ListJobRuns': { runs: RUNS },
  'JobService/GetJobRun': { run: RUNS[0], log: 'Reading orders\nerror: no connection to the mail server\n' },
  'JobService/GetJobTimes': { times: ['2026-12-21T02:00:00Z', '2026-12-22T02:00:00Z', '2026-12-23T02:00:00Z'] },
  'WorkloadService/ListWorkloads': { workloads: [APP, MAILER] },
  'WorkloadService/ListWorkloadVolumeBackups': {
    operations: [volumeOp('v4', 420, { status: 'failed', error: 'no space left on device', sizeBytes: '0', sha256: '' }), volumeOp('v3', 1000, { scheduled: false, remote: true }), volumeOp('v2', 1860)],
    plans: [{ volumeName: 'files', schedule: '0 3 * * *', keep: 7, nextAt: '2026-12-21T03:00:00Z' }],
  },
  'WorkloadService/ListDomains': { routes: [{ id: 'dom1', workloadId: 'a1', hostname: 'shop.example.com', status: 'active', httpsUrl: 'https://shop.example.com' }] },
  'WorkloadService/GetWorkloadLogs': { lines: ['GET / 200', 'POST /cart 500'] },
  'WorkloadService/GetComposeStack': { stack: STACK, logs: [{ service: 'web', line: 'ready', createdAt: ago(5) }] },
  'WorkloadService/ListComposeStacks': { stacks: [STACK] },
  'AgentService/ListNodes': { nodes: NODES },
  'AgentService/CleanNodeImages': { cleanup: CLEANUP },
  'AgentService/ListNodeImageCleanups': { cleanups: [{ id: 'c1', nodeId: 'n1', status: 'done', freedBytes: '4400000000', createdAt: ago(20000), finishedAt: ago(20000) }] },
  'AgentService/CreateJoinToken': { token: 'a-key-of-example', expiresAt: ago(-60) },
  'AgentService/ListEgressPolicies': { policies: [{ workloadId: 'a1', mode: 'allowlist', allowlist: ['203.0.113.10'], state: 'active' }, { workloadId: 'a2', mode: 'deny', state: 'failed', message: 'fra-1: nft is not installed on this node' }] },
  'AgentService/GetNetworkStatus': { applyEnabled: true, nodes: NODES.map((node, i) => ({ nodeId: node.id, name: node.name, status: node.status, wgAddress: `10.88.0.${i + 1}/32`, networkStatus: i ? 'degraded' : 'ready', lastError: i ? 'wg-quick: no route' : '' })) },
  'DatabaseService/ListManagedDatabases': { databases: [DATABASE] },
  'DatabaseService/GetManagedDatabase': {
    database: DATABASE, operations: [],
    replicas: [{ id: 're1', nodeId: 'n2', nodeName: NODES[1].name, status: 'ready', connected: false, safeUntil: String(seconds(-95)), volumeName: 'norix-mdb-d1-data-x1' }],
  },
'SandboxService/ListSandboxes': { available: true, sandboxes: SANDBOXES },
  'SandboxService/GetSandbox': { sandbox: SANDBOXES[0], portsAvailable: true },
  'SandboxService/ListSandboxTemplates': { templates: TEMPLATES },
  'SandboxService/GetSandboxTemplate': ({ id }: { id: string }) => ({ template: { ...TEMPLATES.find((item) => item.id === id), log: LOGS[id] } }),
  'SandboxService/ListSandboxPools': { pools: [{ projectId: 'p1', template: 'web', size: 2, ready: 1, memoryMb: 512 }] },
  'SandboxService/ListSandboxSnapshots': { snapshots: [
    snapshot('c1', 'ready', { memory: true, outside: true }), snapshot('c2', 'before-the-change-of-the-database', { tier: 'gvisor', expiresAt: String(seconds(300)) }),
    snapshot('c3', 'another', { state: 'creating', nodeNames: [] }), snapshot('c4', 'broken', { state: 'failed', nodeNames: [], message: 'the node of the sandbox does not answer' }),
  ] },
  'SandboxService/ListSandboxVolumes': { volumes: [volume('v1', 'data', { usedBy: 'try-script' }), volume('v2', 'old'), volume('v3', 'models', { tier: 'microvm', sizeMb: 20480 })] },
  'SandboxService/ListSandboxPolicies': {},
  'SandboxService/ListSandboxModels': { models: MODELS },
  'SandboxService/ListSandboxModelUsage': ({ by }: { by?: string }) => ({ usage: MODEL_USAGE[by || 'day'] }),
  'SandboxService/ListSandboxApprovals': { approvals: [
    { id: 'ap1', projectId: 'p1', email: 'luis@example.com', wants: 'python, require-gvisor, internet open', state: 'pending', createdAt: String(seconds(-5)) },
    { id: 'ap2', projectId: 'p2', email: 'eva@example.com', wants: 'tools@2, best-available, internet restricted a-long-name-of-a-server.example.com:443 pypi.org:443', state: 'approved', createdAt: String(seconds(-90)) },
  ] },
  'SandboxService/GetSandboxLimits': { limits: { mode: 'watch', connections: 1000, destinations: 300 } },
  'SandboxService/ListSandboxUsage': ({ by }: { by?: string }) => ({ usage: (by === 'day' ? [{ day: '2026-12-18' }, { day: '2026-12-19' }] : by === 'sandbox' ? [{ sandboxId: 'sb1', sandboxName: 'try-script', projectId: 'p1' }, { sandboxId: 'sb9', sandboxName: '=a-name-that-is-a-formula()', projectId: 'p2' }] : [{ projectId: 'p1' }, { projectId: 'gone' }])
    .map((item, i) => ({ ...item, runningSeconds: 44_640 / (i * 20 + 1), cpuSeconds: 7320 / (i * 9 + 1), memoryGbHours: 6.2 / (i + 1), sentBytes: '48200000', receivedBytes: '2100000000' })) }),
  'SandboxService/GetSandboxMetrics': { metrics: { cpuPercent: 38.2, memoryBytes: String(312 * 1048576), diskBytes: String(1900 * 1048576), sentBytes: '48200', receivedBytes: String(21 * 1048576) } },
  'SandboxService/ListSandboxEvents': { days: 30, events: [
    { id: '5', kind: 'command', detail: 'python: exit 0', createdAt: String(seconds(-2)) }, { id: '4', kind: 'command', detail: 'pytest: exit 1', createdAt: String(seconds(-6)) },
    { id: '3', kind: 'signal', detail: 'scan: it tried 400 different destinations in a minute', createdAt: String(seconds(-9)) }, { id: '2', kind: 'running', createdAt: String(seconds(-18)) }, { id: '1', kind: 'creating', createdAt: String(seconds(-19)) },
  ] },
  'SandboxService/ListSandboxDestinations': { destinations: [
    { to: 'pypi.org', port: 443, allowed: true, attempts: '12', sentBytes: '48200', lastAt: String(seconds(-5)) }, { to: 'a-tracker-with-a-very-long-name.telemetry.example.com', port: 443, attempts: '1', lastAt: String(seconds(-7)) },
  ] },
  'SandboxService/GetSandboxPlace': { nodeName: 'fra-1', tier: 'gvisor' },
  'SandboxService/ListSandboxAgents': { agents: [
    { id: 'aider', name: 'Aider', version: '0.86.2', license: 'Apache-2.0', about: { en: 'Edits the files of a Git repository with you, and commits each change.', es: 'Edita contigo los archivos de un repositorio de Git y guarda cada cambio.' }, providers: [{ name: 'OpenAI', secret: 'OPENAI_API_KEY' }, { name: 'Anthropic', secret: 'ANTHROPIC_API_KEY' }] },
    { id: 'freehand', name: 'FreeHand', version: '0.2.1', license: 'MIT', about: { en: 'One tool only, the terminal. In alpha.', es: 'Una sola herramienta, la terminal. En fase alfa.' }, providers: [{ name: 'Anthropic', secret: 'ANTHROPIC_API_KEY' }] },
  ] },
  'SandboxService/ListSandboxFiles': { files: [{ path: '/root/data', directory: true, modifiedAt: String(seconds(-4)) }, { path: '/root/main.py', sizeBytes: '1830', modifiedAt: String(seconds(-9)) }, { path: '/root/a-file-with-a-very-long-name-that-has-to-fit-in-a-phone.csv', sizeBytes: '73400320', modifiedAt: String(seconds(-90)) }] },
  'PreviewService/ListPreviews': { configured: true, previews: [{ id: 'pr1', projectId: 'p1', repo: 'acme/shop', prNumber: 128, status: 'ready', previewUrl: 'https://pr-128.preview.example.com', appId: 'a1', createdAt: String(seconds(-100)), expiresAt: String(seconds(600)) }] },
  'WasmService/ListWasmFunctions': { functions: [{ id: 'f1', projectId: 'p1', name: 'hash', imageRef: 'ghcr.io/acme/hash:v1', status: 'ready' }] },
  'TeamService/ListSecretStores': { stores: [
    { id: 'ss1', name: 'vault', kind: 'vault', target: 'https://vault.example.com:8200', apps: [{ id: 'a1', name: 'web', projectId: 'p1', secrets: ['kv/web#DB_PASSWORD', 'kv/web#API_KEY'] }, { id: 'a2', name: 'mailer', projectId: 'p1', secrets: ['kv/mail#PASSWORD'] }] },
    { id: 'ss2', name: 'aws-prod', kind: 'aws', target: 'aws eu-west-1', projectId: 'p2' },
  ] },
  'WorkloadService/GetWorkloadIdentity': { identity: { issuer: 'https://panel.example.com/oidc/7c1e0b6e-3f5a-4a58-9d0e-52f0c1b7a001', subject: 'org/7c1e0b6e-3f5a-4a58-9d0e-52f0c1b7a001/project/p1/environment/production/app/a1' } },
  'TeamService/CheckSecretStore': {},
  'TeamService/ListTeams': { teams: [TEAM] },
  'TeamService/ListTeamMembers': { members: [{ userId: 'u1', name: 'Ana', email: 'ana@example.com', role: 'owner' }] },
  'TeamService/GetTeamUsage': { usage: { teamId: 't1', cpuUsed: 2, memoryMbUsed: '512', workloadsUsed: 2, replicasUsed: 3 }, quota: { teamId: 't1', maxWorkloads: 10 } },
}

/** Every page of the panel with something in it. */
export const PAGES = {
  home: '/', projects: '/projects', project: '/projects/p1', 'project-variables': '/projects/p1/shared', 'project-danger': '/projects/p1/danger',
  'new-resource': '/projects/p1/new', 'new-git': '/projects/p1/new/git', 'new-database': '/projects/p1/new/postgres', 'new-compose': '/projects/p1/new/compose', 'new-job': '/projects/p1/new/job', services: '/app-templates',
  app: '/projects/p1/workloads/a1', 'app-deployments': '/projects/p1/workloads/a1/deployments', 'app-logs': '/projects/p1/workloads/a1/logs', 'app-variables': '/projects/p1/workloads/a1/environment-variables',
  'app-domains': '/projects/p1/workloads/a1/domains', 'app-volumes': '/projects/p1/workloads/a1/volumes', 'app-backups': '/projects/p1/workloads/a1/backups', 'app-settings': '/projects/p1/workloads/a1/configuration', compose: '/projects/p1/compose/s1',
  job: '/projects/p1/jobs/j1', 'job-runs': '/projects/p1/jobs/j1/runs', 'job-variables': '/projects/p1/jobs/j1/variables', 'job-settings': '/projects/p1/jobs/j1/settings',
  'project-map': '/projects/p1?view=map', databases: '/databases', database: '/databases/d1', 'database-backups': '/databases/d1/backups', 'database-replica': '/databases/d1/replica', 'database-settings': '/databases/d1/settings',
  domains: '/domains', domain: '/domains/dom1', 'new-domain': '/domains/new', nodes: '/nodes', node: '/nodes/n1', 'node-clean': '/nodes/n1/clean', 'node-settings': '/nodes/n1/settings', 'new-node': '/nodes/new',
  network: '/network', metrics: '/observability', drains: '/observability/outside', drain: '/observability/outside/dr2', audit: '/audit', 'audit-outside': '/audit/outside', backups: '/ops', repositories: '/repositories', notifications: '/settings/notifications', people: '/access', account: '/access/account', organization: '/access/organization', 'outside-secrets': '/access/secrets', 'outside-secret': '/access/secrets/vault', 'identity-keys': '/access/identity', team: '/teams/t1',
  sandboxes: '/sandboxes', 'sandboxes-saved': '/sandboxes/saved', 'sandbox-template': '/sandboxes/templates/p1/web', 'sandboxes-models': '/sandboxes/models', 'sandbox-model': '/sandboxes/models/m1', 'sandboxes-usage': '/sandboxes/usage', 'sandboxes-rules': '/sandboxes/rules', sandbox: '/sandboxes/sb1', 'sandbox-files': '/sandboxes/sb1/files', 'sandbox-internet': '/sandboxes/sb1/internet', 'sandbox-ports': '/sandboxes/sb1/ports', 'sandbox-activity': '/sandboxes/sb1/activity', 'sandbox-summary': '/sandboxes/sb1/summary', previews: '/previews', functions: '/wasm', assistants: '/assistants',
}

/** Opens the panel with that data. It needs no control plane. `missing` has the calls without an answer here. */
export async function openSample(page: Page, { theme = 'light', locale = 'en' } = {}) {
  const missing = new Set<string>()
  await page.clock.setFixedTime(NOW)
  await page.route(/\/(api|auth|v1\.\w+)\/|\/status$/, (route) => {
    const path = new URL(route.request().url()).pathname
    const rpc = /\/v1\.(\w+\/\w+)$/.exec(path)?.[1]
    const json = rpc ? RPC[rpc] : REST[path.replace(/^\/(api\/)?/, '')]
    if (json === undefined) missing.add(rpc ?? path)
    return route.fulfill({ json: (typeof json === 'function' ? json(route.request().postDataJSON()) : json) ?? {} })
  })
  // The terminal of a sandbox, with something in it.
  await page.routeWebSocket(/\/api\/sandboxes\/[^/]+\/terminal$/, (socket) => {
    socket.onMessage((message) => {
      if (typeof message !== 'string' || !message.includes('session')) return
      socket.send(JSON.stringify({ session: 'panel', at: 0 }))
      socket.send(Buffer.from('~ # python main.py\r\n42\r\n~ # '))
    })
  })
  await page.addInitScript(([wantedTheme, wantedLocale]) => {
    localStorage.setItem('norix_session_token', 'sample')
    localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role: 1 }))
    localStorage.setItem('norix-theme', wantedTheme)
    localStorage.setItem('norix-locale', wantedLocale)
  }, [theme, locale])
  return missing
}

/** The pages with the image, for who has not signed in yet or has just done it. */
export const DOORS = { 'sign-in': '/login', 'first-account': '/login?new', welcome: '/welcome' }

export async function openDoor(page: Page, name: keyof typeof DOORS, look: { theme?: string; locale?: string } = {}) {
  await openSample(page, look)
  await page.route('**/GetBootstrapStatus', (route) => route.fulfill({ json: { configured: name !== 'first-account' } }))
  await page.route('**/auth/*/providers', (route) => route.fulfill({ json: route.request().url().includes('oidc') ? [{ id: 'p1', name: 'Company' }] : [] }))
  if (name !== 'welcome') await page.addInitScript(() => localStorage.removeItem('norix_session_token'))
  if (name !== 'welcome') await page.addInitScript(() => localStorage.removeItem('norix_session_user'))
  await page.goto(DOORS[name])
}
