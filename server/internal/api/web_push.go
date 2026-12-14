package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/offline"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/webpush"
)

// Web Push (API level 45): the server tells a browser about new episodes
// of the shows its person follows even while no tab is open, by sending
// through the push service of the browser's maker (Google's, Mozilla's,
// Apple's), with a key pair of its own. No service of ours is in between:
// the push service carries a message encrypted to the browser and sees
// only its size and when it was sent. A browser's subscription existing is
// the switch; there is no setting.

// The limits.
const (
	// maxPushSubscriptions is how many browsers one person may have
	// notifications on in.
	maxPushSubscriptions = 10
	// maxPushLabel is the longest name a browser's subscription keeps.
	maxPushLabel = 60
	// pushCheckEvery is how often the sender looks for arrivals to send.
	// An arrival waits arrivalWait before it counts, so episodes copied
	// in together come as one push.
	pushCheckEvery = time.Minute
	// pushTTL is how long a push service keeps a push for a browser that
	// is offline.
	pushTTL = 24 * time.Hour
	// pushUrgency lets a phone wait for Wi-Fi or power: a new episode can.
	pushUrgency = webpush.UrgencyLow
	// A push service that asked for less, failed or couldn't be reached
	// gets nothing for pushBackoffMin, doubling to pushBackoffMax, or for
	// as long as its Retry-After said; its browsers' cursors stay, so the
	// next push covers what waited.
	pushBackoffMin = time.Minute
	pushBackoffMax = time.Hour
	// pushResolveTimeout bounds looking up a push service's address when
	// a browser subscribes.
	pushResolveTimeout = 5 * time.Second
	// pushTitleMax is where a show's or an episode's title is cut in a
	// push.
	pushTitleMax = 80
)

// WebPushMessage is what a push carries: this JSON, encrypted to the
// browser. It says the show, the episode and where to open the web app,
// and nothing else about the library.
type WebPushMessage struct {
	Type  string `json:"type" enum:"new-episodes" doc:"What the push is about; a service worker ignores a type it doesn't know."`
	Title string `json:"title" doc:"The notification's title: what arrived and the show, as the web's new-episode notices word it (New episode · Severance), or how many episodes arrived for several shows (7 new episodes)."`
	Body  string `json:"body,omitempty" doc:"The episode (S2 E3 · Who Is Alive?), the episodes (S2 E3 to E5, From S2 E1), or for several shows their names (Severance, The Bear and 2 more shows)."`
	Path  string `json:"path" doc:"The web app's path to open: the earliest new episode, or Home for several shows."`
	Tag   string `json:"tag" doc:"The notification's tag, as the web's notices use it, so a later push for the same show replaces the earlier one: new-episodes:<show id>, or new-episodes for several shows."`
}

// WebPushKey is the server's public key, which browsers subscribe with.
type WebPushKey struct {
	PublicKey string `json:"publicKey" doc:"The server's VAPID public key in base64url: pass it to pushManager.subscribe as applicationServerKey. Made on first use, and kept; a server restored from a backup makes a new one, and its browsers subscribe again."`
}

type WebPushKeyOutput struct{ Body WebPushKey }

// WebPushSubscription is a browser the person has notifications on in.
type WebPushSubscription struct {
	ID          string     `json:"id" doc:"What removeWebPushSubscription takes."`
	Label       string     `json:"label" doc:"The browser's name, as it gave it or as its user agent says (Chrome on macOS)."`
	PushService string     `json:"pushService" doc:"The host name of the push service that carries the browser's notifications, such as fcm.googleapis.com."`
	Current     bool       `json:"current" doc:"Made from the sign-in asking: this browser's own."`
	CreatedAt   time.Time  `json:"createdAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty" required:"false" doc:"When a notification last went to it; absent until one has."`
}

type WebPushSubscriptionOutput struct {
	Body WebPushSubscription
}

// WebPushSubscriptionList is the person's browsers.
type WebPushSubscriptionList struct {
	Subscriptions []WebPushSubscription `json:"subscriptions" nullable:"false" doc:"Newest first."`
}

type WebPushSubscriptionListOutput struct{ Body WebPushSubscriptionList }

