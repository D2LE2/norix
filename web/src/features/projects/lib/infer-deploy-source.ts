import type { MessageKey } from '../../../shared/i18n'

export type InferredDeployMode = 'image' | 'git' | 'compose' | 'unknown'

const GIT_URL_RE = /^(https?|git|ssh):\/\//i
const GIT_SSH_RE = /^git@/i
const COMPOSE_HINT_RE =
  /docker-compose|compose\.ya?ml|docker\s+compose|\bcompose\s+file\b/i

/** Registry host prefix or common single-segment image refs (e.g. nginx:alpine). */
const IMAGE_REGISTRY_RE =
  /^(ghcr\.io|gcr\.io|quay\.io|mcr\.microsoft\.com|public\.ecr\.aws|registry\.k8s\.io|docker\.io|registry\.hub\.docker\.com)\//i
const IMAGE_NAME_TAG_RE = /^[\w][\w.-]*(?::[\w][\w.-]*)?$/
const IMAGE_REPO_TAG_RE = /^[\w][\w.-]*\/[\w./-]+(?::[\w][\w.-]*)?(?:@sha256:[a-f0-9]{64})?$/i

export function inferDeploySource(raw: string): InferredDeployMode {
  const s = raw.trim()
  if (!s) return 'unknown'

  if (COMPOSE_HINT_RE.test(s)) {
    return 'compose'
  }

  if (GIT_URL_RE.test(s) || GIT_SSH_RE.test(s) || /\.git\/?$/i.test(s)) {
    return 'git'
  }

  if (IMAGE_REGISTRY_RE.test(s) || IMAGE_REPO_TAG_RE.test(s)) {
    return 'image'
  }

  if (IMAGE_NAME_TAG_RE.test(s) && s.includes(':')) {
    return 'image'
  }

  return 'unknown'
}

export function guidanceKeyForMode(mode: InferredDeployMode): MessageKey {
  switch (mode) {
    case 'image':
      return 'projectDetail.newApp.guideImage'
    case 'git':
      return 'projectDetail.newApp.guideGit'
    case 'compose':
      return 'projectDetail.newApp.guideCompose'
    default:
      return 'projectDetail.newApp.guideDefault'
  }
}