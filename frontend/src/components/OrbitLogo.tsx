// Traced from docs/design/Orbit_logo.svg. The wordmark is live text in the page's font: no font files.

const ring = 'M 81.9,28.6 C 75.2,20.3 53.7,36.7 41.3,49.3 C 27.0,63.7 21.5,76.2 28.1,79.6 C 32.8,82.4 43.0,77.4 50.4,72.7'
const ringInner = 'M 82.7,29.9 C 85.8,38.0 81.3,49.6 76.0,56.5'

function Ring({ weight = 1 }: { weight?: number }) {
  return (
    <>
      <g fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round">
        <path d={ring} strokeWidth={1.54 * weight} />
        <path d={ringInner} strokeWidth={1.48 * weight} />
      </g>
      <circle cx="83" cy="28" r={4.65 * Math.min(weight, 1.3)} fill="currentColor" />
    </>
  )
}

export function OrbitLockup({ className = 'w-36' }: { className?: string }) {
  return (
    <svg viewBox="20 18 136 106" aria-hidden="true" focusable="false" className={className}>
      <Ring />
      <text x="54.2" y="91.2" fontSize="40.5" fontWeight="700" letterSpacing="-2.15" fill="currentColor">
        Orbit
      </text>
      <text x="54.6" y="118.2" fontSize="15.2" fontWeight="400" letterSpacing="-0.35" fill="currentColor">
        KTH AI Society
      </text>
    </svg>
  )
}

export function OrbitWordmark({ className = 'h-9' }: { className?: string }) {
  return (
    <svg viewBox="20 18 124 78" aria-hidden="true" focusable="false" className={className}>
      <Ring weight={1.3} />
      <text x="54.2" y="91.2" fontSize="40.5" fontWeight="700" letterSpacing="-2.15" fill="currentColor">
        Orbit
      </text>
    </svg>
  )
}

// OrbitMark draws the "O" as a shape, so the favicon doesn't depend on a font.
export function OrbitMark({ className = 'size-8' }: { className?: string }) {
  return (
    <svg viewBox="18 18 72 78" aria-hidden="true" focusable="false" className={className}>
      <Ring weight={2} />
      <ellipse cx="69.75" cy="76.5" rx="10.6" ry="12.4" fill="none" stroke="currentColor" strokeWidth="6.3" />
    </svg>
  )
}

export function OrbitBrand({ compact = false }: { compact?: boolean }) {
  return (
    <a href="/" aria-label="Orbit, KTH AI Society: home" className="inline-flex items-center gap-3 rounded-md text-ivory">
      {compact ? (
        <>
          <OrbitWordmark className="h-12 w-auto" />
          <span aria-hidden="true" className="border-l border-icon pl-3 text-sm text-secondary">
            KTH AI Society
          </span>
        </>
      ) : (
        <OrbitLockup className="w-36" />
      )}
    </a>
  )
}
