import { Link, useNavigate } from '@tanstack/react-router'
import { possessive } from '../lib/usersSettings'
import { setSeeAs, useSeeAsPerson } from './seeAs'

/**
 * The gold bar across the top while seeing the app as someone: whose view it
 * is, that playing and marking are off, their limits and the way out.
 */
export function SeeAsBar() {
  const navigate = useNavigate()
  const { id, person, missing } = useSeeAsPerson()
  if (!id) return null
  const name = person?.name ?? '…'
  const stop = () => {
    setSeeAs(0)
    void navigate({ href: missing ? '/settings/users' : `/settings/users/${id}` })
  }
  return (
    <div role="status" className="flex flex-wrap items-center gap-x-3.5 gap-y-2 bg-accent px-4 py-2.5 text-sm text-black md:px-7">
      <span className="min-w-0 flex-[1_1_20rem]">
        {missing ? (
          <><b className="font-bold">No one on this server has that address.</b> They may have been deleted.</>
        ) : (
          <><b className="font-bold">You’re seeing WatchMyMedia as {name}.</b> Home, search and every page show only what {name} can watch. Playing and marking are off here.</>
        )}
      </span>
      {!missing && (
        <Link to="/settings/users/$" params={{ _splat: String(id) }} className="inline-flex min-h-[44px] flex-1 items-center justify-center rounded-md border border-black px-3.5 font-medium text-black sm:flex-none">
          {person ? `${possessive(name)} limits` : 'Their limits'}
        </Link>
      )}
      <button type="button" onClick={stop} className="inline-flex min-h-[44px] flex-1 items-center justify-center rounded-md border border-black bg-black px-3.5 font-medium text-neutral-100 sm:flex-none">
        Stop seeing as {person ? name : 'them'}
      </button>
    </div>
  )
}

/** In place of a player while seeing as someone: playing is off. */
export function SeeAsNoPlay() {
  const navigate = useNavigate()
  const { id, person } = useSeeAsPerson()
  const name = person?.name ?? 'them'
  return (
    <div className="grid min-h-screen place-items-center bg-ground p-6">
      <div className="max-w-md rounded-[14px] border border-line-2 bg-surface p-6 text-center">
        <h1 className="text-lg font-semibold">Playing is off while you see the app as {name}</h1>
        <p className="mt-2 text-sm text-neutral-300">Seeing as someone shows what they can reach, and changes nothing of theirs. To play this, stop seeing as {name} first.</p>
        <div className="mt-5 flex flex-wrap justify-center gap-2.5">
          <button type="button" onClick={() => history.back()} className="btn">Back</button>
          <button type="button" onClick={() => { setSeeAs(0); void navigate({ href: `/settings/users/${id}` }) }} className="btn btn-primary">Stop seeing as {name}</button>
        </div>
      </div>
    </div>
  )
}
