import { Fragment, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { currentNotesOf } from '../../../api/features'
import { serverQuery } from '../../../api/queries'
import { updateStatusQuery } from '../../../api/settings'
import { Button, HubPage, LoadingRows, Message } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import { plainVersion } from '../../../lib/featuresSeen'
import { noteBlocks, type NoteText } from '../../../lib/releaseNotes'
import { settingsCrumbs, settingsHref } from '../../../lib/settingsRoutes'

const EARLIER = 'https://github.com/WatchMyMedia/watchmymedia/releases'

function Text({ parts }: { parts: readonly NoteText[] }) {
  return (
    <>
      {parts.map((p, i) => {
        const said: ReactNode = p.em ? <em>{p.text}</em> : p.text
        const words: ReactNode = p.strong ? <b className="font-semibold text-neutral-100">{said}</b> : said
        return p.href
          ? <a key={i} href={p.href} target="_blank" rel="noreferrer" className="text-neutral-100 underline">{words}</a>
          : <Fragment key={i}>{words}</Fragment>
      })}
    </>
  )
}

/**
 * The running version's notes, as the server carries them: headings,
 * paragraphs, lists and links, never the Markdown's own HTML.
 */
export function WhatsNew() {
  const go = useGo()
  const server = useQuery(serverQuery)
  const updates = useQuery(updateStatusQuery)
  const version = server.data?.version ? plainVersion(server.data.version) : ''
  const title = version ? `What’s new in ${version}` : 'What’s new'
  const crumbs = settingsCrumbs('features', { label: title })
  const notes = currentNotesOf(updates.data)
  return (
    <HubPage crumbs={crumbs} title={title} lede={version ? `This server is on ${version}.` : undefined}>
      {updates.isPending ? <LoadingRows rows={2} /> : updates.isError ? (
        <Message tone="err" title="Couldn’t load the notes" actions={<Button small onClick={() => void updates.refetch()}>Try again</Button>}>The server didn’t answer.</Message>
      ) : notes ? (
        <article className="max-w-2xl space-y-3 text-[14.5px] leading-relaxed text-neutral-300">
          {noteBlocks(notes).map((b, i) => {
            if (b.kind === 'heading') return <h3 key={i} className="pt-2 text-base font-semibold text-neutral-100"><Text parts={b.text} /></h3>
            if (b.kind === 'list') {
              const items = b.items.map((item, j) => <li key={j}><Text parts={item} /></li>)
              return b.ordered
                ? <ol key={i} className="list-decimal space-y-1.5 pl-5 marker:text-neutral-500">{items}</ol>
                : <ul key={i} className="list-disc space-y-1.5 pl-5 marker:text-neutral-500">{items}</ul>
            }
            return <p key={i}><Text parts={b.text} /></p>
          })}
        </article>
      ) : (
        <Message title="No notes for this build">A build that isn’t a release carries no notes. Each release’s notes are on GitHub.</Message>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Button variant="primary" className="w-full sm:w-auto" onClick={() => go(settingsHref('features'))}>Back to Setup &amp; features</Button>
        <a href={EARLIER} target="_blank" rel="noreferrer" className="inline-flex min-h-[44px] items-center text-sm text-neutral-200 underline hover:text-neutral-100">Earlier versions, on GitHub</a>
      </div>
      {notes && <p className="text-[13px] text-neutral-500">These notes came with the server, so they are here without the internet.</p>}
    </HubPage>
  )
}
