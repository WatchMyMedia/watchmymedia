import type { FlowStep } from '../flowSteps'
import type { AIKey, AIKeyCheck, AILimit, AIPerson, AIPersonUse, AIShare, AIUse, AIUseRow, MyAI, ServerAI, ServerAIKeyWithModel, TurnOnAIBody } from '../../api/ai'
import { capital, dayOrDateWords, dayWords, dollars, featureName, FEATURE_WORDS, isFeature, millions, monthWords, nameList, ownModelWords, partOfDayWords, providerName, roughDollars, tokens, whenWords, type AIState, type Feature } from './words'

// The words of Settings › You › AI and Settings › Server › AI, from the
// server's replies. Names come from the server (the admin's, the people's,
// the provider's); nothing here names a person of its own.

export type PillWords = { tone: 'ok' | 'warn' | 'now' | 'off'; label: string }

/** You › AI: the pill beside the title. "now" is the gold one. */
export function myPill(state: AIState): PillWords {
  switch (state) {
    case 'own':
      return { tone: 'ok', label: 'Your key' }
    case 'failing':
      return { tone: 'warn', label: 'Your key isn’t working' }
    case 'server':
      return { tone: 'now', label: 'The server’s key' }
    case 'none':
      return { tone: 'off', label: 'Not set up' }
    case 'noaccess':
      return { tone: 'off', label: 'Off for you' }
    default:
      return { tone: 'off', label: 'Off on this server' }
  }
}

const ABOUT = 'Questions about what you are watching, recaps and search in plain words, answered by an AI service of your choosing.'

/** "Robin" or, with no admin to name, "This server’s admin" (`lower` for mid-sentence). */
function adminName(admin: string | undefined, lower = false) {
  return admin || (lower ? 'this server’s admin' : 'This server’s admin')
}

/** You › AI: the line under the title. */
export function myLede(my: Pick<MyAI, 'admin' | 'ownKey'>, state: AIState, now: Date): string {
  const p = providerName(my.ownKey?.provider, my.ownKey?.providerName)
  switch (state) {
    case 'own':
      return `The AI features use your own ${p} key on this server, on every device you sign in on. You pay ${p} for what you ask.`
    case 'failing':
      return `The AI features use your own ${p} key on this server. It stopped working ${my.ownKey?.refusedAt ? dayOrDateWords(my.ownKey.refusedAt, now) : 'recently'}.`
    case 'server':
      return 'The AI features work for you on this server’s key. Add a key of your own and yours is used instead.'
    case 'none':
      return `AI features are on for this server. ${adminName(my.admin)} hasn’t shared the server’s key with you, so they need a key of your own.`
    default:
      return ABOUT
  }
}

/** You › AI, failing: the banner over the page. */
export function myFailingBanner(key: AIKey | undefined, now: Date): { title: string; body: string } {
  const p = providerName(key?.provider, key?.providerName)
  return {
    title: `${p} refused your key${key?.refusedAt ? ` ${partOfDayWords(key.refusedAt, now)}` : ''}`,
    body: `The AI features are off for you until it works. The server’s key is not used in its place, and nothing else changed. A key is refused when it was deleted at ${p} or has run out of credit.`,
  }
}

/** You › AI, off or noaccess: why nothing is here, and who to ask. An admin is told where to turn it on. */
export function keptOutWords(state: 'off' | 'noaccess', admin: string | undefined, isAdmin: boolean): { title: string; body: string } {
  if (state === 'off') {
    if (isAdmin)
      return {
        title: 'AI features are off on this server',
        body: 'Nothing is sent to any AI service from here. As this server’s admin, you can turn them on in Settings › Server › AI. Once they are on, you can add a key of your own on this page.',
      }
    return {
      title: 'AI features are off on this server',
      body: `Nothing is sent to any AI service from here. ${admin ? `${admin}, this server’s admin,` : 'This server’s admin'} can turn them on in Settings › Server › AI. Once they are on, you can add a key of your own on this page.`,
    }
  }
  return {
    title: `${admin || 'An admin'} has turned AI features off for your account`,
    body: `Nothing you do here is sent to any AI service. Ask ${admin ? `${admin}, this server’s admin,` : 'this server’s admin'} if you would like them on.`,
  }
}

export { ABOUT as AI_ABOUT }

/** "Ends in ••••7Q2f · added 2 December · last used today at 8:12 PM", or "refused today at 7:02 AM"; an address first. */
export function keyLine(key: AIKey, now: Date): string {
  const parts: string[] = []
  if (key.address) parts.push(`At ${key.address}`)
  if (key.last4) parts.push(`${key.address ? 'key ends' : 'Ends'} in ••••${key.last4}`)
  parts.push(`added ${dayWords(key.addedAt)}`)
  if (key.state === 'refused' && key.refusedAt) parts.push(`refused ${whenWords(key.refusedAt, now)}`)
  else if (key.lastUsedAt) parts.push(`last used ${whenWords(key.lastUsedAt, now)}`)
  else parts.push('not used yet')
  return capital(parts.join(' · '))
}

