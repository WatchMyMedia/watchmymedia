/**
 * A part of the page's code loaded on first use. A load that fails (the
 * network dropped, or a new version of the server replaced the file) is
 * tried again by the next call, instead of failing for good; a load in
 * flight is shared, and one that finished is kept. Each caller handles its
 * own failure: nothing here is left unhandled.
 */
export function lazyLoad<T>(load: () => Promise<T>): () => Promise<T> {
  let loading: Promise<T> | null = null
  return () => {
    if (!loading) {
      const attempt = load()
      loading = attempt
      attempt.catch(() => { if (loading === attempt) loading = null })
    }
    return loading
  }
}
