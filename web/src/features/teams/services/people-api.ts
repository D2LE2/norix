import { opsFetch } from '../../ops/services/ops-api'

export type PersonRole = 'owner' | 'admin' | 'member'
export type GrantableRole = 'admin' | 'member'

export type Person = { id: string; name: string; email: string; role: PersonRole; sso: boolean; two_step: boolean; created_at: string }
export type Invitation = { id: string; email: string; role: GrantableRole; invited_by: string; expires_at: string; expired: boolean }
export type People = { me: string; people: Person[]; invitations: Invitation[] }

const post = (body: object) => ({ method: 'POST', body: JSON.stringify(body) })

export const getPeople = () => opsFetch<People>('/people')
export const removePerson = (id: string) => opsFetch(`/people/${id}`, { method: 'DELETE' })
export const changeRole = (id: string, role: GrantableRole) => opsFetch(`/people/${id}`, { method: 'PUT', body: JSON.stringify({ role }) })
export const cancelInvitation = (id: string) => opsFetch(`/people/invitations/${id}`, { method: 'DELETE' })

/** The link has the token after the #: a browser never sends that part to a server. */
export async function invite(email: string, role: GrantableRole) {
  const { token } = await opsFetch<{ token: string }>('/people/invitations', post({ email, role }))
  return `${window.location.origin}/invitation#${token}`
}

export const openInvitation = (token: string) => opsFetch<{ email: string; organization: string; role: GrantableRole }>('/invitations/open', post({ token }))
export const acceptInvitation = (token: string, name: string, password: string) => opsFetch('/invitations/accept', post({ token, name, password }))