/** "Anthropic · Claude Opus 5.5". */
export function keyTitle(key: Pick<AIKey, 'provider' | 'providerName' | 'modelName'>): string {
  return `${capital(providerName(key.provider, key.providerName))} · ${key.modelName}`
}

/** The provider's initial, drawn as the key's badge. */
export function keyBadge(key: Pick<AIKey, 'provider' | 'providerName'>): string {
  return providerName(key.provider, key.providerName).slice(0, 1).toUpperCase()
}

/** You › AI on the server's key: "Your share this month: 18% used. At 100% the features pause for you until 1 January." */
export function shareLine(share: AIShare): string {
  return `Your share this month: ${share.usedPercent}% used. At 100% the features pause for you until ${dayWords(share.until)}.`
}

export function serverKeyCardTitle(admin: string | undefined): string {
  return `This server’s key · ${admin ? `${admin} pays for it` : 'this server’s admin pays for it'}`
}

export function ownKeyInsteadNote(admin: string | undefined): string {
  return `With your own key, your questions are paid for by you, have no share to run out, and ${adminName(admin, true)} no longer sees how much you use.`
}

/** A switch's second line: what it sends, and what never. */
export function sendsLine(sends: string, notSent?: string): string {
  const s = sends.trim().replace(/[.]$/, '')
  const n = notSent?.trim().replace(/[.]$/, '')
  return `Sends ${s}.${n ? ` Never ${n}.` : ''}`
}

/** The You › AI switches in the boards' order, features this page doesn't know left out. */
export function mySwitchOrder<T extends { feature: string }>(switches: readonly T[]): T[] {
  const order: Feature[] = ['ask', 'recap', 'scene', 'tonight']
  return switches.filter((s) => isFeature(s.feature) && order.includes(s.feature)).sort((a, b) => order.indexOf(a.feature as Feature) - order.indexOf(b.feature as Feature))
}

/** The words for a switch's row: its name, where it is, and Tonight's reason for starting off. */
export function mySwitchWords(feature: string): { name: string; where: string; offNote?: string } {
  if (!isFeature(feature)) return { name: feature, where: '' }
  const w = FEATURE_WORDS[feature]
  return { name: w.name, where: w.where, offNote: feature === 'tonight' ? 'It is off to begin with because it sends what you watched.' : undefined }
}

export type UseTableRow = { label: string; times: string; tokens: string; about: string; share?: string }

/** You › AI's "Your use this month": a row a feature, then the month so far. */
export function myUseRows(use: AIUse): { rows: UseTableRow[]; total: UseTableRow } {
  const row = (label: string, r: AIUseRow): UseTableRow => ({ label, times: tokens(r.times), tokens: tokens(r.tokens), about: dollars(r.costUsd) })
  return { rows: use.features.map((r) => row(featureName(r.feature), r)), total: row(`${monthWords(use.month)} so far`, use.total) }
}

export function aboutNote(providerNameWords: string): string {
  return `“About” is worked out from ${providerNameWords}’s listed prices for this model. Your bill at ${providerNameWords} is the real figure, and a spending limit set there is the only hard stop.`
}

/** "Who can see your key", with the admin and the provider named. */
export function whoSeesYourKey(admin: string | undefined, provider: string): string[] {
  return [
    'Nobody sees the key again, not even you. Once saved, this page shows only where it is from and its last four characters.',
    `${admin ? `${admin}, this server’s admin,` : 'This server’s admin'} sees that you use your own key and nothing else: not the provider, the model or how much you use it.`,
    'Only your questions spend it. The server never uses your key for anyone else.',
    'If an admin sets a new password for your account, your key is removed and you add it again.',
    `The server keeps the key so it can make your calls. Whoever runs the computer it is on could reach it, so use a key made for this server, with a spending limit set at ${provider}.`,
  ]
}

/** You › AI's Remove row: what happens after. */
export function removeKeyDetail(serverKey: boolean, admin: string | undefined): string {
  return serverKey
    ? `It is deleted from this server at once. You would then use the server’s key, which ${adminName(admin, true)} lets you use.`
    : 'It is deleted from this server at once. The AI features are then off for you until you add a key again.'
}

