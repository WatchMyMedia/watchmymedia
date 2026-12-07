package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"watchmymedia/server/internal/plex"
)

var ratingKey = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

// unmarkPlayed takes back a mark the probe has just made, as Mark as unplayed
// does in Plex's own apps, with the credential that made the mark. It lives in
// the probe rather than the adapter, so the adapter keeps its single write.
// Plex then holds no view count or last viewed time for the person, so it only
// follows a mark the probe made.
func unmarkPlayed(ctx context.Context, origin, token string, opts plex.Options, key string) error {
	u, err := url.Parse(origin)
	if err != nil || token == "" || opts.ClientIdentifier == "" || !ratingKey.MatchString(key) {
		return &plex.Error{Kind: "invalid_input"}
	}
	u.Path, u.RawPath = "/:/unscrobble", ""
	u.RawQuery = url.Values{"key": {key}, "identifier": {"com.plexapp.plugins.library"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), nil)
	if err != nil {
		return &plex.Error{Kind: "invalid_request"}
	}
	product := opts.Product
	if product == "" {
		product = "WatchMyMedia compatibility probe"
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Client-Identifier", opts.ClientIdentifier)
	req.Header.Set("X-Plex-Product", product)
	req.Header.Set("X-Plex-Token", token)
	hc := http.Client{Timeout: 15 * time.Second}
	if opts.HTTPClient != nil {
		hc = *opts.HTTPClient
	}
	hc.Jar = nil
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &plex.Error{Kind: "transport"}
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 498:
		return &plex.Error{Kind: "authorization", StatusCode: res.StatusCode}
	case res.StatusCode == 404:
		return &plex.Error{Kind: "unavailable", StatusCode: res.StatusCode}
	default:
		return &plex.Error{Kind: "http", StatusCode: res.StatusCode}
	}
}
