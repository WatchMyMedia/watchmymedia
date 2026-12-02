/**
 * Time for the engine. `now` is monotonic and times everything that runs on
 * this TV (countdowns, heartbeats, a recording's growth); `wall` is only for
 * comparing with the server's timestamps (a media token's expiry). Tests
 * pass a clock on fake timers.
 */
export interface Clock {
  now(): number
  wall(): number
  setTimeout(run: () => void, ms: number): unknown
  clearTimeout(handle: unknown): void
  setInterval(run: () => void, ms: number): unknown
  clearInterval(handle: unknown): void
}

type Handle = ReturnType<typeof setTimeout>

export const systemClock: Clock = {
  now: () => performance.now(),
  wall: () => Date.now(),
  setTimeout: (run, ms) => setTimeout(run, ms),
  clearTimeout: (handle) => clearTimeout(handle as Handle),
  setInterval: (run, ms) => setInterval(run, ms),
  clearInterval: (handle) => clearInterval(handle as Handle),
}

/** A random ID that works without a secure context, which the packaged app may not be. */
export { randomId } from '../../src/lib/randomId'