/** Remove your key: the dialog's groups. */
export function removeKeyDialog(key: AIKey, serverKey: boolean, admin: string | undefined, server: string): { title: string; lede: string; deleted: string; changes: string; stays: string; untouched: string } {
  const p = providerName(key.provider, key.providerName)
  return {
    title: `Remove your ${p} key?`,
    lede: `The key ${key.last4 ? `ending in ••••${key.last4} ` : ''}is deleted from ${server || 'this server'} at once, on every device.`,
    deleted: 'the key, from this server. It can’t be brought back here; you would paste it again.',
    changes: serverKey
      ? `your questions go back to the server’s key, which ${adminName(admin, true)} lets you use, within your share of it.`
      : 'the AI features are off for you until you add a key again.',
    stays: 'recaps already made, your Tonight picks, and this month’s use totals.',
    untouched: `the key itself at ${p}. Delete it there too if nothing else uses it.`,
  }
}

// Settings › Server › AI

export type ServerAIState = 'off' | 'on' | 'nokey' | 'limit' | 'refused'

/**
 * How the server's AI stands. A key its provider refused, or won't answer on
 * until its account has credit, needs attention: the server doesn't try it
 * again, so everyone on it has no AI features until it is replaced or checked
 * again. The limit comes first where both hold, as it pauses everything on
 * the key, refused or not.
 */
export function serverAIState(s: Pick<ServerAI, 'on' | 'key' | 'limit'>): ServerAIState {
  if (!s.on) return 'off'
  if (!s.key) return 'nokey'
  if (s.limit.reachedAt) return 'limit'
  if (s.key.state === 'refused') return 'refused'
  return 'on'
}

export function serverPill(state: ServerAIState): PillWords {
  return {
    on: { tone: 'ok', label: 'On' },
    nokey: { tone: 'ok', label: 'On · people’s own keys' },
    limit: { tone: 'warn', label: 'On · limit reached' },
    refused: { tone: 'warn', label: 'Needs attention' },
    off: { tone: 'off', label: 'Off' },
  }[state] as PillWords
}

type Who = { serverKey: string[]; ownKey: string[]; none: string[] }

/** Who uses which key: the signed-in admin as "you", first. */
export function whoUsesWhat(people: readonly AIPerson[], me: number | undefined): Who {
  const named = (p: AIPerson) => (p.id === me ? 'you' : p.name)
  const mineFirst = (list: AIPerson[]) => [...list.filter((p) => p.id === me), ...list.filter((p) => p.id !== me)].map(named)
  return {
    serverKey: mineFirst(people.filter((p) => !p.ownKey && p.access === 'server')),
    ownKey: mineFirst(people.filter((p) => p.ownKey && p.access !== 'none')),
    none: mineFirst(people.filter((p) => p.access === 'none')),
  }
}

/** "uses" or "use", "has" or "have", for a list of people that may be "you". */
function verb(names: string[], one: string, many: string) {
  return names.length === 1 && names[0] !== 'you' ? one : many
}

export function serverLede(state: ServerAIState, people: readonly AIPerson[], me: number | undefined): string {
  if (state === 'off')
    return 'Nothing on this server is sent to an AI service. Turned on, it answers questions about what people watch, on a key from Anthropic, OpenAI or Google that you or they enter.'
  if (state === 'limit') return 'On for this server. The server’s key has reached this month’s limit, so its features are paused.'
  if (state === 'refused') return 'On for this server. The server’s key isn’t working, so people who use it have no AI features.'
  const who = whoUsesWhat(people, me)
  if (state === 'nokey') {
    if (!who.ownKey.length) return 'On for this server, with no server key. Nobody has AI features until they add a key of their own.'
    return `On for this server, with no server key. ${capital(nameList(who.ownKey))} ${verb(who.ownKey, 'uses', 'use')} a key of their own; nobody else has AI features yet.`
  }
  const clauses = [
    who.serverKey.length ? `${nameList(who.serverKey)} ${verb(who.serverKey, 'uses', 'use')} the server’s key` : '',
    who.ownKey.length ? `${nameList(who.ownKey)} ${verb(who.ownKey, 'uses', 'use')} a key of their own` : '',
    who.none.length ? `${nameList(who.none)} ${verb(who.none, 'has', 'have')} no AI features` : '',
  ].filter(Boolean)
  if (!clauses.length) return 'On for this server.'
  return `On for this server. ${capital(clauses.length > 1 ? `${clauses.slice(0, -1).join(', ')}, and ${clauses[clauses.length - 1]}` : clauses[0])}.`
}

/** The banner while the server's key is at its limit. */
export function limitBanner(limit: AILimit, people: readonly AIPerson[], me: number | undefined): { title: string; body: string } {
  const who = whoUsesWhat(people, me)
  const own = who.ownKey
  return {
    title: `The server’s key reached its monthly limit${limit.reachedAt ? ` on ${dayWords(limit.reachedAt)}` : ''}`,
    body: [
      `The features are paused until ${dayWords(limit.until)}${who.serverKey.length ? ` for ${nameList(who.serverKey)}, who use${who.serverKey.length === 1 && who.serverKey[0] !== 'you' ? 's' : ''} it` : ''}.`,
      own.length ? `${capital(nameList(own))} ${verb(own, 'uses a key of their own and isn’t', 'use keys of their own and aren’t')} affected.` : '',
      'Nothing was lost.',
    ].filter(Boolean).join(' '),
  }
}

