/** What an app can reach on the internet, in words. The API says allow, deny or allowlist. */
export function modeLabel(mode: string) {
  return mode === 'deny' ? 'network.mode.deny' as const : mode === 'allowlist' ? 'network.mode.allowlist' as const : 'network.mode.allow' as const
}
