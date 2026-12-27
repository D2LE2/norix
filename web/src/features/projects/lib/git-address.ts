const HTTPS = /^https?:\/\/(?:[^@/]*@)?([\w.-]+)\/(.+?)(?:\.git)?\/*$/i
const SSH = /^(?:ssh:\/\/)?[\w.-]+@([\w.-]+)(?::\d+\/|[:/])(.+?)(?:\.git)?\/*$/i

export const usesSsh = (url: string) => SSH.test(url.trim()) && !/^https?:/i.test(url.trim())

/** The same repository through SSH, the only way that uses a deploy key. '' when it cannot be known. */
export function toSsh(url: string) {
  if (usesSsh(url)) return url.trim()
  const [, host, path] = HTTPS.exec(url.trim()) ?? []
  return host ? `git@${host}:${path}.git` : ''
}

/** Where a person adds the key, for the two servers whose address is known. */
export function keyPage(url: string): { site: 'GitHub' | 'GitLab'; href: string } | null {
  const [, host = '', path] = (usesSsh(url) ? SSH : HTTPS).exec(url.trim()) ?? []
  if (host.toLowerCase() === 'github.com') return { site: 'GitHub', href: `https://github.com/${path}/settings/keys/new` }
  if (host.toLowerCase() === 'gitlab.com') return { site: 'GitLab', href: `https://gitlab.com/${path}/-/settings/repository` }
  return null
}
