import { Navigate, Route, Routes } from 'react-router-dom'
import type { SessionUser } from '../features/auth/services/session'
import { DashboardShell } from '../features/dashboard/DashboardShell'
import { OverviewPage } from '../features/dashboard/OverviewPage'
import { ProjectsPage } from '../features/projects/components/ProjectsPage'
import { ProjectDetailPage } from '../features/projects/components/ProjectDetailPage'
import { ApplicationDetailPage } from '../features/projects/components/ApplicationDetailPage'
import { NodesPage } from '../features/nodes/components/NodesPage'
import { NodeDetailPage } from '../features/nodes/components/NodeDetailPage'
import { DomainsPage } from '../features/domains/components/DomainsPage'
import { DomainDetailPage } from '../features/domains/components/DomainDetailPage'
import { NetworkPage } from '../features/network/components/NetworkPage'
import { NetworkPolicyDetailPage } from '../features/network/components/NetworkPolicyDetailPage'
import { NetworkNodeDetailPage } from '../features/network/components/NetworkNodeDetailPage'
import { OpsPage } from '../features/ops/components/OpsPage'
import { BackupDetailPage } from '../features/ops/components/BackupDetailPage'
import { ObservabilityPage } from '../features/observability/components/ObservabilityPage'
import { DatabasesPage } from '../features/databases/components/DatabasesPage'
import { DatabaseDetailPage } from '../features/databases/components/DatabaseDetailPage'
import { SandboxesPage } from '../features/sandboxes/components/SandboxesPage'
import { SandboxDetailPage } from '../features/sandboxes/components/SandboxDetailPage'
import { PreviewsPage } from '../features/previews/components/PreviewsPage'
import { PreviewDetailPage } from '../features/previews/components/PreviewDetailPage'
import { WasmPage } from '../features/wasm/components/WasmPage'
import { TeamsPage } from '../features/teams/components/TeamsPage'
import { TeamDetailPage } from '../features/teams/components/TeamDetailPage'
import { NotificationsSettingsPage } from '../features/settings/components/NotificationsSettingsPage'
import { AppTemplatesPage } from '../features/apptemplates/components/AppTemplatesPage'

export function AuthenticatedRoutes({
  user,
  onSignOut,
}: {
  user: SessionUser
  onSignOut: () => void
}) {
  return (
    <Routes>
      <Route element={<DashboardShell user={user} onSignOut={onSignOut} />}>
        <Route index element={<Navigate to="/overview" replace />} />
        <Route path="overview" element={<OverviewPage user={user} />} />
        <Route path="projects" element={<ProjectsPage />} />
        <Route path="app-templates" element={<AppTemplatesPage />} />
        <Route path="projects/:projectId" element={<ProjectDetailPage />} />
        <Route path="projects/:projectId/workloads/:workloadId" element={<ApplicationDetailPage />} />
        <Route path="nodes" element={<NodesPage />} />
        <Route path="nodes/:nodeId" element={<NodeDetailPage />} />
        <Route path="domains" element={<DomainsPage />} />
        <Route path="domains/:domainId" element={<DomainDetailPage />} />
        <Route path="network" element={<NetworkPage />} />
        <Route path="network/policies/:policyId" element={<NetworkPolicyDetailPage />} />
        <Route path="network/nodes/:nodeId" element={<NetworkNodeDetailPage />} />
        <Route path="observability" element={<ObservabilityPage />} />
        <Route path="databases" element={<DatabasesPage />} />
        <Route path="databases/:databaseId" element={<DatabaseDetailPage />} />
        <Route path="sandboxes" element={<SandboxesPage />} />
        <Route path="sandboxes/:sandboxId" element={<SandboxDetailPage />} />
        <Route path="previews" element={<PreviewsPage />} />
        <Route path="previews/:previewId" element={<PreviewDetailPage />} />
        <Route path="wasm" element={<WasmPage />} />
        <Route path="ops" element={<OpsPage />} />
        <Route path="ops/backups/:backupId" element={<BackupDetailPage />} />
        <Route path="teams" element={<TeamsPage />} />
        <Route path="teams/:teamId" element={<TeamDetailPage />} />
        <Route path="settings/notifications" element={<NotificationsSettingsPage />} />
        <Route path="settings" element={<Navigate to="/settings/notifications" replace />} />
        <Route path="*" element={<Navigate to="/overview" replace />} />
      </Route>
    </Routes>
  )
}
