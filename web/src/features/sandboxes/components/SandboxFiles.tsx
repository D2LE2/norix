import { useCallback, useEffect, useRef, useState } from 'react'
import { CornerLeftUp, File as FileIcon, Folder, Upload } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { Sandbox, SandboxFile } from '../../../gen/v1/sandbox_pb'
import { useLocale } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { sizeLabel } from '../../databases/lib/database-display'
import { above, inside, nameOf } from '../lib/sandbox'
import { deleteFile, downloadFile, listFiles, uploadFile } from '../services/sandboxes-api'

/** Where the terminal opens too. */
const HOME = '/root'

export function SandboxFiles({ sandbox }: { sandbox: Sandbox }) {
  const { t, apiError } = useLocale()
  const [folder, setFolder] = useState(HOME)
  const [path, setPath] = useState(HOME)
  const [found, setFound] = useState<{ files: SandboxFile[]; cut: boolean } | null>(null)
  const [error, setError] = useState('')
  const [working, setWorking] = useState('')
  const [deleting, setDeleting] = useState<SandboxFile | null>(null)
  const [replacing, setReplacing] = useState<File | null>(null)
  const picker = useRef<HTMLInputElement>(null)

  /** The last folder that was asked: an older answer does not replace it. */
  const wanted = useRef('')
  const load = useCallback(async (where: string) => {
    wanted.current = where
    try {
      const { files, cut } = await listFiles(sandbox.id, where)
      if (wanted.current !== where) return
      files.sort((a, b) => Number(b.directory) - Number(a.directory) || a.path.localeCompare(b.path))
      setFound({ files, cut })
      setError('')
    } catch (cause) {
      if (wanted.current !== where) return
      setFound(null)
      setError(apiError(cause))
    }
  }, [sandbox.id, apiError])
  useEffect(() => {
    const first = window.setTimeout(() => void load(folder))
    return () => window.clearTimeout(first)
  }, [folder, load])

  const go = (where: string) => {
    const clean = where.trim().replace(/\/+$/, '') || '/'
    setPath(clean)
    if (clean === folder) return void load(clean)
    setFound(null)
    setFolder(clean)
  }
  /** One transfer at a time. It ends when the person cancels it or leaves the page. */
  const transfer = useRef<AbortController | null>(null)
  useEffect(() => () => transfer.current?.abort(), [])
  async function move(message: string, work: (signal: AbortSignal) => Promise<void>) {
    const { signal } = (transfer.current = new AbortController())
    setWorking(message)
    try {
      await work(signal)
    } catch (cause) {
      if (!signal.aborted) toast.error(apiError(cause))
    }
    setWorking('')
  }
  const upload = (file: File) => move(t('sandboxes.files.uploading', { name: file.name }), async (signal) => {
    try {
      await uploadFile(sandbox.id, inside(folder, file.name), file, { signal })
    } catch (cause) {
      if (!String(cause).includes('it already exists') || wanted.current !== folder) throw cause
      setReplacing(file)
      return
    }
    toast.success(t('sandboxes.files.uploaded', { name: file.name }))
    await load(wanted.current)
  })
  const download = (file: SandboxFile) => move(t('ops.downloading', { file: nameOf(file.path) }), (signal) => downloadFile(sandbox.id, file.path, nameOf(file.path), signal))

  return (
    <LayerCard
      flush
      title={t('sandboxes.files')}
      actions={<Button type="button" variant="outline" disabled={!!working || !found} onClick={() => picker.current?.click()}><Upload data-icon="inline-start" aria-hidden />{t('sandboxes.files.upload')}</Button>}
    >
      <input
        ref={picker}
        type="file"
        hidden
        aria-label={t('sandboxes.files.upload')}
        onChange={(event) => {
          const file = event.target.files?.[0]
          event.target.value = ''
          if (!file) return
          if (found?.files.some((item) => nameOf(item.path) === file.name)) setReplacing(file)
          else void upload(file)
        }}
      />
      <form className="flex flex-wrap items-center gap-2 border-b border-[var(--nx-divider)] px-(--nx-pad) py-3" onSubmit={(event) => { event.preventDefault(); go(path) }}>
        <Button type="button" size="icon" variant="outline" aria-label={t('sandboxes.files.up')} title={t('sandboxes.files.up')} disabled={folder === '/'} onClick={() => go(above(folder))}><CornerLeftUp aria-hidden /></Button>
        <Input className="min-w-0 flex-1 font-mono" aria-label={t('sandboxes.files.path')} autoComplete="off" spellCheck={false} value={path} onChange={(event) => setPath(event.target.value)} />
        <Button type="submit" variant="outline">{t('sandboxes.files.go')}</Button>
      </form>
      {working ? (
        <div className="flex flex-wrap items-center justify-between gap-2 px-(--nx-pad) py-3">
          <p role="status" className="min-w-0 text-sm text-fg-dim [overflow-wrap:anywhere]">{working}</p>
          <Button type="button" size="sm" variant="ghost" onClick={() => transfer.current?.abort()}>{t('ui.cancel')}</Button>
        </div>
      ) : null}
      {error ? <ErrorState className="m-4" what={folder} message={error} onRetry={() => void load(folder)} /> : null}
      {!found ? (error ? null : <LoadingRows rows={3} columns={3} />) : found.files.length ? (
        <table className="nx-table nx-table--stack">
          <thead>
            <tr>
              <th scope="col">{t('sandboxes.files.name')}</th>
              <th scope="col">{t('ui.size')}</th>
              <th scope="col">{t('sandboxes.files.changed')}</th>
              <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
            </tr>
          </thead>
          <tbody>
            {found.files.map((file) => {
              const name = nameOf(file.path)
              return (
                <tr key={file.path}>
                  <td className="nx-cell-primary">
                    <span className="flex items-center gap-3">
                      {file.directory ? <Folder className="size-4 shrink-0 text-brand-text" aria-hidden /> : <FileIcon className="size-4 shrink-0 text-fg-faint" aria-hidden />}
                      {file.directory ? <button type="button" className="min-h-6 min-w-6 text-left hover:underline [overflow-wrap:anywhere]" onClick={() => go(file.path)}>{name}</button> : <span className="min-w-0 [overflow-wrap:anywhere]">{name}</span>}
                    </span>
                  </td>
                  <td data-label={t('ui.size')}>{file.directory ? t('sandboxes.files.folder') : sizeLabel(file.sizeBytes)}</td>
                  <td data-label={t('sandboxes.files.changed')}>{relativeAge(t, new Date(Number(file.modifiedAt) * 1000).toISOString())}</td>
                  <td className="nx-cell-actions">
                    <div className="flex flex-wrap justify-end gap-2 sm:flex-nowrap">
                      {file.directory ? null : <Button type="button" size="sm" variant="outline" disabled={!!working} aria-label={t('sandboxes.files.downloadNamed', { name })} onClick={() => void download(file)}>{t('sandboxes.files.download')}</Button>}
                      <Button type="button" size="sm" variant="ghost" aria-label={t('ui.deleteName', { name })} onClick={() => setDeleting(file)}>{t('common.delete')}</Button>
                    </div>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      ) : (
        <ResourceEmpty icon={<Folder />} title={t('sandboxes.files.empty')} description={t('sandboxes.files.emptyHint')} />
      )}
      {found?.cut ? <p className="border-t border-[var(--nx-divider)] px-(--nx-pad) py-3 text-sm text-fg-dim">{t('sandboxes.files.cut')}</p> : null}
      <ConfirmDestructiveDialog
        open={!!deleting}
        onOpenChange={(open) => { if (!open) setDeleting(null) }}
        title={t('sandboxes.files.deleteTitle', { name: nameOf(deleting?.path ?? '') })}
        description={t(deleting?.directory ? 'sandboxes.files.deleteFolder' : 'sandboxes.files.deleteFile')}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteFile(sandbox.id, deleting?.path ?? '', !!deleting?.directory)}
        success={t('sandboxes.files.deleted', { name: nameOf(deleting?.path ?? '') })}
        onDone={() => load(folder)}
      />
      <ConfirmDestructiveDialog
        open={!!replacing}
        onOpenChange={(open) => { if (!open) setReplacing(null) }}
        title={t('sandboxes.files.replaceTitle', { name: replacing?.name ?? '' })}
        description={t('sandboxes.files.replaceBody')}
        actionLabel={t('sandboxes.files.replace')}
        onConfirm={() => uploadFile(sandbox.id, inside(folder, replacing?.name ?? ''), replacing!, { replace: true })}
        success={t('sandboxes.files.uploaded', { name: replacing?.name ?? '' })}
        onDone={() => load(folder)}
      />
    </LayerCard>
  )
}
