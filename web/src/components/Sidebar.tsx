import { Fragment } from 'react'
import { formatDateTime } from '../lib/format'
import { statusInfo } from '../lib/status'
import type { Page } from '../lib/useRoute'
import type { SourceHealth, Sources } from '../types'
import { Icon, type IconName } from './Icon'

/** Items sharing a group are listed under one heading; each app is a group. */
export type NavItem = {
  page: Page; label: string; icon: IconName; group: string; count?: number; alerts?: number
  /** For the `screen` page: which screen (empty: the "new screen" page). */
  screen?: string
  /** A short tag after the label, e.g. Ortak or Kişisel. */
  badge?: string
}

export const SOURCE_LABELS: Record<keyof Sources, string> = {
  projects: 'Proje listesi',
  cluster: 'Kubernetes kaynakları',
  pods: 'Pod’lar',
  registry: 'Nexus registry',
  history: 'Thanos (ölçek geçmişi)',
  values: 'Proje values.yaml',
}

export function Sidebar({ items, page, screen, sources, insight, open, onNavigate, onClose }: {
  items: NavItem[]; page: Page; screen: string; sources?: Sources
  /** Health of the manager view's Thanos figures, shown while that view is open. */
  insight?: SourceHealth; open: boolean; onNavigate: (item: NavItem) => void; onClose: () => void
}) {
  return <>
    <aside className={`sidebar ${open ? 'open' : ''}`} aria-label="Ana menü">
      <div className="brand">
        {/* the logo goes to the first page of the menu, the home page of the viewer's role */}
        <button type="button" className="brand-home" aria-label="Ana ekrana git" onClick={() => items[0] && onNavigate(items[0])}>
          <span className="brand-mark" aria-hidden="true">◆</span>
          <span><strong>MLOps Monitoring</strong><small>OpenShift</small></span>
        </button>
        <button type="button" className="icon-button sidebar-close" aria-label="Menüyü kapat" onClick={onClose}><Icon name="close" /></button>
      </div>
      <nav>
        {items.map((item, index) => { const active = page === item.page && (item.screen ?? '') === screen; return <Fragment key={`${item.page}/${item.screen ?? ''}`}>
          {item.group !== items[index - 1]?.group ? <h3 className="nav-group">{item.group}</h3> : null}
          <button type="button" className={`nav-item ${active ? 'active' : ''}`}
          aria-current={active ? 'page' : undefined} onClick={() => onNavigate(item)}>
          <Icon name={item.icon} />
          <span className="nav-label">{item.label}</span>
          {item.badge ? <span className="nav-count">{item.badge}</span> : null}
          {item.alerts ? <span className="nav-alert" title={`${item.alerts} sorun`}>{item.alerts}</span> : null}
          {item.count !== undefined ? <span className="nav-count">{item.count}</span> : null}
        </button></Fragment> })}
      </nav>
      {sources ? <div className="sources">
        <h3>Veri kaynakları</h3>
        {[
          ...(Object.keys(SOURCE_LABELS) as (keyof Sources)[]).filter((key) => sources[key]).map((key) => [SOURCE_LABELS[key], sources[key]!] as const),
          ...(insight ? [['Thanos (yönetici metrikleri)', insight] as const] : []),
        ].map(([name, source]) => {
          const { label, tone } = statusInfo(source.state)
          return <div key={name} className="source" title={source.error || `Son başarılı: ${formatDateTime(source.lastSuccess)}`}>
            <span className={`dot tone-${tone}`} aria-hidden="true" />
            <span>{name}</span>
            <small>{label}</small>
          </div>
        })}
      </div> : null}
    </aside>
    {open ? <div className="scrim" onClick={onClose} aria-hidden="true" /> : null}
  </>
}

