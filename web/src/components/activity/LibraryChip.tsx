import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { librariesQuery } from '../../api/queries'
import { FilterChip } from './Parts'
import { choices } from './choices'

/** Of which library: all of them, or one. They are read as it is opened, or at once where an address has chosen one, as PersonChip's people are. */
export function LibraryChip({ library, onPick }: { library: number | undefined; onPick: (library: number | undefined) => void }) {
  const [opened, setOpened] = useState(false)
  const libraries = useQuery({ ...librariesQuery, enabled: opened || !!library, staleTime: 60_000 })
  const all = (libraries.data?.items ?? []).map((l): [number, string] => [l.id, l.name])
  return (
    <FilterChip
      name="Library"
      value={library ? (all.find(([id]) => id === library)?.[1] ?? 'One library') : 'All'}
      set={!!library}
      items={choices<number | undefined>([[undefined, 'All'], ...all], library, onPick)}
      note={libraries.isError ? 'Couldn’t read the libraries. Close this and open it again.' : libraries.data ? undefined : 'Loading…'}
      onOpen={() => {
        setOpened(true)
        if (libraries.isError) void libraries.refetch()
      }}
    />
  )
}
