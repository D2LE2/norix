import { createClient, type Interceptor } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'
import { AgentService } from '../gen/v1/agent_pb'
import { AuditService } from '../gen/v1/audit_pb'
import { AuthService } from '../gen/v1/auth_pb'
import { DatabaseService } from '../gen/v1/database_pb'
import { MetricsService } from '../gen/v1/metrics_pb'
import { PreviewService } from '../gen/v1/preview_pb'
import { SandboxService } from '../gen/v1/sandbox_pb'
import { WasmService } from '../gen/v1/wasm_pb'
import { TeamService } from '../gen/v1/team_pb'
import { ProjectService, WorkloadService } from '../gen/v1/workload_pb'
import { sessionStore } from '../features/auth/services/session'
import { loadingBus } from '../shared/lib/loading'
import { changes } from '../shared/lib/changes'

const authInterceptor: Interceptor = (next) => async (request) => {
  const token = sessionStore.getToken()
  if (token && !request.header.has('Authorization')) {
    request.header.set('Authorization', `Bearer ${token}`)
  }
  return next(request)
}

const loadingInterceptor: Interceptor = (next) => async (request) => {
  if (request.stream) return next(request)
  const done = loadingBus.begin()
  try {
    return await next(request)
  } finally {
    done()
  }
}

const READS = /^(List|Get|Query|Reveal|Analyze|RenewSession|Login|Logout)/

const changesInterceptor: Interceptor = (next) => async (request) => {
  const response = await next(request)
  if (!request.stream && !READS.test(request.method.name)) changes.emit()
  return response
}

export const transport = createConnectTransport({
  baseUrl: import.meta.env.VITE_NORIX_API_URL ?? '/api',
  interceptors: [authInterceptor, loadingInterceptor, changesInterceptor],
})

export const authClient = createClient(AuthService, transport)
export const projectClient = createClient(ProjectService, transport)
export const workloadClient = createClient(WorkloadService, transport)
export const agentClient = createClient(AgentService, transport)
export const auditClient = createClient(AuditService, transport)
export const metricsClient = createClient(MetricsService, transport)
export const databaseClient = createClient(DatabaseService, transport)
export const sandboxClient = createClient(SandboxService, transport)
export const previewClient = createClient(PreviewService, transport)
export const wasmClient = createClient(WasmService, transport)
export const teamClient = createClient(TeamService, transport)