/** Whether the key was refused for want of credit: adding some and checking it again is enough, with no new key. */
export function needsCredit(key: Pick<AIKey, 'refusal'>): boolean {
  return key.refusal === 'no-credit'
}

/** The banner while the server's key is refused, above the page's sections. */
export function refusedBanner(key: Pick<AIKey, 'provider' | 'providerName' | 'refusal'>, people: readonly AIPerson[], me: number | undefined): { title: string; body: string } {
  const who = whoUsesWhat(people, me)
  const own = who.ownKey
  const p = capital(providerName(key.provider, key.providerName))
  const credit = needsCredit(key)
  return {
    title: credit ? `${p} won’t answer on the server’s key until its account has credit` : `${p} refused the server’s key`,
    body: [
      `People who use it have no AI features until ${credit ? 'credit is added there and the key is checked again' : 'it is replaced'}.`,
      who.serverKey.length ? `${capital(nameList(who.serverKey))} ${verb(who.serverKey, 'uses', 'use')} it.` : '',
      own.length ? `${capital(nameList(own))} ${verb(own, 'uses a key of their own and isn’t', 'use keys of their own and aren’t')} affected.` : '',
    ].filter(Boolean).join(' '),
  }
}

export type PersonRowWords = { name: string; pills: { tone: 'ok' | 'now' | 'off'; label: string }[]; detail?: string }

/** One person's row under "Who can use them". */
export function personRow(p: AIPerson, me: number | undefined): PersonRowWords {
  const pills: PersonRowWords['pills'] = []
  if (p.isAdmin) pills.push({ tone: 'off', label: p.id === me ? 'Admin · you' : 'Admin' })
  if (p.ownKey) pills.push({ tone: 'ok', label: 'Uses their own key' })
  if (p.limited) pills.push({ tone: 'now', label: 'Limited' })
  let detail: string | undefined
  if (p.ownKey) detail = 'That is all you can see of it. Their use isn’t counted here.'
  else if (p.share) detail = `Has used ${p.share.usedPercent}% of their share this month.`
  else if (p.limited && p.access === 'none') detail = 'Accounts with limits start with no AI features.'
  else if (p.isAdmin && p.id === me) detail = 'Admins use the server’s key unless they add their own.'
  return { name: p.name, pills, detail }
}

export const ACCESS_CHOICES: readonly { value: AIPerson['access']; label: string }[] = [
  { value: 'server', label: 'The server’s key too' },
  { value: 'own', label: 'Their own key only' },
  { value: 'none', label: 'No AI features' },
]

/** The month's limit choices, in tokens; 0 is none. */
export const LIMIT_CHOICES = [1_000_000, 2_000_000, 5_000_000, 10_000_000, 20_000_000, 50_000_000, 0] as const

export const SHARE_CHOICES = [10, 20, 25, 50, 100] as const

/** "5 million tokens · about $30", priced from what the current limit costs. */
export function limitChoiceWords(choice: number, limit: Pick<AILimit, 'monthlyTokens' | 'monthlyCostUsd'>): string {
  if (choice === 0) return 'No limit'
  const perToken = limit.monthlyTokens > 0 && limit.monthlyCostUsd !== undefined ? limit.monthlyCostUsd / limit.monthlyTokens : undefined
  return `${millions(choice)} tokens${perToken !== undefined ? ` · about ${roughDollars(choice * perToken)}` : ''}`
}

/** What a new monthly limit did, in its row. */
export function limitSaved(choice: number): string {
  return choice === 0 ? 'The server’s key has no monthly limit now.' : `The server’s key can use up to ${millions(choice)} tokens a month.`
}

/** The bar's words: "39% of this month’s limit used", and "1.9 of 5.0 million tokens · about $11.30". */
export function limitUseWords(limit: AILimit): { percent: number; label: string; line: string } {
  if (!limit.monthlyTokens) return { percent: 0, label: 'No monthly limit', line: `${millions(limit.usedTokens, true)} tokens used${limit.usedCostUsd !== undefined ? ` · about ${dollars(limit.usedCostUsd)}` : ''}` }
  const percent = Math.min(100, Math.round((limit.usedTokens / limit.monthlyTokens) * 100))
  const of = limit.monthlyTokens >= 1_000_000
    ? `${(limit.usedTokens / 1_000_000).toFixed(1)} of ${(limit.monthlyTokens / 1_000_000).toFixed(1)} million tokens`
    : `${tokens(limit.usedTokens)} of ${tokens(limit.monthlyTokens)} tokens`
  return {
    percent,
    label: percent >= 100 ? 'All of this month’s limit used' : `${percent}% of this month’s limit used`,
    line: `${of}${limit.usedCostUsd !== undefined ? ` · about ${dollars(limit.usedCostUsd)}` : ''}`,
  }
}

