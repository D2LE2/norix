import { lazy, Suspense } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import type { SessionUser } from '../features/auth/services/session'
import { ErrorBoundary } from '../shared/ui/ErrorBoundary'
import { DashboardShell } from '../features/dashboard/DashboardShell'

const OverviewPage = lazy(() => import('../features/dashboard/OverviewPage').then((m) => ({ default: m.OverviewPage })))
const ProjectsPage = lazy(() => import('../features/projects/components/ProjectsPage').then((m) => ({ default: m.ProjectsPage })))
const ProjectDetailPage = lazy(() => import('../features/projects/components/ProjectDetailPage').then((m) => ({ default: m.ProjectDetailPage })))
const ComposePage = lazy(() => import('../features/projects/components/ComposePage').then((m) => ({ default: m.ComposePage })))
const JobPage = lazy(() => import('../features/jobs/components/JobPage').then((m) => ({ default: m.JobPage })))
const ApplicationDetailPage = lazy(() => import('../features/projects/components/ApplicationDetailPage').then((m) => ({ default: m.ApplicationDetailPage })))
const NodesPage = lazy(() => import('../features/nodes/components/NodesPage').then((m) => ({ default: m.NodesPage })))
const ConnectNodePage = lazy(() => import('../features/nodes/components/ConnectNodePage').then((m) => ({ default: m.ConnectNodePage })))
const NodeDetailPage = lazy(() => import('../features/nodes/components/NodeDetailPage').then((m) => ({ default: m.NodeDetailPage })))
const DomainsPage = lazy(() => import('../features/domains/components/DomainsPage').then((m) => ({ default: m.DomainsPage })))
const NewDomainPage = lazy(() => import('../features/domains/components/NewDomainPage').then((m) => ({ default: m.NewDomainPage })))
const DomainDetailPage = lazy(() => import('../features/domains/components/DomainDetailPage').then((m) => ({ default: m.DomainDetailPage })))
const NetworkPage = lazy(() => import('../features/network/components/NetworkPage').then((m) => ({ default: m.NetworkPage })))
const OpsPage = lazy(() => import('../features/ops/components/OpsPage').then((m) => ({ default: m.OpsPage })))
const ObservabilityPage = lazy(() => import('../features/observability/components/ObservabilityPage').then((m) => ({ default: m.ObservabilityPage })))
const DrainsPage = lazy(() => import('../features/outside/components/DrainsPage').then((m) => ({ default: m.DrainsPage })))
const DrainPage = lazy(() => import('../features/outside/components/DrainPage').then((m) => ({ default: m.DrainPage })))
const AuditPage = lazy(() => import('../features/outside/components/AuditPage').then((m) => ({ default: m.AuditPage })))
const SinksPage = lazy(() => import('../features/outside/components/SinksPage').then((m) => ({ default: m.SinksPage })))
const DatabasesPage = lazy(() => import('../features/databases/components/DatabasesPage').then((m) => ({ default: m.DatabasesPage })))
const DatabaseDetailPage = lazy(() => import('../features/databases/components/DatabaseDetailPage').then((m) => ({ default: m.DatabaseDetailPage })))
const SandboxesPage = lazy(() => import('../features/sandboxes/components/SandboxesPage').then((m) => ({ default: m.SandboxesPage })))
const SavedPage = lazy(() => import('../features/sandboxes/components/SavedPage').then((m) => ({ default: m.SavedPage })))
const ModelsPage = lazy(() => import('../features/sandboxes/components/ModelsPage').then((m) => ({ default: m.ModelsPage })))
const ModelPage = lazy(() => import('../features/sandboxes/components/ModelPage').then((m) => ({ default: m.ModelPage })))
const UsagePage = lazy(() => import('../features/sandboxes/components/UsagePage').then((m) => ({ default: m.UsagePage })))
const RulesPage = lazy(() => import('../features/sandboxes/components/RulesPage').then((m) => ({ default: m.RulesPage })))
const TemplatePage = lazy(() => import('../features/sandboxes/components/TemplatePage').then((m) => ({ default: m.TemplatePage })))
const SandboxDetailPage = lazy(() => import('../features/sandboxes/components/SandboxDetailPage').then((m) => ({ default: m.SandboxDetailPage })))
const RepositoriesPage = lazy(() => import('../features/repositories/components/RepositoriesPage').then((m) => ({ default: m.RepositoriesPage })))
const PreviewsPage = lazy(() => import('../features/previews/components/PreviewsPage').then((m) => ({ default: m.PreviewsPage })))
const AssistantsPage = lazy(() => import('../features/assistants/components/AssistantsPage').then((m) => ({ default: m.AssistantsPage })))
const WasmPage = lazy(() => import('../features/wasm/components/WasmPage').then((m) => ({ default: m.WasmPage })))
const AccessPage = lazy(() => import('../features/teams/components/AccessPage').then((m) => ({ default: m.AccessPage })))
const TeamDetailPage = lazy(() => import('../features/teams/components/TeamDetailPage').then((m) => ({ default: m.TeamDetailPage })))
const WelcomePage = lazy(() => import('../features/auth/components/WelcomePage').then((m) => ({ default: m.WelcomePage })))
const NotificationsPage = lazy(() => import('../features/settings/components/NotificationsPage').then((m) => ({ default: m.NotificationsPage })))
const NewResourcePage = lazy(() => import('../features/resources/NewResourcePage').then((m) => ({ default: m.NewResourcePage })))
const ConfigureResourcePage = lazy(() => import('../features/resources/ConfigureResourcePage').then((m) => ({ default: m.ConfigureResourcePage })))

