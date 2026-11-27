import { lazy } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import type { SessionUser } from '../features/auth/services/session'
import { DashboardShell } from '../features/dashboard/DashboardShell'

const OverviewPage = lazy(() => import('../features/dashboard/OverviewPage').then((m) => ({ default: m.OverviewPage })))
const ProjectsPage = lazy(() => import('../features/projects/components/ProjectsPage').then((m) => ({ default: m.ProjectsPage })))
const ProjectDetailPage = lazy(() => import('../features/projects/components/ProjectDetailPage').then((m) => ({ default: m.ProjectDetailPage })))
const ApplicationDetailPage = lazy(() => import('../features/projects/components/ApplicationDetailPage').then((m) => ({ default: m.ApplicationDetailPage })))
const NodesPage = lazy(() => import('../features/nodes/components/NodesPage').then((m) => ({ default: m.NodesPage })))
const NodeDetailPage = lazy(() => import('../features/nodes/components/NodeDetailPage').then((m) => ({ default: m.NodeDetailPage })))
const DomainsPage = lazy(() => import('../features/domains/components/DomainsPage').then((m) => ({ default: m.DomainsPage })))
const DomainDetailPage = lazy(() => import('../features/domains/components/DomainDetailPage').then((m) => ({ default: m.DomainDetailPage })))
const NetworkPage = lazy(() => import('../features/network/components/NetworkPage').then((m) => ({ default: m.NetworkPage })))
const NetworkPolicyDetailPage = lazy(() => import('../features/network/components/NetworkPolicyDetailPage').then((m) => ({ default: m.NetworkPolicyDetailPage })))
const NetworkNodeDetailPage = lazy(() => import('../features/network/components/NetworkNodeDetailPage').then((m) => ({ default: m.NetworkNodeDetailPage })))
const OpsPage = lazy(() => import('../features/ops/components/OpsPage').then((m) => ({ default: m.OpsPage })))
const BackupDetailPage = lazy(() => import('../features/ops/components/BackupDetailPage').then((m) => ({ default: m.BackupDetailPage })))
const ObservabilityPage = lazy(() => import('../features/observability/components/ObservabilityPage').then((m) => ({ default: m.ObservabilityPage })))
const DatabasesPage = lazy(() => import('../features/databases/components/DatabasesPage').then((m) => ({ default: m.DatabasesPage })))
const DatabaseDetailPage = lazy(() => import('../features/databases/components/DatabaseDetailPage').then((m) => ({ default: m.DatabaseDetailPage })))
const SandboxesPage = lazy(() => import('../features/sandboxes/components/SandboxesPage').then((m) => ({ default: m.SandboxesPage })))
const SandboxDetailPage = lazy(() => import('../features/sandboxes/components/SandboxDetailPage').then((m) => ({ default: m.SandboxDetailPage })))
const PreviewsPage = lazy(() => import('../features/previews/components/PreviewsPage').then((m) => ({ default: m.PreviewsPage })))
const PreviewDetailPage = lazy(() => import('../features/previews/components/PreviewDetailPage').then((m) => ({ default: m.PreviewDetailPage })))
const WasmPage = lazy(() => import('../features/wasm/components/WasmPage').then((m) => ({ default: m.WasmPage })))
const TeamsPage = lazy(() => import('../features/teams/components/TeamsPage').then((m) => ({ default: m.TeamsPage })))
const TeamDetailPage = lazy(() => import('../features/teams/components/TeamDetailPage').then((m) => ({ default: m.TeamDetailPage })))
const NotificationsSettingsPage = lazy(() => import('../features/settings/components/NotificationsSettingsPage').then((m) => ({ default: m.NotificationsSettingsPage })))
const AppTemplatesPage = lazy(() => import('../features/apptemplates/components/AppTemplatesPage').then((m) => ({ default: m.AppTemplatesPage })))
const NewResourcePage = lazy(() => import('../features/resources/NewResourcePage').then((m) => ({ default: m.NewResourcePage })))
const ProjectNewResourcePage = lazy(() => import('../features/resources/ProjectNewResourcePage').then((m) => ({ default: m.ProjectNewResourcePage })))
const CreateApplicationPage = lazy(() => import('../features/resources/CreateApplicationPage').then((m) => ({ default: m.CreateApplicationPage })))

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
        <Route path="new" element={<NewResourcePage />} />
        <Route path="projects/:projectId/new" element={<ProjectNewResourcePage />} />
        <Route path="projects/:projectId/new/application" element={<CreateApplicationPage />} />
        <Route path="projects/:projectId/workloads/:workloadId/:section?" element={<ApplicationDetailPage />} />
        <Route path="projects/:projectId/:section?" element={<ProjectDetailPage />} />
        <Route path="nodes" element={<NodesPage />} />
        <Route path="nodes/:nodeId/:section?" element={<NodeDetailPage />} />
        <Route path="domains" element={<DomainsPage />} />
        <Route path="domains/:domainId/:section?" element={<DomainDetailPage />} />
        <Route path="network" element={<NetworkPage />} />
        <Route path="network/policies/:policyId" element={<NetworkPolicyDetailPage />} />
        <Route path="network/nodes/:nodeId/:section?" element={<NetworkNodeDetailPage />} />
        <Route path="observability" element={<ObservabilityPage />} />
        <Route path="databases" element={<DatabasesPage />} />
        <Route path="databases/:databaseId/:section?" element={<DatabaseDetailPage />} />
        <Route path="sandboxes" element={<SandboxesPage />} />
        <Route path="sandboxes/:sandboxId" element={<SandboxDetailPage />} />
        <Route path="previews" element={<PreviewsPage />} />
        <Route path="previews/:previewId" element={<PreviewDetailPage />} />
        <Route path="wasm" element={<WasmPage />} />
        <Route path="ops" element={<OpsPage />} />
        <Route path="ops/backups/:backupId" element={<BackupDetailPage />} />
        <Route path="teams" element={<Navigate to="/access" replace />} />
        <Route path="access/:section?" element={<TeamsPage />} />
        <Route path="teams/:teamId" element={<TeamDetailPage />} />
        <Route path="settings" element={<Navigate to="/settings/notifications" replace />} />
        <Route path="settings/:section" element={<NotificationsSettingsPage />} />
        <Route path="*" element={<Navigate to="/overview" replace />} />
      </Route>
    </Routes>
  )
}