/** The server's use table: an admin's runs apart from the rest of what they asked; a person's share beside their row. */
export function serverUseRows(use: ServerAI['use']): { rows: UseTableRow[]; total: UseTableRow } {
  const row = (label: string, r: AIUseRow, share?: AIShare, runs = false): UseTableRow => ({
    label,
    times: runs ? `${tokens(r.times)} run${r.times === 1 ? '' : 's'}` : tokens(r.times),
    tokens: tokens(r.tokens),
    about: dollars(r.costUsd),
    share: share ? `${share.usedPercent}%` : undefined,
  })
  const rows = use.people.flatMap((p: AIPersonUse) => {
    const name = p.name
    if (!p.runs) return [row(name, p.other, p.share)]
    return [row(`${name} · ${FEATURE_WORDS.match.name}`, p.runs, undefined, true), row(`${name} · everything else`, p.other, p.share)]
  })
  return { rows, total: row(`${monthWords(use.month)} so far`, use.total) }
}

export const SERVER_USE_NOTE = 'Runs you start as an admin don’t count against a share. People who use their own key aren’t listed: their use is theirs to see. “About” comes from the provider’s listed prices; the provider’s own spending limit is the only hard stop.'

/** The server's switches in the boards' order, those this page doesn't know left out. */
export function serverSwitchOrder<T extends { feature: string }>(switches: readonly T[]): T[] {
  const order: Feature[] = ['match', 'explain', 'ask', 'recap', 'scene', 'tonight']
  return switches.filter((s) => isFeature(s.feature)).sort((a, b) => order.indexOf(a.feature as Feature) - order.indexOf(b.feature as Feature))
}

export function serverSwitchWords(feature: string): { name: string; where: string } {
  if (!isFeature(feature)) return { name: feature, where: '' }
  const w = FEATURE_WORDS[feature]
  return { name: w.serverName ?? w.name, where: w.whereServer }
}

/** Turn AI features off: the dialog's groups, from who has what. */
export function turnOffDialog(s: Pick<ServerAI, 'people' | 'key' | 'kept'>, me: number | undefined, server: string): { lede: string; stops: string; stays: string; note: string } {
  const using = s.people.filter((p) => p.access !== 'none' && (p.ownKey || (p.access === 'server' && !!s.key)))
  const names = [...using.filter((p) => p.id === me).map(() => 'you'), ...using.filter((p) => p.id !== me).map((p) => p.name)]
  const owners = s.people.filter((p) => p.ownKey && p.id !== me).map((p) => p.name)
  const keys = [s.key ? 'the server’s key' : '', owners.length ? `${nameList(owners)}’s own key${owners.length === 1 ? '' : 's'}` : s.kept.ownKeys ? 'people’s own keys' : ''].filter(Boolean)
  const recaps = s.kept.recaps ? `${tokens(s.kept.recaps)} recap${s.kept.recaps === 1 ? '' : 's'} already made, and every match you applied.` : 'Every match you applied.'
  return {
    lede: `Nothing more is sent from ${server || 'this server'} to any AI service, starting now.`,
    stops: `Ask, Recap, Questions while you watch and Tonight${names.length ? `, for ${nameList(names)},` : ','} on every device. Find matches and Explain this play leave the admin pages.`,
    stays: `${keys.length ? `${capital(nameList(keys))}, stored and unused. ` : ''}${recaps}`,
    note: `To remove a key as well, use Remove key on the AI page.${owners.length === 1 ? ` ${owners[0]}’s key is ${owners[0]}’s to remove.` : owners.length ? ' People’s own keys are theirs to remove.' : ''}`,
  }
}

export type KeyProblemWords = { title: string; body: string; retry?: 'Check again' | 'Try again' }

/**
 * Why a key wasn't taken, from a check's problem: on a person's own key
 * (`admin` names who to ask when the server is offline), or the server's
 * (`forServer`), where another address has words of its own.
 */
