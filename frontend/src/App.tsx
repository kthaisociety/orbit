import { useCallback, useEffect, useState } from 'react'
import { fetchSession, signOut, type Session } from './api'
import { AppShell } from './components/AppShell'
import { ErrorState, LoadingState } from './components/States'
import { AccessDenied, AccessManagement } from './pages/AccessManagement'
import { CommunityOverview } from './pages/CommunityOverview'
import { NotAllowedPage, SignInPage } from './pages/SignIn'
import { SessionContext } from './session'

type State = { status: 'loading' } | { status: 'error'; message: string } | Session

// The backend enforces who may see what; this only picks the page to show.
export default function App() {
  const [state, setState] = useState<State>({ status: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    fetchSession(controller.signal)
      .then(setState)
      .catch((err: unknown) => {
        if (controller.signal.aborted) return
        setState({ status: 'error', message: err instanceof Error ? err.message : String(err) })
      })
    return () => controller.abort()
  }, [attempt])

  const doSignOut = useCallback(() => {
    signOut().catch(() => setAttempt((a) => a + 1))
  }, [])
  const expired = useCallback(() => setState({ status: 'signed-out' }), [])
  const reload = useCallback(() => setAttempt((a) => a + 1), [])
  // Two pages, so the path is the router; the Go server answers every path with this app.
  const page = window.location.pathname === '/access' ? 'access' : 'community'

  switch (state.status) {
    case 'loading':
      return (
        <main className="min-h-screen bg-canvas px-page py-page-y">
          <LoadingState label="Loading Orbit…" />
        </main>
      )
    case 'error':
      return (
        <main className="min-h-screen bg-canvas px-page py-page-y">
          <ErrorState title="Orbit couldn't load" message={state.message} onRetry={() => setAttempt((a) => a + 1)} />
        </main>
      )
    case 'signed-out':
      return <SignInPage />
    case 'not-allowed':
      return <NotAllowedPage email={state.email} onSignOut={doSignOut} />
    case 'signed-in':
      return (
        <SessionContext.Provider value={{ user: state.user, signOut: doSignOut, expired, reload }}>
          <AppShell activeId={page}>
            {page === 'community' && <CommunityOverview />}
            {page === 'access' && (state.user.can_manage_access ? <AccessManagement /> : <AccessDenied />)}
          </AppShell>
        </SessionContext.Provider>
      )
  }
}
