import { Link } from '@tanstack/react-router'
import { personName } from '../../lib/activityWords'
import { episodeLink, itemLink, itemWords, type Linked, type Titled } from '../../lib/titles'
import { useActivityAdmin } from '../../pages/activity/shared'
import { Avatar } from './Avatar'

/**
 * A person beside their initial, linked to their page while they have an
 * account, unless only admins may open it; `plain` leaves the initial out of a
 * narrow line.
 */
export function PersonLink({ person, plain = false, linked = true, className = '' }: { person: { id: number; name: string }; plain?: boolean; linked?: boolean; className?: string }) {
  const body = (
    <>
      <span className={plain ? '@max-[720px]:hidden' : 'inline-flex'}>
        <Avatar name={person.name} />
      </span>
      <span className="truncate">{personName(person)}</span>
    </>
  )
  const box = `inline-flex min-w-0 items-center gap-2 ${className}`
  return linked && person.id ? (
    <Link to="/activity/users/$userId" params={{ userId: String(person.id) }} className={`${box} hover:text-accent`}>
      {body}
    </Link>
  ) : (
    <span className={box}>{body}</span>
  )
}

/** A device by its name, linked to its page for an admin while the server knows it: only they may open it. */
export function DeviceLink({ device, className = '' }: { device?: { id?: number; name: string }; className?: string }) {
  const admin = useActivityAdmin()
  const name = device?.name || 'An unknown device'
  return admin && device?.id ? (
    <Link to="/activity/devices/$deviceId" params={{ deviceId: String(device.id) }} className={`${className} hover:text-accent`}>
      {name}
    </Link>
  ) : (
    <span className={className}>{name}</span>
  )
}

/** A title, linked to its page where it has one: the movie's, or the show's. */
export function TitleLink({ item }: { item: Titled & Linked }) {
  return <ToPage link={itemLink(item)}>{itemWords(item).title}</ToPage>
}

/** The line under a title, linked to the episode's page where it has one. */
export function SubtitleLink({ item }: { item: Titled & Linked }) {
  return <ToPage link={episodeLink(item)}>{itemWords(item).subtitle}</ToPage>
}

function ToPage({ link, children }: { link: ReturnType<typeof itemLink> | ReturnType<typeof episodeLink>; children: string }) {
  return link ? (
    <Link {...link} className="hover:text-accent">
      {children}
    </Link>
  ) : (
    <>{children}</>
  )
}
