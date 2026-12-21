import type { ReactNode } from 'react'
import { useEffect, useState } from 'react'
import { environmentLabel, showEnvironments, type Environment } from '../lib/environments'
import { formatRelative } from '../lib/format'
import type { Mode } from '../lib/useRoute'
import { Icon } from './Icon'
import { NamespaceSelect } from './NamespaceSelect'

export type Theme = 'light' | 'dark'

/** Re-renders only itself every few seconds, not the whole dashboard. */
function UpdatedAgo({ at }: { at?: string }) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 5_000)
    return () => window.clearInterval(id)
  }, [])
  return <span className="updated">{at ? `Güncellendi ${formatRelative(at, now)}` : 'Yükleniyor…'}</span>
}

const MODES: [Mode, string][] = [['mlops', 'MLOps'], ['exec', 'Yönetici']]

/** The two views as tabs: Tab reaches the selected one, the arrow keys switch. */
function ModeSwitch({ mode, onMode }: { mode: Mode; onMode: (mode: Mode) => void }) {
  return <div className="segmented mode-switch" role="tablist" aria-label="Görünüm"
    onKeyDown={(event) => {
      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
      event.currentTarget.querySelector<HTMLButtonElement>('[aria-selected="false"]')?.focus()
      onMode(mode === 'mlops' ? 'exec' : 'mlops')
    }}>
    {MODES.map(([key, label]) => <button key={key} type="button" role="tab" aria-selected={mode === key} tabIndex={mode === key ? 0 : -1}
      className={mode === key ? 'active' : ''} title={key === 'mlops' ? 'Ayrıntılı teknik görünüm' : 'Sade yönetici görünümü'} onClick={() => onMode(key)}>{label}</button>)}
  </div>
}

/** "Ortam": a plain select of the environments the user may see; the shell shows it only when there are several. */
function EnvironmentSelect({ list, current, onChange }: { list: Environment[]; current?: Environment; onChange: (env: Environment) => void }) {
  return <label className="env-select">
    <span className="ns-caption">Ortam</span>
    <select className="select" value={current?.id ?? ''} onChange={(event) => { const next = list.find((env) => env.id === event.target.value); if (next) onChange(next) }}>
      {list.map((env) => <option key={env.id} value={env.id}>{environmentLabel(env)}</option>)}
    </select>
  </label>
}

export function Topbar({ title, subtitle, alert, environments, mode, onMode, namespaces, namespace, onNamespace, generatedAt, refreshing, onRefresh, theme, onTheme, onMenu }: {
  title: string; subtitle: string
  /** Shown first among the actions (the manager view's open problems). */
  alert?: ReactNode
  /** The environments; with more than one the title names the selected one and the "Ortam" select is shown. */
  environments: { list: Environment[]; current?: Environment; onChange: (env: Environment) => void }
  /** Without onMode the viewer has one view only and the switch is not shown. */
  mode: Mode; onMode?: (mode: Mode) => void
  /** Null hides the picker, on pages that have no namespaces (e.g. LiteLLM). */
  namespaces: string[] | null; namespace: string; onNamespace: (value: string) => void
  generatedAt?: string; refreshing: boolean; onRefresh: () => void
  theme: Theme; onTheme: () => void; onMenu: () => void
}) {
  const many = showEnvironments(environments.list)
  return <header className="topbar">
    <button type="button" className="icon-button menu-button" aria-label="Menüyü aç" onClick={onMenu}><Icon name="menu" /></button>
    <div className="topbar-title"><h1>{title}{many && environments.current ? <span className="topbar-env"> · {environmentLabel(environments.current)}</span> : null}</h1><p>{subtitle}</p></div>
    <div className="topbar-actions">
      {alert}
      {many ? <EnvironmentSelect {...environments} /> : null}
      {onMode ? <ModeSwitch mode={mode} onMode={onMode} /> : null}
      {namespaces ? <NamespaceSelect namespaces={namespaces} value={namespace} onChange={onNamespace} /> : null}
      <UpdatedAgo at={generatedAt} />
      <button type="button" className={`icon-button ${refreshing ? 'spinning' : ''}`} aria-label="Yenile" title="Yenile" onClick={onRefresh} disabled={refreshing}>
        <Icon name="refresh" />
      </button>
      <button type="button" className="icon-button" aria-label={theme === 'light' ? 'Koyu tema' : 'Açık tema'} title="Tema" onClick={onTheme}>
        <Icon name={theme === 'light' ? 'moon' : 'sun'} />
      </button>
    </div>
  </header>
}
