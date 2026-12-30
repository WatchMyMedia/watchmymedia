import type { ReactNode } from 'react'

/**
 * Words with `**…**` drawn with weight and `` `…` `` drawn as an address or
 * a setting's name, as the words in `src/lib` mark them.
 */
export function Marked({ text }: { text: string }) {
  return (
    <>
      {text.split(/(\*\*[^*]+\*\*|`[^`]+`)/).map((part, i): ReactNode => {
        if (part.startsWith('**')) return <b key={i} className="font-semibold text-neutral-100">{part.slice(2, -2)}</b>
        if (part.startsWith('`')) return <span key={i} className="font-mono text-[.93em] [overflow-wrap:anywhere]">{part.slice(1, -1)}</span>
        return part
      })}
    </>
  )
}
