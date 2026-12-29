import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { useLocale } from '../../../shared/i18n'
import { getDestination, type Destination } from '../services/ops-api'

export function useDestination() {
  const [destination, setDestination] = useState<Destination | null>(null)
  useEffect(() => {
    getDestination().then(setDestination, () => undefined) // the page works without it
  }, [])
  return destination
}

/** The backups are lost with the server of the data: this says it until there is a place outside (#484). */
export function BackupsHere({ destination, canChange }: { destination: Destination | null; canChange: boolean }) {
  const { t } = useLocale()
  if (!destination || destination.source) return null
  return (
    <section className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-hover px-(--nx-pad) py-4 text-sm">
      <div>
        <h2 className="font-[650]">{t('backups.here')}</h2>
        <p className="text-fg-dim">{t('backups.hereWhy')}</p>
      </div>
      {canChange ? <Button asChild variant="outline"><Link to="/ops?destination=1">{t('backups.outside')}</Link></Button> : null}
    </section>
  )
}
