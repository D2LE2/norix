import type { MessageKey } from '../../../shared/i18n'

/** An app that an assistant finds by its name (ListAssistantExamples, in internal/db/assistants.go). */
export type ExampleApp = {
  name: string
  status: string
  replicas: number
  /** It can have more replicas. */
  scale: boolean
  /** It can stop without visits, and now it does not. */
  sleep: boolean
  /** It has a version to go back to. */
  previous: boolean
}

export type Request = { text: MessageKey; app?: string }

/** What to ask, with the names of the person's apps. A question that makes no sense now is not here. Each one has a tool in mcp_tools.go. */
export function requests(apps: ExampleApp[]): { look: Request[]; change: Request[] } {
  const broken = apps.find((app) => ['failed', 'unready'].includes(app.status))
  const some = apps.find((app) => app.status === 'running') ?? apps[0]
  const about = (text: MessageKey, app?: ExampleApp): Request[] => (app ? [{ text, app: app.name }] : [])
  return {
    look: [
      ...(some ? [{ text: 'requests.memory' } as const] : []), // norix_list
      { text: 'requests.broken' }, // norix_list
      ...about('requests.why', broken), // norix_status and norix_logs
      ...about('requests.logs', some), // norix_logs
      { text: 'requests.servers' }, // norix_servers
    ],
    change: [
      ...about('requests.deploy', some), // norix_deploy
      ...about('requests.scale', apps.find((app) => app.scale && app.replicas !== 3)), // norix_scale
      ...about('requests.rollback', apps.find((app) => app.previous)), // norix_rollback
      ...about('requests.sleep', apps.find((app) => app.sleep)), // norix_idle
    ],
  }
}
