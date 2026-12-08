package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStallWatchedRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, Prefix + "/playback/abc/seg00012.m4s", true},
		{http.MethodGet, Prefix + "/playback/abc/v00012.m4s", true},
		{http.MethodGet, Prefix + "/playback/abc/index.m3u8", true},
		{http.MethodGet, Prefix + "/playback/abc/sub-s2-00003.vtt", true},
		{http.MethodGet, Prefix + "/live-tv/sessions/abc/hls/seg00004.m4s", true},
		{http.MethodGet, Prefix + "/live-tv/sessions/abc/hls/index.m3u8", true},
		{http.MethodHead, Prefix + "/playback/abc/seg00012.m4s", false},
		{http.MethodDelete, Prefix + "/playback/abc", false},
		// Players stop reading a direct stream when their buffer is full.
		{http.MethodGet, Prefix + "/files/12/stream", false},
		{http.MethodGet, Prefix + "/offline/abc/stream", false},
		{http.MethodGet, Prefix + "/offline/abc/hls/seg00001.m4s", false},
		{http.MethodGet, Prefix + "/home", false},
		{http.MethodGet, Prefix + "/images/w342/poster.jpg", false},
	} {
		r := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil)
		if got := stallWatched(r); got != tc.want {
			t.Errorf("%s %s: watched = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}
