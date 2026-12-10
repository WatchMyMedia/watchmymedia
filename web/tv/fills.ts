// What the app calls that Chromium 85, the engine of 2022 Samsung TVs, lacks.
// main.tsx imports this first, so it is in place before any other module runs.
// The build lowers syntax, never the browser's methods: deploy/samsung/bundle.py
// fails a build that uses one newer than Chrome 85 that isn't filled here.

/** `Array.prototype.at` and `String.prototype.at` (Chrome 92): the item at `index`, from the end when negative. */
export function at<T>(this: ArrayLike<T>, index: number): T | undefined {
  const whole = Math.trunc(index) || 0
  const i = whole < 0 ? this.length + whole : whole
  return i < 0 || i >= this.length ? undefined : this[i]
}

/** Adds `at` to the prototypes that lack it; returns the names it filled. */
export function fill(targets: Record<string, object> = { Array: Array.prototype, String: String.prototype }): string[] {
  const filled: string[] = []
  for (const [name, proto] of Object.entries(targets)) {
    if ('at' in proto) continue
    Object.defineProperty(proto, 'at', { value: at, writable: true, configurable: true })
    filled.push(name)
  }
  return filled
}

fill()
