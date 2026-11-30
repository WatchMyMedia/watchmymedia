import type { KeyboardEvent, RefObject } from 'react'
import { CloseIcon, SearchIcon } from '../../components/icons'
import { markedParts, type Marked } from '../../lib/settingsSearch'

// Search settings' pieces: the field at the top of the sidebar, and the
// marked words the filtered menu draws. SettingsLayout holds what is typed
// and filters the menu.

/** The field, under the Settings heading. Escape clears it, then leaves it; Down goes to the first match; Enter opens it. */
export function SearchField({ value, onChange, onDown, onEnter, inputRef }: {
  value: string
  onChange: (value: string) => void
  onDown: () => void
  onEnter: () => void
  inputRef: RefObject<HTMLInputElement | null>
}) {
  const keys = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      onDown()
    } else if (e.key === 'Enter') {
      e.preventDefault()
      onEnter()
    } else if (e.key === 'Escape') {
      if (value) {
        e.preventDefault()
        e.stopPropagation()
        onChange('')
      } else e.currentTarget.blur()
    }
  }
  return (
    <div role="search" className="mb-1">
      <label htmlFor="settings-search" className="sr-only">Search settings</label>
      <div className={`flex min-h-12 items-center gap-2 rounded-lg border bg-ground pl-3 pr-1.5 text-neutral-400 md:min-h-10 md:pl-2.5 ${value ? 'border-accent ring-1 ring-accent' : 'border-line-3 focus-within:border-neutral-400'}`}>
        <SearchIcon size={16} className="shrink-0" />
        <input
          ref={inputRef}
          id="settings-search"
          type="search"
          value={value}
          placeholder="Search settings"
          autoComplete="off"
          spellCheck={false}
          enterKeyHint="search"
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={keys}
          className="min-w-0 flex-1 border-0 bg-transparent text-base text-neutral-100 outline-none placeholder:text-neutral-400 md:text-[14.5px] [&::-webkit-search-cancel-button]:hidden"
        />
        {value && (
          <button type="button" aria-label="Clear search" onClick={() => { onChange(''); inputRef.current?.focus() }}
            className="grid size-9 shrink-0 place-items-center rounded-md text-neutral-300 hover:bg-surface-2 hover:text-neutral-100 md:size-7">
            <CloseIcon size={14} />
          </button>
        )}
      </div>
    </div>
  )
}

/** Text with the typed words marked: bold, gold and underlined, so the mark never rests on colour alone. On the current tab's white row (wide screens), the mark keeps the row's own colour. */
export function MarkedText({ value, current = false }: { value: Marked; current?: boolean }) {
  return (
    <>
      {markedParts(value).map((p, i) => p.mark
        ? <mark key={i} className={`bg-transparent font-bold underline decoration-[1.5px] underline-offset-[3px] text-accent ${current ? 'md:text-current' : ''}`}>{p.text}</mark>
        : <span key={i}>{p.text}</span>)}
    </>
  )
}