// WebPushSubscriptionKeys are a browser's keys, as PushSubscription.toJSON()
// gives them.
type WebPushSubscriptionKeys struct {
	P256DH string `json:"p256dh" maxLength:"120" doc:"The browser's P-256 public key, base64url."`
	Auth   string `json:"auth" maxLength:"40" doc:"The browser's authentication secret, base64url."`
}

// NewWebPushSubscription is a browser's PushSubscription.toJSON(), with a
// label.
type NewWebPushSubscription struct {
	Endpoint       string                  `json:"endpoint" maxLength:"2048" doc:"The push service's https address for this browser. It must lead to an address on the internet."`
	ExpirationTime *int64                  `json:"expirationTime,omitempty" required:"false" nullable:"true" doc:"As toJSON() gives it; not used."`
	Keys           WebPushSubscriptionKeys `json:"keys"`
	Label          string                  `json:"label,omitempty" required:"false" maxLength:"60" doc:"A name for the browser; left out, the server names it from its user agent."`
}

type AddWebPushSubscriptionInput struct {
	Body NewWebPushSubscription
}

type WebPushSubscriptionIDInput struct {
	ID string `path:"id" maxLength:"40" doc:"The subscription's id, from listWebPushSubscriptions or addWebPushSubscription."`
}

func registerWebPush(h huma.API, deps Deps) {
	op := func(id, method, path, summary, description string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary, Description: description, Tags: []string{"web-push"}}
	}
	huma.Register(h, op("getWebPushKey", http.MethodGet, "/web-push/key", "The server's Web Push public key",
		"What a browser subscribes with (API level 45). Each push is encrypted to the browser (RFC 8291) and is a JSON object of strings: type (new-episodes; ignore a type you don't know), title (New episode · Severance, or 7 new episodes for several shows), body (S2 E3 · Who Is Alive?, S2 E3 to E5, From S2 E1, or Severance, The Bear and 2 more shows; may be absent), path (the web app's path to open: the earliest new episode, or / for several shows) and tag (new-episodes:<show id>, or new-episodes, so a later push for the same show replaces the earlier notification). A browser gets one push a minute at most, and only for what arrived after it subscribed."),
		func(ctx context.Context, _ *struct{}) (*WebPushKeyOutput, error) {
			if _, err := currentUser(ctx); err != nil {
				return nil, err
			}
			keys, err := deps.WebPush.Keys(ctx)
			if err != nil {
				return nil, err
			}
			return &WebPushKeyOutput{Body: WebPushKey{PublicKey: keys.Public()}}, nil
		})
	huma.Register(h, op("listWebPushSubscriptions", http.MethodGet, "/web-push/subscriptions", "The browsers the signed-in person has notifications on in", ""),
		func(ctx context.Context, _ *struct{}) (*WebPushSubscriptionListOutput, error) {
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			out := &WebPushSubscriptionListOutput{Body: WebPushSubscriptionList{Subscriptions: []WebPushSubscription{}}}
			// The admin's own browsers aren't the person's they see the
			// server as.
			if !personal(ctx) {
				return out, nil
			}
			rows, err := deps.Queries.ListPushSubscriptions(ctx, u.ID)
			if err != nil {
				return nil, err
			}
			session, _ := auth.SessionKeyFrom(ctx)
			for _, r := range rows {
				out.Body.Subscriptions = append(out.Body.Subscriptions, webPushView(r, session))
			}
			return out, nil
		})
	add := op("addWebPushSubscription", http.MethodPost, "/web-push/subscriptions", "Turn new-episode notifications on in this browser",
		fmt.Sprintf("Stores the browser's push subscription, which ends with this sign-in. The push service's address must be https and lead to an address on the internet (422 of problem type push-endpoint otherwise). A browser that subscribes again replaces its subscription. At most %d browsers a person: past that the reply is 409 of problem type push-limit. Episodes that arrive from now on are sent.", maxPushSubscriptions))
	add.DefaultStatus = http.StatusCreated
	huma.Register(h, add, func(ctx context.Context, in *AddWebPushSubscriptionInput) (*WebPushSubscriptionOutput, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		session, ok := auth.SessionKeyFrom(ctx)
		if !ok {
			return nil, huma.Error403Forbidden("notifications are turned on from a signed-in browser")
		}
		if !personal(ctx) {
			return nil, huma.Error403Forbidden("notifications are turned on as yourself, not while seeing the server as someone else")
		}
		endpoint, err := webpush.CheckEndpoint(in.Body.Endpoint)
		if err != nil {
			return nil, problem(http.StatusUnprocessableEntity, pushEndpointType, err.Error())
		}
		if _, _, err := webpush.ParseKey(in.Body.Keys.P256DH, in.Body.Keys.Auth); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if err := deps.WebPush.reachable(ctx, endpoint.Hostname()); err != nil {
			if errors.Is(err, netguard.ErrNotPublic) {
				return nil, problem(http.StatusUnprocessableEntity, pushEndpointType, "the push service's address leads somewhere that isn't on the internet")
			}
			return nil, huma.Error503ServiceUnavailable("the server couldn't look up the push service's address; try again")
		}
		// The key exists before anything is sent with it.
		if _, err := deps.WebPush.Keys(ctx); err != nil {
			return nil, err
		}
		var row db.PushSubscription
		err = deps.Queries.Transaction(ctx, func(q *db.Queries) error {
			if err := q.DeletePushSubscriptionByEndpoint(ctx, in.Body.Endpoint); err != nil {
				return err
			}
			n, err := q.CountPushSubscriptions(ctx, u.ID)
			if err != nil {
				return err
			}
			if n >= maxPushSubscriptions {
				return problem(http.StatusConflict, pushLimitType,
					fmt.Sprintf("notifications are on in %d of your browsers, the most one person may; turn them off in one first", maxPushSubscriptions))
			}
			// The browser hears of what arrives from now on.
			start, err := newEpisodes(ctx, q, u.ID, "", time.Now())
			if err != nil {
				return err
			}
			after, _ := strconv.ParseInt(start.Cursor, 10, 64)
			row, err = q.InsertPushSubscription(ctx, db.InsertPushSubscriptionParams{
				PublicID: offline.NewID(), UserID: u.ID, SessionHash: session, Endpoint: in.Body.Endpoint,
				P256dh: in.Body.Keys.P256DH, Auth: in.Body.Keys.Auth, Label: pushLabel(in.Body.Label, requestFrom(ctx)),
				AfterArrival: after, CreatedAt: db.FormatTime(time.Now()),
			})
			return err
		})
		if err != nil {
			return nil, err
		}
		deps.Log.Info("web push subscription added", "user", u.ID, "subscription", row.PublicID, "push_service", endpoint.Hostname())
		return &WebPushSubscriptionOutput{Body: webPushView(row, session)}, nil
	})
	huma.Register(h, op("removeWebPushSubscription", http.MethodDelete, "/web-push/subscriptions/{id}", "Turn notifications off in a browser",
		"Removes one of the signed-in person's subscriptions; one that isn't there is already off."),
		func(ctx context.Context, in *WebPushSubscriptionIDInput) (*struct{}, error) {
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			if n, err := deps.Queries.DeletePushSubscription(ctx, db.DeletePushSubscriptionParams{UserID: u.ID, PublicID: in.ID}); err != nil {
				return nil, err
			} else if n > 0 {
				deps.Log.Info("web push subscription removed", "user", u.ID, "subscription", in.ID)
			}
			return nil, nil
		})
}

