import { useEffect, useRef, useState } from 'react'
import { DataTable, type Column } from '../components/DataTable'
import { Panel } from '../components/Panel'
import { SearchInput } from '../components/SearchInput'
import { formatNumber, formatRelative } from '../lib/format'
import { itemRef } from '../lib/pages'
import { TYPE_LABELS } from '../lib/status'
import type { Navigate } from '../lib/useRoute'
import { filterProblems, type Problem } from './figures'
import { detailPage, ProblemList } from './parts'

const KINDS = ['llm', 'ml', 'custom', 'batch'] as const
const SEVERITY = { critical: { glyph: '✕', label: 'Kritik' }, warning: { glyph: '!', label: 'Uyarı' } } as const

/**
 * Every open problem in a large modal dialog: filters by kind and team, a
 * search, and a table whose rows open the item's detail page. Native <dialog>:
 * focus stays inside, Esc closes, focus goes back to what opened it.
 */
export function ProblemsDialog({ problems, navigate, onClose }: { problems: Problem[]; navigate: Navigate; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [kind, setKind] = useState('')
  const [team, setTeam] = useState('')
  const [query, setQuery] = useState('')
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null
    dialog.current?.showModal()
    return () => opener?.focus()
  }, [])
  const open = (p: Problem) => {
    dialog.current?.close()
    navigate({ page: detailPage(p.page), item: itemRef(p.namespace, p.name, p.kind) })
  }
  const teams = [...new Set(problems.map((p) => p.team).filter((t): t is string => !!t))].sort((a, b) => a.localeCompare(b, 'tr-TR'))
  const shown = filterProblems(problems, { kind, team, query })
  const critical = problems.filter((p) => p.tone === 'critical').length
  const columns: Column<Problem>[] = [
    { key: 'name', header: 'Ad', render: (p) => <button type="button" className="link-button name-cell" title="Ayrıntısını aç" onClick={(event) => { event.stopPropagation(); open(p) }}><strong>{p.name}</strong></button> },
    { key: 'kind', header: 'Tür', render: (p) => <span className={`type-tag type-${p.page}`}>{TYPE_LABELS[p.page]}</span> },
    { key: 'ns', header: 'Proje', render: (p) => p.namespace },
    ...(teams.length ? [{ key: 'team', header: 'Takım', render: (p: Problem) => p.team ?? <span className="muted">—</span> }] : []),
    { key: 'text', header: 'Sorun', render: (p) => p.text },
    { key: 'since', header: 'Ne zamandır', render: (p) => (p.since ? formatRelative(p.since) : <span className="muted">—</span>) },
    { key: 'tone', header: 'Önem', render: (p) => <span className={`badge tone-${p.tone}`}><span aria-hidden="true">{SEVERITY[p.tone].glyph}</span>{SEVERITY[p.tone].label}</span> },
  ]
  return <dialog ref={dialog} className="dialog dialog-wide" aria-labelledby="problems-title" onClose={onClose}>
    <header className="dialog-header">
      <div><h2 id="problems-title">Açık sorunlar ({formatNumber(problems.length)})</h2>
        <p className="muted">{formatNumber(critical)} kritik · {formatNumber(problems.length - critical)} uyarı · önce hizmeti durduranlar, sonra en uzun sürenler · satıra tıklayınca ayrıntısı açılır</p></div>
      <button type="button" className="text-button" onClick={() => dialog.current?.close()}>Kapat</button>
    </header>
    <div className="filter-selects">
      <select className={`select ${kind ? 'active' : ''}`} aria-label="Tür" value={kind} onChange={(event) => setKind(event.target.value)}>
        <option value="">Tür: tümü</option>
        {KINDS.map((k) => <option key={k} value={k}>Tür: {TYPE_LABELS[k]}</option>)}
      </select>
      {teams.length ? <select className={`select ${team ? 'active' : ''}`} aria-label="Takım" value={team} onChange={(event) => setTeam(event.target.value)}>
        <option value="">Takım: tümü</option>
        {teams.map((t) => <option key={t} value={t}>Takım: {t}</option>)}
      </select> : null}
      <SearchInput value={query} onChange={setQuery} placeholder="Ad, proje, takım ya da sorun ara" />
      {kind || team || query ? <span className="muted" role="status">{formatNumber(shown.length)} / {formatNumber(problems.length)} sorun gösteriliyor</span> : null}
    </div>
    <div className="dialog-body">
      <DataTable rows={shown} columns={columns} rowKey={(p) => p.key} empty="Bu filtrelerle eşleşen sorun yok." onRowClick={open} />
    </div>
  </dialog>
}

/** The "Açık sorunlar" card: the first few, and the whole list in a dialog. */
export function ProblemsCard({ problems, limit, navigate }: { problems: Problem[]; limit: number; navigate: Navigate }) {
  const [open, setOpen] = useState(false)
  const title = problems.length ? <button type="button" className="link-button panel-title-button" aria-haspopup="dialog" title="Tüm sorunları aç" onClick={() => setOpen(true)}>Açık sorunlar</button> : 'Açık sorunlar'
  return <Panel title={title} subtitle={`${problems.length} sorun · önce hizmeti durduranlar, sonra en uzun sürenler · satıra tıklayınca ayrıntısı açılır`}
    actions={problems.length ? <button type="button" className="text-button" aria-haspopup="dialog" onClick={() => setOpen(true)}>Tümünü gör ({formatNumber(problems.length)})</button> : null}>
    <ProblemList problems={problems} limit={limit} navigate={navigate} onMore={() => setOpen(true)} />
    {open ? <ProblemsDialog problems={problems} navigate={navigate} onClose={() => setOpen(false)} /> : null}
  </Panel>
}
