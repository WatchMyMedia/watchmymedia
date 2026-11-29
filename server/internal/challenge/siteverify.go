package challenge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"watchmymedia/server/internal/httpx"
)

// Reply is what Cloudflare's and Google's siteverify answer alike.
type Reply struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
	Hostname   string   `json:"hostname"`
	Action     string   `json:"action"`
}

// Has reports whether the reply carries any of codes.
func (r Reply) Has(codes ...string) bool {
	for _, c := range codes {
		if slices.Contains(r.ErrorCodes, c) {
			return true
		}
	}
	return false
}

// Codes lists the reply's error codes, for the log.
func (r Reply) Codes() string {
	if len(r.ErrorCodes) == 0 {
		return "no error code"
	}
	return strings.Join(r.ErrorCodes, ", ")
}

// errNoResult is a siteverify reply that wasn't one.
var errNoResult = errors.New("siteverify replied with no result")

// Siteverify posts a token's form to a siteverify endpoint, as Cloudflare
// and Google both take it, and decodes the reply. A network error or a 5xx
// is tried once more with the same form. tries is how many requests were
// sent; an error means no answer came, and the provider reports it as
// ErrUnavailable in its own words.
func Siteverify(ctx context.Context, client *http.Client, endpoint string, form url.Values) (res Reply, tries int, err error) {
	body := form.Encode()
	var last error
	for range 2 {
		tries++
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
		if err != nil {
			return Reply{}, tries, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r, err := client.Do(req)
		if err != nil {
			last = err
			if ctx.Err() != nil {
				break
			}
			continue
		}
		b, err := httpx.ReadLimited(r.Body, 64<<10)
		_ = r.Body.Close()
		if err != nil {
			last = fmt.Errorf("siteverify: status %d: %w", r.StatusCode, err)
			continue
		}
		if r.StatusCode >= 500 {
			last = fmt.Errorf("siteverify: status %d", r.StatusCode)
			continue
		}
		if err := json.Unmarshal(b, &res); err != nil {
			return Reply{}, tries, fmt.Errorf("%w (status %d)", errNoResult, r.StatusCode)
		}
		return res, tries, nil
	}
	return Reply{}, tries, last
}
