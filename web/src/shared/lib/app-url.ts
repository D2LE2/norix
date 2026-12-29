/** The API answers 127.0.0.1 for an app on the server of the panel: the browser knows how to reach it. */
export function appUrl(endpoint: string | undefined, panelHost = window.location.hostname): string {
  return (endpoint ?? '').replace(/^http:\/\/127\.0\.0\.1(?=:|$)/, `http://${panelHost}`)
}