func webPushView(r db.PushSubscription, session string) WebPushSubscription {
	v := WebPushSubscription{ID: r.PublicID, Label: r.Label, PushService: pushHost(r.Endpoint), Current: session != "" && r.SessionHash == session,
		CreatedAt: db.ParseTime(r.CreatedAt)}
	if r.LastUsedAt != nil {
		t := db.ParseTime(*r.LastUsedAt)
		v.LastUsedAt = &t
	}
	return v
}

// pushHost is a push service address's host, which is what the server
// says or logs of it: the rest is a capability.
func pushHost(endpoint string) string {
	if u, err := url.Parse(endpoint); err == nil {
		return u.Hostname()
	}
	return ""
}

// pushLabel is the name a browser's subscription keeps: the one it gave,
// else its user agent's.
func pushLabel(given string, r *http.Request) string {
	label := strings.Join(strings.Fields(given), " ")
	if label == "" {
		label = clientDevice(r, nil).Name
	}
	return cutTitle(label, maxPushLabel)
}

// cutTitle cuts s at n characters, with an ellipsis.
func cutTitle(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}

// WebPushOptions build a WebPush.
type WebPushOptions struct {
	Queries  *db.Queries
	Settings *settings.Store
	Access   *access.Service
	Log      *slog.Logger
	// Allow is the check on each address a push service resolves to:
	// netguard.Public when nil. Lookup resolves a push service's name when
	// a browser subscribes. TLS is the push services' TLS configuration
	// (the system's roots when nil). Now is the clock. Tests set them.
	Allow  func(netip.Addr) bool
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	TLS    *tls.Config
	Now    func() time.Time
}

