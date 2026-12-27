package api

import (
	"net/http"
	"testing"

	"watchmymedia/server/internal/activity"
)

// What was watched of each title names every person, so it is an admin's:
// not a member's, not an admin's who is seeing the server as one, and not
// anyone's who hasn't signed in.
func TestTitlesAreAnAdmins(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	out := http.DefaultClient
	for _, path := range []string{"/stats/titles", "/stats/titles.csv", "/stats/titles/movie/1", "/stats/titles/show/1"} {
		for who, tc := range map[string]struct {
			c      *http.Client
			status int
			header []string
		}{
			"a member":                     {e.member, http.StatusForbidden, nil},
			"an admin seeing it as one":    {e.client, http.StatusForbidden, []string{viewAsHeader, itoa(e.memberID)}},
			"someone who hasn't signed in": {out, http.StatusUnauthorized, nil},
		} {
			if r := doJSON(t, tc.c, http.MethodGet, e.URL+"/api"+path, "", nil, tc.header...); r.StatusCode != tc.status {
				t.Errorf("%s asking for %s -> %d %s, want %d", who, path, r.StatusCode, r.Body, tc.status)
			}
		}
	}
	for path, status := range map[string]int{
		"/stats/titles": http.StatusOK, "/stats/titles.csv": http.StatusOK,
		"/stats/titles?filter=gone": http.StatusUnprocessableEntity, "/stats/titles?sort=weight": http.StatusUnprocessableEntity,
		"/stats/titles?kind=file": http.StatusUnprocessableEntity, "/stats/titles?limit=501": http.StatusUnprocessableEntity,
		"/stats/titles.csv?filter=gone": http.StatusUnprocessableEntity, "/stats/titles/file/1": http.StatusUnprocessableEntity,
	} {
		if r := doJSON(t, e.client, http.MethodGet, e.URL+"/api"+path, "", nil); r.StatusCode != status {
			t.Errorf("%s -> %d %s, want %d", path, r.StatusCode, r.Body, status)
		}
	}
}
