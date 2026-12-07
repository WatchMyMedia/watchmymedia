package plex

import (
	"context"
	"net/http"
	"net/url"
)

// libraryProvider is the provider Plex keeps people's movie and episode marks
// under.
const libraryProvider = "com.plexapp.plugins.library"

// MarkPlayed marks one movie or episode played for the person whose server
// credential the client holds, as Mark as played does in Plex's own apps. It
// is the adapter's only write to watch state. The read allowlists still refuse
// its path, so no read can reach it, and nothing here unmarks an item. Plex
// adds a view each time it is called, so a caller sends each mark once.
// Plex's reference documents PUT and some clients send GET, so the caller
// chooses between the two until a live server settles it.
func (c *Client) MarkPlayed(ctx context.Context, ratingKey, method string) error {
	if !positiveID(ratingKey) || (method != http.MethodPut && method != http.MethodGet) || c.token == "" {
		return &Error{Kind: "invalid_input"}
	}
	_, err := c.send(ctx, method, "/:/scrobble", url.Values{"key": {ratingKey}, "identifier": {libraryProvider}}, nil)
	return err
}