export function keyProblem(check: { problem?: string; provider: string; providerName?: string; detail?: string }, opts: { server?: string; admin?: string; forServer?: boolean }): KeyProblemWords {
  const p = providerName(check.provider, check.providerName)
  const address = check.provider === 'compatible'
  switch (check.problem) {
    case 'refused':
      return {
        title: address ? 'That address refused this key' : `${p} refused this key`,
        body: opts.forServer
          ? `Nothing was saved. Paste it again, or make a new one${address ? '' : ` in ${p}’s console`}.`
          : 'Nothing was saved. It may have been deleted there, or copied with a character missing. Paste it again, or make a new one.',
      }
    case 'no-credit':
      return { title: 'This key has no credit', body: `Nothing was saved. ${p} accepts the key but won’t answer until credit is added to its account. Add some there, then check again.`, retry: 'Check again' }
    case 'unreachable':
      if (address)
        return { title: 'Nothing answered at that address', body: 'Nothing was saved. Check the address is one this server can reach, with its port, and that it speaks the OpenAI format.', retry: 'Try again' }
      return {
        title: `Couldn’t reach ${p} from this server`,
        body: `Nothing was saved. ${opts.server || 'The server'} needs the internet for this. Try again in a minute${opts.forServer ? '.' : `, or ask ${opts.admin || 'this server’s admin'} whether the server is offline.`}`,
        retry: 'Try again',
      }
    default:
      return { title: 'Couldn’t check this key', body: check.detail ? `Nothing was saved. ${ownModelWords(check.detail)}` : 'Nothing was saved. Try again.', retry: 'Try again' }
  }
}

/** Add your key, step 2: what will be saved and what it turns on. */
export function addKeyTurnsOn(switches: readonly { feature: string; on: boolean }[] | undefined): string {
  const order: Feature[] = ['ask', 'recap', 'scene']
  const on = order.filter((f) => switches?.find((s) => s.feature === f)?.on ?? true).map((f) => FEATURE_WORDS[f].name)
  const tonight = switches?.find((s) => s.feature === 'tonight')?.on
  return `${on.length ? `${nameList(on)}.` : 'Nothing until you turn a feature on.'}${tonight ? ' Tonight stays on.' : ' Tonight stays off until you turn it on.'}`
}

/** Add your key: the key is checked first, then a model is chosen and saved. */
export const ADD_KEY_STEPS: readonly FlowStep[] = [
  { key: 'key', label: 'Key' },
  { key: 'model', label: 'Model' },
  { key: 'saved', label: 'Saved' },
]

/** Turn on AI features: what may be sent, whose key, who, then all of it saved at once. */
export const TURN_ON_STEPS: readonly FlowStep[] = [
  { key: 'features', label: 'Features' },
  { key: 'key', label: 'Key' },
  { key: 'people', label: 'People' },
  { key: 'review', label: 'Review', guarded: true },
  { key: 'on', label: 'On' },
]

export const PROVIDERS: readonly { value: 'anthropic' | 'openai' | 'google'; name: string; models: string }[] = [
  { value: 'anthropic', name: 'Anthropic', models: 'Claude models.' },
  { value: 'openai', name: 'OpenAI', models: 'GPT models.' },
  { value: 'google', name: 'Google', models: 'Gemini models.' },
]

/** The last four characters of a pasted key, all a page shows of it. */
export function lastFour(key: string): string {
  return key.trim().slice(-4)
}

const NUMBER_WORDS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten']

/** "Six", for a count that opens a sentence. */
export function countWord(n: number): string {
  return NUMBER_WORDS[n] ?? String(n)
}

/** What Turn on would save, as the Review step and the request read it. */
export type TurnOnDraft = {
  features: string[]
  /** null: no server key. */
  key: { provider: ServerAIKeyWithModel['provider']; key?: string; address?: string; model: string; modelName: string; providerName: string } | null
  ownKeysAllowed: boolean
  access: Record<number, AIPerson['access']>
  limit: { monthlyTokens: number; sharePercent: number }
}

/** The request body for turnOnAI: the key whole, each person whose access the draft changed, the limit with a server key. */
export function turnOnBody(draft: TurnOnDraft, s: Pick<ServerAI, 'people'>): TurnOnAIBody {
  const people = s.people.filter((p) => draft.access[p.id] !== undefined && draft.access[p.id] !== p.access).map((p) => ({ userId: p.id, access: draft.access[p.id] }))
  return {
    features: draft.features,
    ownKeysAllowed: draft.ownKeysAllowed,
    ...(draft.key ? { key: { provider: draft.key.provider, model: draft.key.model, ...(draft.key.key ? { key: draft.key.key } : {}), ...(draft.key.address ? { address: draft.key.address } : {}) } } : {}),
    ...(people.length ? { people } : {}),
    ...(draft.key ? { limit: draft.limit } : {}),
  }
}

/** Who the draft puts where, the admin as "you". */
export function draftWho(draft: TurnOnDraft, people: readonly AIPerson[], me: number | undefined): Who {
  return whoUsesWhat(people.map((p) => ({ ...p, access: draft.access[p.id] ?? p.access, ownKey: draft.ownKeysAllowed && p.ownKey })), me)
}

