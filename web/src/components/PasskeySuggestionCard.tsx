import { useNavigate } from '@tanstack/react-router'
import { settingsHref } from '../lib/settingsRoutes'
import { clearAddPasskey } from '../pages/settings/you/passkeyStore'
import { Icon } from './Icon'
import { sayNotNow } from './passkeys'

/**
 * The suggestion itself: a card in the window's bottom corner, over
 * whatever page the person landed on, above the section bar on phones. It
 * doesn't block the page.
 */
export default function PasskeySuggestionCard({ userId, onAnswer }: { userId: number; onAnswer: () => void }) {
  const navigate = useNavigate()
  return (
    <div className="pointer-events-none fixed right-0 bottom-[calc(58px+env(safe-area-inset-bottom))] z-40 w-full max-w-[432px] p-4 md:bottom-0">
      <section aria-label="Add a passkey" className="pointer-events-auto flex flex-col gap-3 rounded-xl border border-line-2 bg-surface-2 px-[18px] pt-[18px] pb-4 shadow-[0_24px_60px_rgba(0,0,0,.7)]">
        <div className="flex items-start gap-3">
          <span aria-hidden="true" className="grid size-9 shrink-0 place-items-center rounded-[9px] bg-accent/15">
            <Icon name="key" size={20} className="text-accent" />
          </span>
          <div className="flex min-w-0 flex-col gap-1">
            <h2 className="text-base leading-tight font-bold tracking-[-.01em]">Sign in faster next time</h2>
            <p className="text-[13.5px] text-neutral-300">Add a passkey and sign in here with your fingerprint, face or screen lock, with nothing to type. Your password still works.</p>
          </div>
        </div>
        <div className="flex flex-wrap justify-end gap-2">
          <button type="button" className="btn" onClick={() => { sayNotNow(userId); onAnswer() }}>Not now</button>
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => {
              onAnswer()
              clearAddPasskey()
              void navigate({ href: settingsHref('account', 'passkeys', 'add') })
            }}
          >
            <Icon name="plus" size={16} />
            Add a passkey
          </button>
        </div>
      </section>
    </div>
  )
}