// WebPush holds the server's VAPID keys, checks browsers' subscriptions
// and sends what arrives for followed shows (Run).
type WebPush struct {
	q        *db.Queries
	settings *settings.Store
	access   *access.Service
	log      *slog.Logger
	allow    func(netip.Addr) bool
	lookup   func(ctx context.Context, host string) ([]netip.Addr, error)
	tls      *tls.Config
	now      func() time.Time

	mu      sync.Mutex
	keys    *webpush.Keys
	client  *webpush.Client
	waiting map[string]pushWait
}

// pushWait is a push service the sender leaves alone until until.
type pushWait struct {
	until time.Time
	step  time.Duration
}

// NewWebPush makes the Web Push service; Run sends.
func NewWebPush(o WebPushOptions) *WebPush {
	p := &WebPush{q: o.Queries, settings: o.Settings, access: o.Access, log: o.Log, allow: o.Allow, lookup: o.Lookup, tls: o.TLS, now: o.Now,
		waiting: map[string]pushWait{}}
	if p.log == nil {
		p.log = slog.Default()
	}
	if p.allow == nil {
		p.allow = netguard.Public
	}
	if p.lookup == nil {
		p.lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	if p.now == nil {
		p.now = time.Now
	}
	return p
}

// Keys are the server's VAPID keys, made and stored the first time they
// are needed. The private key is kept in settings with the server's other
// keys and never leaves it but to sign.
func (p *WebPush) Keys(ctx context.Context) (*webpush.Keys, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.keys != nil {
		return p.keys, nil
	}
	stored, err := p.settings.Get(ctx, settings.KeyWebPushKey, "")
	if err != nil {
		return nil, err
	}
	if stored != "" {
		if keys, err := webpush.ParseKeys(stored); err == nil {
			p.keys = keys
			return keys, nil
		}
		p.log.Warn("the stored Web Push key is unreadable; making a new one, and browsers will need to turn notifications on again")
	}
	keys, err := webpush.NewKeys()
	if err != nil {
		return nil, err
	}
	if err := p.settings.Set(ctx, settings.KeyWebPushKey, keys.Stored()); err != nil {
		return nil, fmt.Errorf("store the Web Push key: %w", err)
	}
	p.log.Info("made the server's Web Push key", "public_key", keys.Public())
	p.keys = keys
	return keys, nil
}

func (p *WebPush) sender(ctx context.Context) (*webpush.Client, error) {
	keys, err := p.Keys(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client == nil {
		p.client = webpush.NewClient(keys, webpush.NewHTTPClient(p.allow, p.tls))
	}
	return p.client, nil
}

// reachable says whether a push service's host leads to addresses on the
// internet: every address it resolves to has to (netguard.ErrNotPublic
// when one doesn't). Each push checks again as it connects, so a name that
// later resolves into the home network is refused then too.
func (p *WebPush) reachable(ctx context.Context, host string) error {
	if a, err := netip.ParseAddr(host); err == nil {
		if !p.allow(a) {
			return netguard.ErrNotPublic
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, pushResolveTimeout)
	defer cancel()
	addrs, err := p.lookup(ctx, host)
	if err != nil {
		return err
	}
	if len(addrs) == 0 {
		return errors.New("no address")
	}
	for _, a := range addrs {
		if !p.allow(a) {
			return netguard.ErrNotPublic
		}
	}
	return nil
}

// Run sends new episodes to the browsers that have notifications on, every
// pushCheckEvery, until ctx ends.
func (p *WebPush) Run(ctx context.Context) {
	t := time.NewTicker(pushCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.check(ctx)
		}
	}
}

// check sends each browser what arrived since its cursor, as the person's
// new-episodes feed lists it for them: one push a browser at most. A
// browser's cursor moves on when its push was taken, refused or there was
// nothing to send; while its push service is left alone it stays, and the
// next push covers what waited. Nothing is tried twice in one check.
func (p *WebPush) check(ctx context.Context) {
	now := p.now()
	subs, err := p.q.ListPushSubscribers(ctx, db.FormatTime(now))
	if err != nil {
		if ctx.Err() == nil {
			p.log.Warn("could not list browsers for new-episode notifications", "err", err)
		}
		return
	}
	if len(subs) == 0 {
		return
	}
	client, err := p.sender(ctx)
	if err != nil {
		p.log.Warn("could not make the Web Push sender", "err", err)
		return
	}
	for start := 0; start < len(subs); {
		end := start + 1
		for end < len(subs) && subs[end].UserID == subs[start].UserID {
			end++
		}
		p.sendTo(ctx, client, subs[start:end], now)
		start = end
	}
}

// sendTo sends one person's browsers what arrived for them, seen as they
// see the library: their limits apply as they do to the feed in the apps.
func (p *WebPush) sendTo(ctx context.Context, client *webpush.Client, subs []db.ListPushSubscribersRow, now time.Time) {
	userID, admin := subs[0].UserID, subs[0].IsAdmin == 1
	// Without the limits to hand, only those they never apply to hear.
	if p.access == nil && !admin {
		return
	}
	viewer, err := p.access.For(ctx, userID, admin)
	if err != nil {
		p.log.Warn("could not read what a person can see; their notifications wait", "user", userID, "err", err)
		return
	}
	seen := access.WithViewer(ctx, viewer)
	feeds := map[int64]NewEpisodes{}
	for _, s := range subs {
		if ctx.Err() != nil {
			return
		}
		host := pushHost(s.Endpoint)
		if p.leftAlone(host, now) {
			continue
		}
		feed, ok := feeds[s.AfterArrival]
		if !ok {
			if feed, err = newEpisodes(seen, p.q, userID, strconv.FormatInt(s.AfterArrival, 10), now); err != nil {
				p.log.Warn("could not read new episodes for notifications", "user", userID, "err", err)
				return
			}
			feeds[s.AfterArrival] = feed
		}
		next, _ := strconv.ParseInt(feed.Cursor, 10, 64)
		if len(feed.Shows) == 0 {
			if next != s.AfterArrival {
				p.advance(ctx, s.ID, next, nil)
			}
			continue
		}
		pub, secret, err := webpush.ParseKey(s.P256dh, s.Auth)
		if err != nil {
			p.remove(ctx, s, "its keys are unreadable")
			continue
		}
		body, err := json.Marshal(pushMessage(feed.Shows))
		if err != nil {
			return
		}
		r, err := client.Send(ctx, webpush.Subscription{Endpoint: s.Endpoint, P256DH: pub, Auth: secret},
			webpush.Message{Body: body, TTL: pushTTL, Urgency: pushUrgency})
		switch {
		case errors.Is(err, netguard.ErrNotPublic):
			p.remove(ctx, s, "its push service now leads somewhere that isn't on the internet")
		case err == nil && r.Outcome == webpush.Delivered:
			p.heard(host)
			used := db.FormatTime(now)
			p.advance(ctx, s.ID, next, &used)
		case err == nil && r.Outcome == webpush.Gone:
			p.remove(ctx, s, "its push service says it has gone")
		case r.Outcome == webpush.Busy:
			wait := p.leave(host, r.RetryAfter, now)
			p.log.Warn("a push service didn't take a notification; trying it again later", "push_service", host, "status", r.Status,
				"wait", wait.Round(time.Second), "err", err)
		default:
			p.advance(ctx, s.ID, next, nil)
			p.log.Warn("a push service refused a notification", "push_service", host, "status", r.Status, "err", err)
		}
	}
}

func (p *WebPush) advance(ctx context.Context, id, after int64, used *string) {
	if err := p.q.AdvancePushSubscription(ctx, db.AdvancePushSubscriptionParams{AfterArrival: after, UsedAt: used, ID: id}); err != nil && ctx.Err() == nil {
		p.log.Warn("could not move a browser's notification cursor", "err", err)
	}
}

func (p *WebPush) remove(ctx context.Context, s db.ListPushSubscribersRow, why string) {
	if err := p.q.DeletePushSubscriptionByID(ctx, s.ID); err != nil {
		if ctx.Err() == nil {
			p.log.Warn("could not remove a browser's notifications", "err", err)
		}
		return
	}
	p.log.Info("removed a browser's new-episode notifications: "+why, "user", s.UserID, "push_service", pushHost(s.Endpoint))
}

// leftAlone says whether the sender is waiting on host.
func (p *WebPush) leftAlone(host string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.waiting[host].until)
}

// leave waits on host for its Retry-After, else for the next step of the
// backoff, and returns how long.
func (p *WebPush) leave(host string, retryAfter time.Duration, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	step := pushBackoffMin
	if w, ok := p.waiting[host]; ok && w.step > 0 {
		step = min(w.step*2, pushBackoffMax)
	}
	wait := step
	if retryAfter > 0 {
		wait = retryAfter
	}
	p.waiting[host] = pushWait{until: now.Add(wait), step: step}
	return wait
}

// heard ends the backoff of a push service that took a push.
func (p *WebPush) heard(host string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.waiting, host)
}

