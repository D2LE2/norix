import '../../shared/i18n/outside'
import { useState } from 'react'
import { KeyRound } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useLocale } from '../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../shared/ui/ResourceEmpty'
import { rotateKeys } from './identity-api'

/** The keys that sign who each app is (#491). */
export function KeysSection({ owner }: { owner: boolean }) {
  const { t } = useLocale()
  const [asking, setAsking] = useState(false)
  if (!owner) return <ResourceEmpty framed icon={<KeyRound />} title={t('identity.onlyOwners')} description={t('identity.onlyOwnersHint')} />
  return (
    <LayerCard title={t('identity.keysTitle')} description={t('identity.keysHint')}>
      <Button type="button" variant="outline" onClick={() => setAsking(true)}>{t('identity.rotate')}</Button>
      <ConfirmDestructiveDialog
        open={asking}
        onOpenChange={setAsking}
        title={t('identity.rotateTitle')}
        description={t('identity.rotateBody')}
        actionLabel={t('identity.rotate')}
        onConfirm={rotateKeys}
        success={t('identity.rotated')}
      />
    </LayerCard>
  )
}
