import React from 'react'
import { createRoot } from 'react-dom/client'
import App from './App'
import { ErrorBoundary } from './components/ErrorBoundary'
import { SHARE_PATH, shareToken } from './exec/share'
import { Invalid, ShareView } from './exec/ShareView'
import './styles.css'

// a share link is /share#<token>: the token is read from the fragment (never sent to a server) and left there, so a reload works
const share = window.location.pathname === SHARE_PATH
const token = share ? shareToken(window.location.hash) : undefined
// another link pasted into the same tab changes only the fragment: start again with it
if (share) window.addEventListener('hashchange', () => window.location.reload())

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    {/* a share link opens one page without a login: it never asks /api/me or any other signed-in route */}
    <ErrorBoundary label="Uygulama">{token ? <ShareView token={token} /> : share ? <Invalid /> : <App />}</ErrorBoundary>
  </React.StrictMode>,
)
