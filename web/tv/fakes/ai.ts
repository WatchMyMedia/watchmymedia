import type { components } from '../../src/api/schema'
import { askAnswer, longRecap, longSceneAnswer, recap, sceneAnswer, status } from '../../src/lib/ai/standIns'
import { FAKE_USER } from './data'
import type { FakeServer } from './server'

// ?fakes=ai: a server at API level 44 with the AI features on, on the
// server's key. Every answer comes after AI_WAIT_MS, past the point where a
// wait says the model is still working, so each wait can be seen: a
// question in the player, Ask in Search and a show's Recap. The answers are
// the tests' stand-ins, with a scene and a story so far written for them;
// everyone in them is made up. There are no pictures: the frame stays empty.
// ?fakes=ailong is the same server with every answer and story so far
// longer than its panel, to read on with ▲ ▼.

type SceneAnswer = components['schemas']['SceneAnswer']
type AskBody = components['schemas']['AskAboutSceneInputBody']

/** How long the fake model takes to answer. */
export const AI_WAIT_MS = 12_000

const later = <T,>(value: () => T) => new Promise<T>((resolve) => setTimeout(() => resolve(value()), AI_WAIT_MS))

const SCENE = 'Maren is checking her father’s logbook against the tide tables when Tobias comes in from the quay. They haven’t been alone since she found the markers moved.'

const PEOPLE: SceneAnswer['people'] = [
  { number: 1, character: 'Maren Voss', actor: 'Ines Calder', description: 'In the yellow oilskin', how: 'Tobias named her a moment ago', alsoIn: [],
    story: 'The harbour pilot. She found two channel markers moved and hasn’t reported it, and is here to work out who was on the water that night.',
    box: { x: 0.22, y: 0.3, width: 0.22, height: 0.46 } },
  { number: 2, character: 'Tobias Voss', actor: 'Okon Bassey', description: 'By the door with the radio', how: 'Named at 22:51', alsoIn: [],
    story: 'Her brother, who signed for a delivery he still won’t explain. He has come to find out what she knows.',
    box: { x: 0.56, y: 0.26, width: 0.18, height: 0.48 } },
]

const HAPPENED = 'Tobias came in from the quay while Maren was checking the logbook. He asked whether she had been out to the channel, and she said only that the tide tables don’t match their father’s notes.'

const STORY = 'Maren Voss came home to pilot ships through a harbour her father ran for thirty years, and found his logbooks don’t match the tide tables. Two seasons on, the dredging company paying for the town’s new quay is the one name in every missing page. Her brother Tobias signed for a delivery he won’t talk about, and the harbourmaster has stopped answering his radio after dark.'
const LAST_TIME = 'Maren found two channel markers moved a boat’s width east, and chose not to report it until she knows who was on the water that night.'

export function registerAI(server: FakeServer, long = false) {
  server.route('GET', '/api/auth/me', () => ({ ...FAKE_USER, ai: status('server') }))

  server.route('POST', '/api/files/:id/questions', ({ params, body }) => {
    const b = body as AskBody
    const frame = `/api/files/${params.id}/frames/${b.positionMs}.jpg`
    return later((): SceneAnswer => long
      ? longSceneAnswer({ question: b.question, positionMs: b.positionMs, frame, ...(b.question === 'who' ? { people: PEOPLE } : {}) })
      : b.question === 'who'
        ? sceneAnswer('answer', { question: 'who', positionMs: b.positionMs, frame, text: SCENE, people: PEOPLE })
        : sceneAnswer('answer', { question: b.question, positionMs: b.positionMs, frame, text: HAPPENED, people: [] }))
  })

  server.route('POST', '/api/ask', () => later(() => askAnswer('results')))

  // A show's recap is made once, on the first Recap, and kept.
  const made = new Set<string>()
  const ready = () => long ? longRecap() : recap('ready', { story: STORY, lastTime: LAST_TIME })
  server.route('GET', '/api/shows/:id/recap', ({ params }) => made.has(params.id) ? ready() : recap('none'))
  server.route('POST', '/api/shows/:id/recap', ({ params }) => later(() => { made.add(params.id); return ready() }))
}