// pushMessage words one check's new episodes: one show's as the web's
// notice for it, several shows' as how many arrived and whose.
func pushMessage(groups []NewEpisodeGroup) WebPushMessage {
	if len(groups) == 1 {
		return showPush(groups[0])
	}
	total := 0
	names := make([]string, 0, 2)
	for _, g := range groups {
		total += g.Count
		if len(names) < 2 {
			names = append(names, cutTitle(g.Show.Title, pushTitleMax))
		}
	}
	body := names[0] + " and " + names[1]
	if more := len(groups) - 2; more == 1 {
		body = names[0] + ", " + names[1] + " and 1 more show"
	} else if more > 1 {
		body = fmt.Sprintf("%s, %s and %d more shows", names[0], names[1], more)
	}
	return WebPushMessage{Type: "new-episodes", Title: fmt.Sprintf("%d new episodes", total), Body: body, Path: "/", Tag: "new-episodes"}
}

// showPush is one show's new episodes, worded as the web's notice for them
// is (groupNotice in web/src/lib/newEpisodes.ts), opening the earliest.
func showPush(g NewEpisodeGroup) WebPushMessage {
	heading := "New episode"
	if g.Count > 1 {
		heading = fmt.Sprintf("%d new episodes", g.Count)
	}
	line := pushCode(g.Open.Season, g.Open.Number)
	if n := len(g.Episodes); n > 0 {
		first, last := g.Episodes[0], g.Episodes[n-1]
		switch {
		case g.Count > 1 && g.Count > n:
			line = "From " + pushCode(first.Season, first.Number)
		case first.Season == last.Season && first.Number == last.Number:
			line = pushCode(first.Season, first.Number)
			if first.Title != "" {
				line += " · " + cutTitle(first.Title, pushTitleMax)
			}
		case first.Season == last.Season:
			line = fmt.Sprintf("%s to E%d", pushCode(first.Season, first.Number), last.Number)
		default:
			line = pushCode(first.Season, first.Number) + " to " + pushCode(last.Season, last.Number)
		}
	}
	return WebPushMessage{Type: "new-episodes", Title: heading + " · " + cutTitle(g.Show.Title, pushTitleMax), Body: line,
		Path: fmt.Sprintf("/shows/%d/seasons/%d/episodes/%d", g.Show.ID, g.Open.Season, g.Open.EpisodeID),
		Tag:  fmt.Sprintf("new-episodes:%d", g.Show.ID)}
}

// pushCode is "S3 E7", as the web words an episode.
func pushCode(season, number int64) string { return fmt.Sprintf("S%d E%d", season, number) }
