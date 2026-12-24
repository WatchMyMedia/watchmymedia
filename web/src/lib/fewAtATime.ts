/**
 * Does one thing to each of a list, a few at a time, and starts no more once
 * one fails: which were done, in the order they finished, and what stopped the
 * rest.
 */
export async function fewAtATime<T>(items: readonly T[], atOnce: number, work: (item: T) => Promise<unknown>): Promise<{ done: T[]; error?: Error }> {
  const waiting = [...items]
  const done: T[] = []
  let error: Error | undefined
  const run = async () => {
    for (let item = waiting.shift(); item !== undefined && !error; item = waiting.shift()) {
      try {
        await work(item)
        done.push(item)
      } catch (e) {
        error ??= e instanceof Error ? e : new Error(String(e))
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(atOnce, items.length) }, run))
  return { done, error }
}
