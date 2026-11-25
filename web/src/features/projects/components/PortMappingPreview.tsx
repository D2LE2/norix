import { Badge } from '@/components/ui/badge'

type Props = {
  containerPort: number
  hostPort: number
  className?: string
}

/** Compact publish preview for container ↔ host ports (#245). */
export function PortMappingPreview({ containerPort, hostPort, className }: Props) {
  const host = hostPort > 0 ? String(hostPort) : 'auto'
  return (
    <div className={className}>
      <p className="mb-1.5 text-xs font-medium text-muted-foreground">Publish preview</p>
      <div className="overflow-hidden rounded-lg border">
        <table className="w-full text-sm">
          <thead className="bg-muted/40 text-left text-xs text-muted-foreground">
            <tr>
              <th className="px-3 py-1.5 font-medium">Container</th>
              <th className="px-3 py-1.5 font-medium">Host</th>
              <th className="px-3 py-1.5 font-medium">Mode</th>
            </tr>
          </thead>
          <tbody>
            <tr className="border-t font-mono text-xs">
              <td className="px-3 py-2">{containerPort || 80}</td>
              <td className="px-3 py-2">{host}</td>
              <td className="px-3 py-2">
                <Badge variant="outline">{hostPort > 0 ? 'preferred' : 'auto 20000+'}</Badge>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  )
}
