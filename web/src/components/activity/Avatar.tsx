/** A person's initial on a burgundy disc. */
export function Avatar({ name, size = 'sm' }: { name: string; size?: 'sm' | 'lg' }) {
  const box = { sm: 'size-[26px] text-[11.5px]', lg: 'size-14 text-xl' }[size]
  return (
    <span aria-hidden="true" className={`inline-grid shrink-0 place-items-center rounded-full bg-brand font-semibold text-white ring-1 ring-inset ring-white/20 ${box}`}>
      {name.charAt(0).toUpperCase()}
    </span>
  )
}
