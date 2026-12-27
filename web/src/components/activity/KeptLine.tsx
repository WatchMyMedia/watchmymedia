import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useActivityManage } from '../../pages/activity/shared'
import { quietLink } from './styles'

/** How far back what a page says goes, where the server keeps plays for less long than was asked; and where that is set, for an admin who may. */
export function KeptLine({ children }: { children: ReactNode }) {
  const manage = useActivityManage()
  return (
    <p className="mt-3.5 text-[13px] text-neutral-400">
      {children}
      {manage && (
        <>
          {' '}
          <Link to="/settings/history" className={quietLink}>
            History settings
          </Link>
        </>
      )}
    </p>
  )
}
