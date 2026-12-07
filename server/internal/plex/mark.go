package plex

import (
	"context"
	"net/http"
	"net/url"
)

// libraryProvider is the provider Plex keeps people's movie and episode marks
// under.
const libraryProvider = "com.plexapp.plugins.library"

// markPath is the one path the adapter writes to.
const markPath = "/:/scrobble"

// MarkWatched marks one movie or episode played for the person whose server
// credential the client holds, as Mark as played does in Plex's own apps,
// with the method a live server was seen to take. It is what sending a
// watched mark to Plex calls. Plex adds a view each time it is called, so a
// caller sends each mark once.
func (c *Client) MarkWatched(ctx context.Context, ratingKey string) error {
	return c.MarkPlayed(ctx, ratingKey, http.MethodPut)
}

// MarkPlayed is MarkWatched with the method chosen by the caller: Plex's
// reference documents PUT and some clients send GET, and the compatibility
// probe can try either. It is the adapter's only write to watch state. The
// read allowlists still refuse its path, so no read can reach it, and
// nothing here unmarks an item.
func (c *Client) MarkPlayed(ctx context.Context, ratingKey, method string) error {
	if c.token == "" {
		return &Error{Kind: "invalid_input"}
	}
	query := url.Values{"key": {ratingKey}, "identifier": {libraryProvider}}
	if !writeAllowed(method, markPath, query) {
		return &Error{Kind: "invalid_input"}
	}
	_, err := c.send(ctx, method, markPath, query, nil)
	return err
}

// writeAllowed is the writer's allowlist, kept apart from the reads': one
// path, PUT or GET, and exactly two parameters, key a positive whole number
// and identifier the library's provider. Unscrobble, timeline, rating and
// every other path stay refused.
func writeAllowed(method, path string, query url.Values) bool {
	if method != http.MethodPut && method != http.MethodGet {
		return false
	}
	if path != markPath || len(query) != 2 {
		return false
	}
	key, identifier := query["key"], query["identifier"]
	return len(key) == 1 && positiveID(key[0]) && len(identifier) == 1 && identifier[0] == libraryProvider
}
