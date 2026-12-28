import { opsFetch } from '../../ops/services/ops-api'

export type Provider = 'github' | 'gitlab' | 'gitea'

/** An account of GitHub, GitLab or Gitea (internal/db/git_connections.go). */
export type Connection = {
  id: string
  provider: Provider
  address: string
  account: string
  /** The person has chosen the repositories. */
  ready: boolean
  /** Where to choose them, only in GitHub. */
  choose_url: string
}

export type Repository = { id: number; name: string; private: boolean; default_branch: string; clone_url: string }

export type GitLink = {
  connection_id: string
  provider: Provider
  account: string
  repository_id: number
  repository: string
  on_push: boolean
  on_pull_request: boolean
}

export const PROVIDER_NAMES: Record<Provider, string> = { github: 'GitHub', gitlab: 'GitLab', gitea: 'Gitea' }

export const siteOf = (connection: Connection) => connection.address.replace(/^https?:\/\//, '')

export const listConnections = async () => (await opsFetch<{ connections: Connection[] | null }>('/git/connections')).connections ?? []

export const connectAccount = (provider: Provider, address: string, key: string) =>
  opsFetch<Connection>('/git/connections', { method: 'POST', body: JSON.stringify({ provider, address, key }) })

export const disconnectAccount = (id: string) => opsFetch<{ clean: boolean }>(`/git/connections/${id}`, { method: 'DELETE' })

export const listRepositories = (id: string) => opsFetch<{ repositories: Repository[]; total: number }>(`/git/connections/${id}/repositories`)

export const listBranches = async (id: string, repository: number) =>
  (await opsFetch<{ branches: string[] }>(`/git/connections/${id}/branches?repository=${repository}`)).branches

/** Goes to GitHub with the settings of an App for this panel. GitHub only takes them from a form. */
export async function goToGitHub(organization: string) {
  const { url, manifest } = await opsFetch<{ url: string; manifest: object }>('/git/github/start', { method: 'POST', body: JSON.stringify({ organization }) })
  const form = document.createElement('form')
  form.method = 'post'
  form.action = url
  const field = document.createElement('input')
  field.type = 'hidden'
  field.name = 'manifest'
  field.value = JSON.stringify(manifest)
  form.append(field)
  document.body.append(form)
  form.submit()
}

export const finishGitHub = (state: string, code: string) =>
  opsFetch<Connection>('/git/github/finish', { method: 'POST', body: JSON.stringify({ state, code }) })

export const getGitLink = async (app: string) => (await opsFetch<{ link: GitLink | null }>(`/apps/${app}/git`)).link

export const saveGitLink = async (app: string, link: Pick<GitLink, 'connection_id' | 'repository_id' | 'on_push' | 'on_pull_request'>) =>
  (await opsFetch<{ link: GitLink }>(`/apps/${app}/git`, { method: 'PUT', body: JSON.stringify(link) })).link
