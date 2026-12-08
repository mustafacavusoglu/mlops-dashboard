import { Component, type ReactNode } from 'react'

/** Shows a render error in place of its children instead of blanking the whole page. */
export class ErrorBoundary extends Component<{ children: ReactNode; label?: string }, { error?: Error }> {
  state: { error?: Error } = {}

  static getDerivedStateFromError(error: Error) {
    return { error }
  }

  componentDidCatch(error: Error) {
    console.error(`[${this.props.label ?? 'arayüz'}]`, error)
  }

  render() {
    if (!this.state.error) return this.props.children
    return <div className="alert-box" role="alert">
      <b>{this.props.label ?? 'Bu bölüm'} gösterilemedi:</b> {this.state.error.message}
      <span className="alert-cause">Ayrıntı tarayıcı konsolunda (F12 → Console).</span>
    </div>
  }
}