/** Review: "What you chose". */
export function reviewChoices(draft: TurnOnDraft, s: Pick<ServerAI, 'people' | 'limit'>, me: number | undefined): { label: string; value: string }[] {
  const names = serverSwitchOrder(draft.features.map((feature) => ({ feature }))).map((f) => FEATURE_WORDS[f.feature as Feature].name)
  const who = draftWho(draft, s.people, me)
  const mayAdd = s.people.filter((p) => (draft.access[p.id] ?? p.access) === 'own').map((p) => (p.id === me ? 'you' : p.name))
  const rows = [
    { label: 'Features', value: `${names.length === FEATURES_COUNT ? 'All six. ' : ''}${names.join(', ')}.` },
    {
      label: 'Server’s key',
      value: draft.key
        ? `${capital(draft.key.providerName)} · ${draft.key.modelName}.${draft.key.address ? ` At ${draft.key.address}.` : ''}${draft.key.key ? ` Ends in ••••${lastFour(draft.key.key)}.` : ''}`
        : 'None. People use keys of their own.',
    },
  ]
  if (draft.key) rows.push({ label: 'On the server’s key', value: who.serverKey.length ? `${capital(nameList(who.serverKey))}.` : 'Nobody yet.' })
  rows.push({
    label: 'Own keys',
    value: draft.ownKeysAllowed
      ? `Allowed.${mayAdd.length ? ` ${capital(nameList(mayAdd))} may add one.` : ''}${who.none.length ? ` ${capital(nameList(who.none))} ${verb(who.none, 'has', 'have')} no AI features.` : ''}`
      : `Not allowed.${who.none.length ? ` ${capital(nameList(who.none))} ${verb(who.none, 'has', 'have')} no AI features.` : ''}`,
  })
  if (draft.key) rows.push({ label: 'Limit', value: limitSentence(draft.limit, s.limit) })
  return rows
}

const FEATURES_COUNT = 6

/** "5 million tokens a month, about $30, and 20% of it a person." */
export function limitSentence(limit: { monthlyTokens: number; sharePercent: number }, priced: Pick<AILimit, 'monthlyTokens' | 'monthlyCostUsd'>): string {
  if (!limit.monthlyTokens) return `No monthly limit, and ${limit.sharePercent}% of the month’s use a person.`
  const words = limitChoiceWords(limit.monthlyTokens, priced).split(' · ')
  return `${words[0]} a month${words[1] ? `, ${words[1]}` : ''}, and ${limit.sharePercent}% of it a person.`
}

/** Review: "What happens the moment you turn it on". */
export function reviewHappens(draft: TurnOnDraft, s: Pick<ServerAI, 'people' | 'unmatchedFiles'>, me: number | undefined): string[] {
  const who = draftWho(draft, s.people, me)
  const add = s.people.filter((p) => (draft.access[p.id] ?? p.access) === 'own' && !p.ownKey).map((p) => (p.id === me ? 'you' : p.name))
  const viewer = draft.features.some((f) => f === 'ask' || f === 'recap' || f === 'scene')
  const lines = ['Nothing is sent yet. A feature sends something only when someone asks.']
  if (draft.key && who.serverKey.length && viewer) lines.push(`${capital(nameList(who.serverKey))} see${who.serverKey.length === 1 && who.serverKey[0] !== 'you' ? 's' : ''} the features in search, on show pages and at the top of the player, the next time ${who.serverKey.includes('you') ? 'your' : 'their'} apps open.`)
  if (draft.ownKeysAllowed && add.length) lines.push(`${capital(nameList(add))} see${add.length === 1 && add[0] !== 'you' ? 's' : ''} “Add your key” in Settings › You › AI. Nobody is told by a message.`)
  if (draft.features.includes('match') && s.unmatchedFiles > 0) lines.push(`Unmatched gains “Find matches” for the ${tokens(s.unmatchedFiles)} file${s.unmatchedFiles === 1 ? '' : 's'} waiting in your libraries.`)
  return lines
}

/** What was saved of the server's key: never shown again, unlike an address. */
function savedKeyLine(key: NonNullable<TurnOnDraft['key']>): string {
  if (key.provider !== 'compatible') return `The server’s ${key.providerName} key is saved. No page shows it again.`
  return key.key ? 'The server’s address and its key are saved. No page shows the key again.' : 'The server’s address is saved.'
}

