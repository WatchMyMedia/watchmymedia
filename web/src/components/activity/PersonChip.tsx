import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { activityUsersQuery } from '../../api/activity'
import { FilterChip } from './Parts'
import { choices } from './choices'

/**
 * Whose it is: everyone's, or one person's. The people are read as it is
 * opened, or at once where an address has chosen one, whose name it then says.
 * `none` is what nobody chosen means, and `without` a person it already covers.
 */
export function PersonChip({ user, none = 'Everyone', without, onPick }: { user: number | undefined; none?: string; without?: number; onPick: (user: number | undefined) => void }) {
  const [opened, setOpened] = useState(false)
  const people = useQuery({ ...activityUsersQuery, enabled: opened || !!user, staleTime: 60_000 })
  const all = (people.data?.items ?? []).filter((u) => u.user.id !== without).map((u): [number, string] => [u.user.id, u.user.name])
  return (
    <FilterChip
      name="Person"
      value={user ? (all.find(([id]) => id === user)?.[1] ?? 'One person') : none}
      set={!!user}
      items={choices<number | undefined>([[undefined, none], ...all], user, onPick)}
      note={people.isError ? 'Couldn’t read the people. Close this and open it again.' : people.data ? undefined : 'Loading…'}
      onOpen={() => {
        setOpened(true)
        if (people.isError) void people.refetch()
      }}
    />
  )
}
