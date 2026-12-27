/** A day's numbers without its date, or a column's without its name. */
type Of<D> = Omit<D, 'day'>

/** A chart's columns from the days of a period, oldest first: the days themselves, or their months, each its days put together by `join`. */
export function inBuckets<D extends { day: string }>(days: readonly D[], by: 'day' | 'month', join: (a: Of<D>, b: Of<D>) => Of<D>): ({ bucket: string } & Of<D>)[] {
  const out: ({ bucket: string } & Of<D>)[] = []
  for (const { day, ...of } of days) {
    const bucket = by === 'day' ? day : day.slice(0, 7)
    const last = out[out.length - 1]
    if (last?.bucket === bucket) Object.assign(last, join(last, of))
    else out.push({ bucket, ...of })
  }
  return out
}
