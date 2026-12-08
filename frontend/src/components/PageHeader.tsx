import type { ReactNode } from 'react'
import { HeaderControls } from './HeaderControls'

export function PageHeader({ title, description, meta }: { title: string; description: string; meta?: ReactNode }) {
  return (
    <header className="flex flex-col-reverse gap-6 md:flex-row md:items-start md:justify-between">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-semibold tracking-tight text-heading">{title}</h1>
        <p className="mt-2 text-lg text-primary">{description}</p>
        {meta && <div className="mt-3 text-sm text-primary">{meta}</div>}
      </div>
      <div className="flex justify-end">
        <HeaderControls />
      </div>
    </header>
  )
}