/** On: the finished screen's words. */
export function turnedOnWords(draft: TurnOnDraft, s: Pick<ServerAI, 'people' | 'unmatchedFiles'>, me: number | undefined, server: string): { lede: string; changed: string[]; next: string[] } {
  const who = draftWho(draft, s.people, me)
  const own = s.people.filter((p) => (draft.access[p.id] ?? p.access) === 'own' && p.id !== me).map((p) => p.name)
  const n = draft.features.length
  return {
    lede: `On ${server || 'this server'}, ${draft.key && who.serverKey.length ? `for ${nameList(who.serverKey)} on the server’s key` : 'for people with keys of their own'}. Nothing has been sent yet.`,
    changed: [
      `${countWord(n)} feature${n === 1 ? ' is' : 's are'} on, each with its own switch on the AI page.`,
      ...(draft.key ? [savedKeyLine(draft.key)] : []),
      [draft.ownKeysAllowed && own.length ? `${capital(nameList(own))} can add a key of their own.` : '', who.none.length ? `${capital(nameList(who.none))} ${verb(who.none, 'has', 'have')} no AI features.` : ''].filter(Boolean).join(' '),
    ].filter(Boolean),
    next: [
      ...(draft.features.includes('match') && s.unmatchedFiles > 0 ? [`${tokens(s.unmatchedFiles)} file${s.unmatchedFiles === 1 ? ' is' : 's are'} waiting on Unmatched. Find matches shows what a run would cost before it starts.`] : []),
      ...(draft.key && draft.key.provider !== 'compatible' ? [`Set a spending limit at ${draft.key.providerName} if you haven’t. It is the only hard stop.`] : []),
      ...(draft.features.includes('tonight') ? ['Tonight is each person’s to turn on, in their own Settings › You › AI.'] : []),
    ],
  }
}

export const SERVER_PROVIDERS: readonly { value: ServerAIKeyWithModel['provider']; label: string }[] = [
  { value: 'anthropic', label: 'Anthropic' },
  { value: 'openai', label: 'OpenAI' },
  { value: 'google', label: 'Google' },
  { value: 'compatible', label: 'Another address, for a model you run' },
]

/** The suggested model, else the first. */
export function suggestedModel(models: readonly { id: string; suggested: boolean }[]): string {
  return (models.find((m) => m.suggested) ?? models[0])?.id ?? ''
}

/** A server key being entered: where from, the key or the address, the check's answer and the model chosen. */
export type ServerKeyDraft = { provider: ServerAIKeyWithModel['provider']; key: string; address: string; check: AIKeyCheck | null; model: string }

export const EMPTY_SERVER_KEY: ServerKeyDraft = { provider: 'anthropic', key: '', address: '', check: null, model: '' }

/** Ready to save: the provider took it and a model is chosen. */
export function serverKeyReady(d: ServerKeyDraft): boolean {
  return !!d.check?.ok && !!d.model
}

/** What check and save send: the key when one was pasted, the address only for a model run elsewhere. */
export function serverKeyBody(d: ServerKeyDraft): { provider: ServerKeyDraft['provider']; key?: string; address?: string } {
  return { provider: d.provider, ...(d.key.trim() ? { key: d.key.trim() } : {}), ...(d.provider === 'compatible' ? { address: d.address.trim() } : {}) }
}

/** Turn on AI features while its steps are open: each step's choices and whether it was passed. */
export type TurnOnSteps = {
  features: string[]
  featuresDone: boolean
  keyChoice: 'server' | 'none'
  key: ServerKeyDraft
  keyDone: boolean
  ownKeysAllowed: boolean
  access: TurnOnDraft['access']
  limit: TurnOnDraft['limit']
  peopleDone: boolean
}

/** The steps' starting choices: the server's, as turning on would start them. */
export function startTurnOn(s: Pick<ServerAI, 'features' | 'ownKeysAllowed' | 'people' | 'limit'>): TurnOnSteps {
  return {
    features: serverSwitchOrder(s.features).filter((f) => f.on).map((f) => f.feature),
    featuresDone: false,
    keyChoice: 'server',
    key: EMPTY_SERVER_KEY,
    keyDone: false,
    ownKeysAllowed: s.ownKeysAllowed,
    access: Object.fromEntries(s.people.map((p) => [p.id, p.access])),
    limit: { monthlyTokens: s.limit.monthlyTokens, sharePercent: s.limit.sharePercent },
    peopleDone: false,
  }
}

/** A step passed: once AI is on, every step is. */
export function turnOnStepDone(d: TurnOnSteps | null, on: boolean, step: string): boolean {
  if (on) return true
  if (!d) return false
  return step === 'features' ? d.featuresDone : step === 'key' ? d.keyDone && (d.keyChoice === 'none' || serverKeyReady(d.key)) : step === 'people' ? d.peopleDone : false
}

/** The steps' choices as Review and the request read them. */
export function asTurnOn(d: TurnOnSteps): TurnOnDraft {
  const c = d.key.check
  const model = c?.models.find((m) => m.id === d.key.model)
  return {
    features: d.features,
    key:
      d.keyChoice === 'server' && c?.ok
        ? {
            provider: d.key.provider,
            key: d.key.key.trim() || undefined,
            address: d.key.provider === 'compatible' ? d.key.address.trim() : undefined,
            model: d.key.model,
            modelName: model?.name ?? d.key.model,
            providerName: providerName(c.provider, c.providerName),
          }
        : null,
    ownKeysAllowed: d.ownKeysAllowed,
    access: d.access,
    limit: d.limit,
  }
}
