package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"watchmymedia/server/internal/activity"
)

// The playback statistics are everyone's with the server's part for an
// admin and a person's own for anyone else; the devices are an admin's; and
// which machine made a stream is told to admins only.
func TestPlaybackStatisticsAndDevices(t *testing.T) {
	t.Parallel()
	e := newHistoryEnv(t, activity.Config{Group: true})
	converted := activity.Stream{Mode: "transcode", Quality: "original", Reasons: []string{"client cannot decode hevc video"}}
	p := e.start(1, filmItem(1, "Heat"), 0, converted)
	p.watch(time.Minute).wait(6 * time.Second).watch(10 * time.Second).stop()
	e.after(time.Minute)
	e.start(e.memberID, filmItem(2, "Thief"), 0, converted).watch(time.Minute).stop()
	if _, err := e.conn.ExecContext(t.Context(), `UPDATE plays SET machine = 'den'`); err != nil {
		t.Fatal(err)
	}
	refused := func(c *http.Client, path string, status int) {
		t.Helper()
		if r := doJSON(t, c, http.MethodGet, e.URL+"/api"+path, "", nil); r.StatusCode != status {
			t.Errorf("%s -> %d %s, want %d", path, r.StatusCode, r.Body, status)
		}
	}

	var all, one activity.PlaybackStats
	e.get(e.client, "/stats/playback?days=7", &all)
	if all.Viewings != 2 || all.Troubled != 1 || all.Starts != 2 || *all.StartMs != 1500 || len(all.Days) != 7 || all.Days[6].Peak == nil || len(all.Devices) != 2 ||
		all.Server == nil || all.Server.Peak.Count != 1 || len(all.Server.Machines) != 1 || all.Server.Machines[0] != (activity.MachinePlays{Machine: "den", Plays: 2}) {
		t.Errorf("an admin's = %s", asJSON(t, all))
	}
	// Thirty days when nothing says how many.
	e.get(e.client, "/stats/playback", &one)
	if len(one.Days) != 30 || one.Viewings != 2 {
		t.Errorf("with no period: %d days, %d viewings", len(one.Days), one.Viewings)
	}
	e.get(e.client, fmt.Sprintf("/stats/playback?days=7&user=%d", e.memberID), &one)
	if one.Viewings != 1 || one.Server != nil || one.Days[6].Peak != nil {
		t.Errorf("an admin's of one person = %s", asJSON(t, one))
	}
	// Anyone else gets their own, whoever they ask for.
	for _, path := range []string{"/stats/playback?days=7", "/stats/playback?days=7&user=1"} {
		e.get(e.member, path, &one)
		if one.Viewings != 1 || one.Troubled != 0 || one.Server != nil || one.Days[6].Peak != nil || len(one.Devices) != 1 {
			t.Errorf("a member's %s = %s", path, asJSON(t, one))
		}
	}

	var devices struct{ Items []activity.DeviceEntry }
	e.get(e.client, "/activity/devices", &devices)
	if len(devices.Items) != 2 || devices.Items[0].User.ID != e.memberID || devices.Items[1].Last30Days.Troubled != 1 || devices.Items[1].LastIP != "192.168.1.20" {
		t.Fatalf("devices = %s", asJSON(t, devices))
	}
	var device activity.DeviceDetail
	e.get(e.client, fmt.Sprintf("/activity/devices/%d", devices.Items[1].Device.ID), &device)
	if device.User.ID != 1 || device.Conversions.Plays != 1 || len(device.Conversions.Reasons) != 1 || len(device.Addresses) != 1 || device.Addresses[0].Network != "local" {
		t.Errorf("a device = %s", asJSON(t, device))
	}
	refused(e.client, "/activity/devices/9999", http.StatusNotFound)
	refused(e.member, "/activity/devices", http.StatusForbidden)
	refused(e.member, fmt.Sprintf("/activity/devices/%d", devices.Items[0].Device.ID), http.StatusForbidden)

	var address activity.AddressDetail
	e.get(e.client, "/activity/addresses/192.168.1.20", &address)
	if address.Network != "local" || address.Viewings != 2 || len(address.Seen) != 2 || address.Seen[0].User.ID != e.memberID || address.Seen[1].Device == nil {
		t.Errorf("an address = %s", asJSON(t, address))
	}
	refused(e.client, "/activity/addresses/192.168.1.21", http.StatusNotFound)
	// History narrowed to the address lists the viewings it counted, however the address is written, and a member's are still their own.
	var at activity.Page
	e.get(e.client, "/history?ip=::ffff:192.168.1.20", &at)
	if at.Total != address.Viewings || len(at.Items) != int(address.Viewings) {
		t.Errorf("history at the address = %d viewings, the address counts %d", at.Total, address.Viewings)
	}
	e.get(e.client, "/history?ip=192.168.1.2", &at)
	if at.Total != 0 {
		t.Errorf("an address that only starts the same lists %d viewings", at.Total)
	}
	e.get(e.member, "/history?ip=192.168.1.20", &at)
	for _, r := range at.Items {
		if r.User.ID != e.memberID {
			t.Errorf("a member narrowing by address sees %s's viewing", r.User.Name)
		}
	}
	refused(e.client, "/activity/addresses/2001:db8::1", http.StatusNotFound)
	refused(e.client, "/activity/addresses/nowhere", http.StatusUnprocessableEntity)
	refused(e.member, "/activity/addresses/192.168.1.20", http.StatusForbidden)

	// History by what the waiting was down to: this one's has no known cause.
	var page activity.Page
	for path, want := range map[string]int{"/history?trouble=true": 1, "/history?cause=server": 0, "/history?cause=connection": 0, "/history": 2} {
		if e.get(e.client, path, &page); len(page.Items) != want {
			t.Errorf("%s has %d, want %d", path, len(page.Items), want)
		}
	}
	refused(e.client, "/history?cause=weather", http.StatusUnprocessableEntity)

	// Which machine converted a play is the admin's to know.
	e.get(e.member, "/history", &page)
	var v viewingEvents
	e.get(e.member, fmt.Sprintf("/history/%d", page.Items[0].GroupID), &v)
	if len(v.Items) != 1 || v.Items[0].Detail == nil || v.Items[0].Detail.Machine != "" {
		t.Errorf("a member's viewing = %s", asJSON(t, v.Items))
	}
	e.get(e.client, fmt.Sprintf("/history/%d", page.Items[0].GroupID), &v)
	if len(v.Items) != 1 || v.Items[0].Detail == nil || v.Items[0].Detail.Machine != "den" {
		t.Errorf("an admin's view of it = %s", asJSON(t, v.Items))
	}

	// The cards leave out what a page says it doesn't draw; a library's
	// series and hours are its own.
	var cards activity.Cards
	if e.get(e.client, "/stats/cards?days=7", &cards); len(cards.Recent) != 2 || cards.Peak.All.Count != 1 {
		t.Errorf("cards = %d newest, a peak of %d", len(cards.Recent), cards.Peak.All.Count)
	}
	if e.get(e.client, "/stats/cards?days=7&peak=false&recent=false", &cards); len(cards.Recent) != 0 || cards.Peak.All.Count != 0 || cards.Plays != 2 {
		t.Errorf("cards without them = %d newest, a peak of %d, %d plays", len(cards.Recent), cards.Peak.All.Count, cards.Plays)
	}
	var series activity.Series
	if e.get(e.client, "/stats/series?days=7&library=5", &series); len(series.Buckets) != 7 || len(series.Lines) != 0 {
		t.Errorf("a library nothing was played from = %s", asJSON(t, series))
	}
	var hours activity.Heatmap
	if e.get(e.client, "/stats/heatmap?days=7&by=time&library=5", &hours); hours.Max != 0 {
		t.Errorf("its hours = %s", asJSON(t, hours))
	}
	if e.get(e.client, "/stats/heatmap?days=7&by=time", &hours); hours.Max == 0 {
		t.Error("the hours watched are empty")
	}
}
