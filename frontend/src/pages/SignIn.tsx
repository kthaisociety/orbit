import { useEffect, useState, type ReactNode } from 'react'
import { fetchSignInProvider, takeSignInNotice, type SignInProvider } from '../api'
import { Icon } from '../components/Icon'
import { OrbitLockup } from '../components/OrbitLogo'

const notices: Record<string, string> = {
  'not-allowed':
    "The account you signed in with doesn't have access to Orbit. If you're on the Growth team, ask an Orbit admin to add you, then sign in again.",
  unverified: "Your account's email address isn't verified, so Orbit can't let you in.",
  domain: "Orbit only accepts KTH AI Society Google accounts. Sign in again and pick your organisation account.",
  failed: "Signing in didn't work. Please try again in a moment.",
}

function Gate({ children }: { children: ReactNode }) {
  return (
    <main className="flex min-h-screen items-center justify-center bg-canvas px-page py-page-y">
      <div className="w-full max-w-md rounded-lg bg-card p-8 sm:p-10">
        <div className="flex justify-center text-ivory">
          <OrbitLockup className="w-40" />
        </div>
        {children}
      </div>
    </main>
  )
}

function wording(p: SignInProvider | null): { button: string; note: string } {
  if (p?.provider === 'google') {
    return {
      button: 'Sign in with Google',
      note: p.domain ? `Use your ${p.domain} Google account.` : 'Use your Google account.',
    }
  }
  if (p?.provider === 'identity-service') {
    return { button: 'Sign in with KTH AI Society', note: "You'll sign in with your Google account through KTH AI Society's sign-in." }
  }
  return { button: 'Sign in', note: '' }
}

export function SignInPage() {
  // Read once, on first render: the cookie is cleared as it's read.
  const [notice] = useState(() => notices[takeSignInNotice()] ?? '')
  const [provider, setProvider] = useState<SignInProvider | null>(null)
  useEffect(() => {
    const controller = new AbortController()
    // Best effort: without it the button says "Sign in" and still works.
    fetchSignInProvider(controller.signal).then(setProvider, () => {})
    return () => controller.abort()
  }, [])
  const { button, note } = wording(provider)
  return (
    <Gate>
      <h1 className="mt-8 text-center text-2xl font-semibold tracking-tight text-heading">Sign in to Orbit</h1>
      <p className="mt-2 text-center text-sm text-secondary">The KTH AI Society Growth team's community dashboard.</p>
      {notice && (
        <div role="alert" className="mt-6 flex gap-3 rounded-md border-l-4 border-ivory bg-sidebar p-4 text-sm text-secondary">
          <Icon name="alert" className="mt-0.5 size-5 shrink-0 text-ivory" />
          <p>{notice}</p>
        </div>
      )}
      <a
        href="/auth/login"
        className="mt-8 flex w-full items-center justify-center gap-2 rounded-md bg-ivory px-4 py-3 text-base font-semibold text-sidebar hover:bg-heading"
      >
        {button}
      </a>
      {note && <p className="mt-4 text-center text-xs text-muted">{note}</p>}
    </Gate>
  )
}

export function NotAllowedPage({ email, onSignOut }: { email: string; onSignOut: () => void }) {
  return (
    <Gate>
      <h1 className="mt-8 text-center text-2xl font-semibold tracking-tight text-heading">No access to Orbit</h1>
      <p className="mt-3 text-center text-sm text-secondary">
        {email ? (
          <>
            You're signed in as <span className="font-medium text-heading">{email}</span>, which doesn't have access.
          </>
        ) : (
          "The account you're signed in with doesn't have access."
        )}{' '}
        If you're on the Growth team, ask an Orbit admin to add you.
      </p>
      <button
        type="button"
        onClick={onSignOut}
        className="mt-8 flex w-full items-center justify-center rounded-md border border-icon px-4 py-3 text-base font-medium text-secondary hover:bg-nav-active hover:text-heading"
      >
        Sign out
      </button>
    </Gate>
  )
}
