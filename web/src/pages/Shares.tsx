import { useCallback, useEffect, useMemo, useState } from 'react'
import { DataTable, type Column } from '../components/DataTable'
import { Panel } from '../components/Panel'
import { SearchInput } from '../components/SearchInput'
import { ShowLinkAction, ShowLinkDialog } from '../exec/ShareLinkDialog'
import { shares } from '../exec/usePages'
import { LAYOUT_LABEL, shareStatus, shareTitle, sortShares, type ShareLink, type ShareTarget } from '../exec/share'
import type { PublishedScreen } from '../exec/pageSettings'
import type { ManagerPage } from '../exec/validate'
import { environmentName, showEnvironments, type Environment } from '../lib/environments'
import { formatDateTime, matchesQuery } from '../lib/format'
import type { Navigate } from '../lib/useRoute'

/**
 * Editor-only: every share link of every environment, with what it opens, who made it and when it ends (and its
 * environment, when there are several). The token is never listed; a sealed link is fetched on "Bağlantıyı göster" only.
 */
export function Shares({ published, navigate, environments }: { published: PublishedScreen[]; navigate: Navigate; environments: Environment[] }) {
  const [links, setLinks] = useState<ShareLink[]>()
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const [shown, setShown] = useState<ShareLink>()

  const load = useCallback(async () => {
    const answer = await shares.list()
    setError(answer.error ?? '')
    if (answer.links) setLinks(sortShares(answer.links))
  }, [])
  useEffect(() => { void load() }, [load])

  const revoke = async (link: ShareLink) => {
    if (!window.confirm(`“${link.label || 'Etiketsiz'}” bağlantısı iptal edilsin mi? Bağlantıyı kullanan herkes sayfayı göremez olur.`)) return
    const failed = await shares.revoke(link.id)
    if (failed) setError(`İptal edilemedi: ${failed}`)
    else await load()
  }
  const open = (target: ShareTarget) => navigate(target.kind === 'page' ? { page: target.id as ManagerPage } : { page: 'screen', screen: target.id })
  const titles = (l: ShareLink) => l.targets.map((t) => shareTitle(t, published) ?? t.id).join(', ')
  const many = showEnvironments(environments)
  const envName = (l: ShareLink) => environmentName(l.environment, environments)

  const now = Date.now()
  const columns = useMemo<Column<ShareLink>[]>(() => [
    { key: 'target', header: 'Sayfa/ekran', sortValue: titles,
      render: (l) => l.targets.map((t, index) => { const title = shareTitle(t, published)
        return <span key={`${t.kind}:${t.id}`}>{index ? ', ' : null}{title ? <button type="button" className="text-button link-cell" onClick={() => open(t)}>{title}</button>
          : <span className="muted" title="Bu sayfa ya da ekran artık yok">{t.id} (bulunamadı)</span>}</span> }) },
    ...(many ? [{ key: 'env', header: 'Ortam', sortValue: envName, render: envName } satisfies Column<ShareLink>] : []),
    { key: 'layout', header: 'Düzen', sortValue: (l) => (l.targets.length > 1 ? LAYOUT_LABEL[l.layout] : ''),
      render: (l) => (l.targets.length > 1 ? LAYOUT_LABEL[l.layout] : <span className="muted">Tek sayfa</span>) },
    { key: 'label', header: 'Etiket', sortValue: (l) => l.label ?? '', render: (l) => l.label || <span className="muted">Etiketsiz</span> },
    { key: 'by', header: 'Oluşturan', sortValue: (l) => l.createdBy, render: (l) => l.createdBy || '—' },
    { key: 'created', header: 'Oluşturulma', sortValue: (l) => Date.parse(l.createdAt) || 0, render: (l) => formatDateTime(l.createdAt) },
    { key: 'ends', header: 'Bitiş', sortValue: (l) => (l.expiresAt ? Date.parse(l.expiresAt) : Infinity), render: (l) => (l.expiresAt ? formatDateTime(l.expiresAt) : 'Süresiz') },
    { key: 'status', header: 'Durum', sortValue: (l) => shareStatus(l, now),
      render: (l) => (shareStatus(l, now) === 'expired' ? <span className="muted">Süresi doldu</span> : 'Etkin') },
    { key: 'revoke', header: 'İşlem', render: (l) => <span className="share-actions"><ShowLinkAction link={l} onShow={setShown} />
      <button type="button" className="text-button danger" onClick={() => void revoke(l)}>İptal et</button></span> },
  // eslint-disable-next-line react-hooks/exhaustive-deps
  ], [published, now, environments])

  const rows = (links ?? []).filter((l) => matchesQuery(query, l.label, l.createdBy, ...l.targets.map((t) => t.id), titles(l), many ? envName(l) : ''))
  return <div className="page">
    <Panel title="Bağlantılar" subtitle="Giriş yapmadan açılan tüm bağlantılar · yeni bağlantı bir yönetici sayfasındaki Paylaş ile oluşturulur · anahtarı şifreli saklanan bağlantı “Bağlantıyı göster” ile yeniden kopyalanabilir"
      actions={<SearchInput value={query} onChange={setQuery} placeholder="Etiket, sayfa veya oluşturan ara" />}>
      {error ? <div className="notice" role="alert">{error}</div> : null}
      {!links ? (error ? null : <p className="muted">Yükleniyor…</p>)
        : <DataTable rows={rows} columns={columns} rowKey={(l) => l.id} initialSort={{ key: 'created', direction: -1 }}
          empty={links.length ? 'Aramayla eşleşen bağlantı yok.' : 'Henüz paylaşım bağlantısı yok. Bir yönetici sayfasında Paylaş ile oluşturulur.'} />}
    </Panel>
    {shown ? <ShowLinkDialog link={shown} onClose={() => setShown(undefined)} /> : null}
  </div>
}