export function AuthenticatedRoutes({
  user,
  onSignOut,
}: {
  user: SessionUser
  onSignOut: () => void
}) {
  return (
    <Routes>
      <Route path="welcome" element={<ErrorBoundary><Suspense fallback={null}><WelcomePage /></Suspense></ErrorBoundary>} />
      <Route element={<DashboardShell user={user} onSignOut={onSignOut} />}>
        <Route index element={<Navigate to="/overview" replace />} />
        <Route path="overview" element={<OverviewPage />} />
        <Route path="projects" element={<ProjectsPage />} />
        <Route path="app-templates" element={<NewResourcePage key="services" show="services" />} />
        <Route path="new" element={<NewResourcePage key="new" />} />
        <Route path="projects/:projectId/new" element={<NewResourcePage key="project" />} />
        <Route path="projects/:projectId/new/:kind" element={<ConfigureResourcePage />} />
        <Route path="projects/:projectId/workloads/:workloadId/:section?" element={<ApplicationDetailPage />} />
        <Route path="projects/:projectId/jobs/:jobId/:section?" element={<JobPage />} />
        <Route path="projects/:projectId/compose/:stackId/:section?" element={<ComposePage />} />
        <Route path="projects/:projectId/:section?" element={<ProjectDetailPage />} />
        <Route path="nodes" element={<NodesPage />} />
        <Route path="nodes/new" element={<ConnectNodePage />} />
        <Route path="nodes/:nodeId/:section?" element={<NodeDetailPage />} />
        <Route path="domains" element={<DomainsPage />} />
        <Route path="domains/new" element={<NewDomainPage />} />
        <Route path="domains/:domainId/:section?" element={<DomainDetailPage />} />
        <Route path="network" element={<NetworkPage />} />
        <Route path="observability" element={<ObservabilityPage />} />
        <Route path="observability/outside" element={<DrainsPage />} />
        <Route path="observability/outside/:drainId" element={<DrainPage />} />
        <Route path="audit" element={<AuditPage />} />
        <Route path="audit/outside" element={<SinksPage />} />
        <Route path="databases" element={<DatabasesPage />} />
        <Route path="databases/:databaseId/:section?" element={<DatabaseDetailPage />} />
        <Route path="sandboxes" element={<SandboxesPage />} />
        <Route path="sandboxes/saved" element={<SavedPage />} />
        <Route path="sandboxes/models" element={<ModelsPage />} />
        <Route path="sandboxes/models/:modelId" element={<ModelPage />} />
        <Route path="sandboxes/usage" element={<UsagePage />} />
        <Route path="sandboxes/rules" element={<RulesPage />} />
        <Route path="sandboxes/templates/:projectId/:name" element={<TemplatePage />} />
        <Route path="sandboxes/:sandboxId/:section?" element={<SandboxDetailPage />} />
        <Route path="repositories" element={<RepositoriesPage />} />
        <Route path="previews" element={<PreviewsPage />} />
        <Route path="previews/:previewId" element={<Navigate to="/previews" replace />} />
        <Route path="assistants" element={<AssistantsPage />} />
        <Route path="wasm" element={<WasmPage />} />
        <Route path="ops" element={<OpsPage />} />
        <Route path="teams" element={<Navigate to="/access" replace />} />
        <Route path="access/:section?/:item?" element={<AccessPage />} />
        <Route path="teams/:teamId" element={<TeamDetailPage />} />
        <Route path="settings" element={<Navigate to="/settings/notifications" replace />} />
        <Route path="settings/:section" element={<NotificationsPage />} />
        <Route path="*" element={<Navigate to="/overview" replace />} />
      </Route>
    </Routes>
  )
}
