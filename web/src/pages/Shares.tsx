import { useCallback, useEffect, useMemo, useState } from 'react'
import { DataTable, type Column } from '../components/DataTable'
import { Panel } from '../components/Panel'
import { SearchInput } from '../components/SearchInput'
import { shares } from '../exec/usePages'
import { shareStatus, shareTitle, sortShares, type ShareLink } from '../exec/share'
import type { PublishedScreen } from '../exec/pageSettings'
import type { ManagerPage } from '../exec/validate'
import { formatDateTime, matchesQuery } from '../lib/format'
import type { Navigate } from '../lib/useRoute'

/** Editor-only: every share link, with what it opens, who made it and when it ends. The token is never listed (the server keeps only its hash). */
export function Shares({ published, navigate }: { published: PublishedScreen[]; navigate: Navigate }) {
  const [links, setLinks] = useState<ShareLink[]>()
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')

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
  const open = (link: ShareLink) => navigate(link.target.kind === 'page' ? { page: link.target.id as ManagerPage } : { page: 'screen', screen: link.target.id })

  const now = Date.now()
  const columns = useMemo<Column<ShareLink>[]>(() => [
    { key: 'target', header: 'Sayfa/ekran', sortValue: (l) => shareTitle(l.target, published) ?? l.target.id,
      render: (l) => { const title = shareTitle(l.target, published)
        return title ? <button type="button" className="text-button link-cell" onClick={() => open(l)}>{title}</button>
          : <span className="muted" title="Bu sayfa ya da ekran artık yok">{l.target.id} (bulunamadı)</span> } },
    { key: 'label', header: 'Etiket', sortValue: (l) => l.label ?? '', render: (l) => l.label || <span className="muted">Etiketsiz</span> },
    { key: 'by', header: 'Oluşturan', sortValue: (l) => l.createdBy, render: (l) => l.createdBy || '—' },
    { key: 'created', header: 'Oluşturulma', sortValue: (l) => Date.parse(l.createdAt) || 0, render: (l) => formatDateTime(l.createdAt) },
    { key: 'ends', header: 'Bitiş', sortValue: (l) => (l.expiresAt ? Date.parse(l.expiresAt) : Infinity), render: (l) => (l.expiresAt ? formatDateTime(l.expiresAt) : 'Süresiz') },
    { key: 'status', header: 'Durum', sortValue: (l) => shareStatus(l, now),
      render: (l) => (shareStatus(l, now) === 'expired' ? <span className="muted">Süresi doldu</span> : 'Etkin') },
    { key: 'revoke', header: 'İşlem', render: (l) => <button type="button" className="text-button danger" onClick={() => void revoke(l)}>İptal et</button> },
  // eslint-disable-next-line react-hooks/exhaustive-deps
  ], [published, now])

  const rows = (links ?? []).filter((l) => matchesQuery(query, l.label, l.createdBy, l.target.id, shareTitle(l.target, published)))
  return <div className="page">
    <Panel title="Bağlantılar" subtitle="Giriş yapmadan açılan tüm bağlantılar · yeni bağlantı bir yönetici sayfasındaki Paylaş ile oluşturulur · bağlantının kendisi güvenlik gereği burada gösterilmez"
      actions={<SearchInput value={query} onChange={setQuery} placeholder="Etiket, sayfa veya oluşturan ara" />}>
      {error ? <div className="notice" role="alert">{error}</div> : null}
      {!links ? (error ? null : <p className="muted">Yükleniyor…</p>)
        : <DataTable rows={rows} columns={columns} rowKey={(l) => l.id} initialSort={{ key: 'created', direction: -1 }}
          empty={links.length ? 'Aramayla eşleşen bağlantı yok.' : 'Henüz paylaşım bağlantısı yok. Bir yönetici sayfasında Paylaş ile oluşturulur.'} />}
    </Panel>
  </div>
}
