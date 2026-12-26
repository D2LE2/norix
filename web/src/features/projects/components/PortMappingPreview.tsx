import { Badge } from '@/components/ui/badge'
import { useLocale } from '../../../shared/i18n'

type Props = {
  containerPort: number
  hostPort: number
  className?: string
}

/** Compact publish preview for container ↔ host ports (#245). */
export function PortMappingPreview({ containerPort, hostPort, className }: Props) {
  const { t } = useLocale()
  const host = hostPort > 0 ? String(hostPort) : 'auto'
  return (
    <div className={className}>
      <p className="mb-1.5 text-xs font-medium text-muted-foreground">{t('ports.title')}</p>
      <div className="overflow-hidden rounded-lg border">
        <table className="w-full text-sm">
          <thead className="bg-muted/40 text-left text-xs text-muted-foreground">
            <tr>
              <th className="px-3 py-1.5 font-medium">{t('ports.container')}</th>
              <th className="px-3 py-1.5 font-medium">{t('ports.host')}</th>
              <th className="px-3 py-1.5 font-medium">{t('network.reach')}</th>
            </tr>
          </thead>
          <tbody>
            <tr className="border-t font-mono text-xs">
              <td className="px-3 py-2">{containerPort || 80}</td>
              <td className="px-3 py-2">{host}</td>
              <td className="px-3 py-2">
                <Badge variant="outline">{hostPort > 0 ? t('ports.chosen') : t('ports.auto')}</Badge>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  )
}
