package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/settings"
)

// What Settings keeps for setting the server up and for Setup & features:
// the household's languages, the basics an admin put away for now, and
// what setup was told about watching away from home. The page's catalog
// and every state it shows are the web app's; the server keeps only what
// all of an admin's browsers, and every admin, have to agree on.

// HouseholdLanguages are the languages of everyone who has chosen none of
// their own.
type HouseholdLanguages struct {
	Audio     []string `json:"audio" nullable:"false" doc:"Audio languages, BCP 47, in order: a person who has saved no audio languages of their own plays with these. Empty while none are kept."`
	Subtitles []string `json:"subtitles" nullable:"false" doc:"Subtitle languages, BCP 47, in order: a person who has saved no subtitle languages of their own plays with these, and the subtitle search's own languages start from them until an admin sets those. Empty while none are kept."`
	People    *int64   `json:"people,omitempty" required:"false" doc:"How many accounts the server has. Absent when they couldn't be counted."`
	Following *int64   `json:"following,omitempty" required:"false" doc:"How many of those accounts have no language list of their own, audio or subtitles, and so play with these: someone with a list of either kind isn't counted. A list saved empty counts as none. Absent when they couldn't be counted."`
}

// HouseholdLanguagesUpdate replaces the lists that are sent.
type HouseholdLanguagesUpdate struct {
	Audio     *[]string `json:"audio,omitempty" required:"false" maxItems:"16" doc:"Ordered BCP 47 languages, replacing the kept list; an empty list clears it. Omit to keep."`
	Subtitles *[]string `json:"subtitles,omitempty" required:"false" maxItems:"16" doc:"Ordered BCP 47 languages, replacing the kept list; an empty list clears it. Omit to keep."`
}

// PutAwayUpdate puts basics away and takes them back, so that two admins
// never overwrite each other's.
type PutAwayUpdate struct {
	Add    []string `json:"add,omitempty" required:"false" maxItems:"32" doc:"Ids to put away. Each is lower-case letters, digits, - and :, starting with a letter or a digit, at most 64 long."`
	Remove []string `json:"remove,omitempty" required:"false" maxItems:"32" doc:"Ids to take back; one that isn't put away is no error."`
}

// AwaySettings is what setup was told about watching away from home, and
// whether that still holds.
type AwaySettings struct {
	Answer             string `json:"answer" enum:",home,away" doc:"What setup was told: home (only at home for now) or away (away from home too); empty before it was asked."`
	ReachedFromOutside bool   `json:"reachedFromOutside" doc:"A sign-in or a play in the last 30 days came from the internet, as Activity names a network: not at home and not on the tailnet. Only an address the server knows counts: a sign-in or a play whose address it couldn't learn, as through a proxy that names no client, isn't from the internet here, though Activity lists such a play as remote."`
}

// outsideDays is how far back reachedFromOutside looks.
const outsideDays = 30

// householdLanguagesUpdate checks the lists an update sends, before anything
// in the request is saved, and returns them as they will be kept.
func householdLanguagesUpdate(u *HouseholdLanguagesUpdate) (audio, subtitles *[]string, err error) {
	if u == nil {
		return nil, nil, nil
	}
	if u.Audio != nil {
		langs, err := canonicalLanguages(*u.Audio, "audio")
		if err != nil {
			return nil, nil, err
		}
		audio = &langs
	}
	if u.Subtitles != nil {
		langs, err := canonicalLanguages(*u.Subtitles, "subtitle")
		if err != nil {
			return nil, nil, err
		}
		subtitles = &langs
	}
	return audio, subtitles, nil
}

func saveHouseholdLanguages(ctx context.Context, deps Deps, audio, subtitles *[]string) error {
	if audio != nil {
		if err := deps.Settings.SetHouseholdLanguages(ctx, settings.KeyHouseholdAudioLanguages, *audio); err != nil {
			return err
		}
	}
	if subtitles != nil {
		if err := deps.Settings.SetHouseholdLanguages(ctx, settings.KeyHouseholdSubtitleLanguages, *subtitles); err != nil {
			return err
		}
	}
	return nil
}

// checkPutAway refuses an update's ids that aren't ids, before anything in
// the request is saved.
func checkPutAway(u *PutAwayUpdate) error {
	if u == nil {
		return nil
	}
	if err := settings.CheckPutAway(append(append([]string{}, u.Add...), u.Remove...)); err != nil {
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return nil
}

func savePutAway(ctx context.Context, deps Deps, u PutAwayUpdate) error {
	if _, err := deps.Settings.ChangePutAway(ctx, u.Add, u.Remove); errors.Is(err, settings.ErrPutAway) {
		return huma.Error422UnprocessableEntity(err.Error())
	} else if err != nil {
		return err
	}
	return nil
}

// setupSettings fills in what Settings keeps for setup and Setup & features.
func setupSettings(ctx context.Context, deps Deps, s *Settings) {
	if deps.Settings == nil {
		return
	}
	audio, subs, err := deps.Settings.HouseholdLanguages(ctx)
	if err != nil {
		deps.Log.WarnContext(ctx, "could not read the household's languages", "err", err)
	} else {
		s.HouseholdLanguages = &HouseholdLanguages{Audio: audio, Subtitles: subs}
		if deps.Queries != nil {
			if n, err := deps.Queries.CountLanguageFollowers(ctx); err != nil {
				deps.Log.WarnContext(ctx, "could not count who plays with the household's languages", "err", err)
			} else {
				s.HouseholdLanguages.People, s.HouseholdLanguages.Following = &n.People, &n.OnHousehold
			}
		}
	}
	if s.SetupPutAway, err = deps.Settings.PutAway(ctx); err != nil {
		deps.Log.WarnContext(ctx, "could not read the basics put away", "err", err)
		s.SetupPutAway = []string{}
	}
	s.Away = &AwaySettings{Answer: deps.Settings.AwayAnswer(ctx), ReachedFromOutside: reachedFromOutside(ctx, deps)}
}

// reachedFromOutside is whether a sign-in or a play in the last 30 days
// came from the internet. Sign-ins are each session's last address, as
// kept with it, used in that time; plays are Activity's. A failed read
// counts as no, and is logged.
func reachedFromOutside(ctx context.Context, deps Deps) bool {
	if deps.Queries != nil {
		since := time.Now().Add(-outsideDays * 24 * time.Hour)
		addrs, err := deps.Queries.ListSignInAddressesSince(ctx, db.FormatTime(since))
		if err != nil {
			deps.Log.WarnContext(ctx, "could not read where sign-ins came from", "err", err)
		}
		for _, a := range addrs {
			if ip, err := netip.ParseAddr(a); err == nil && netguard.Classify(ip) == netguard.NetRemote {
				return true
			}
		}
	}
	if deps.Activity != nil {
		found, err := deps.Activity.PlayedFromOutside(ctx, outsideDays)
		if err != nil {
			deps.Log.WarnContext(ctx, "could not read where plays came from", "err", err)
		}
		return found
	}
	return false
}

// MarkFeaturesSeenInput says what an admin has now seen.
type MarkFeaturesSeenInput struct {
	Body struct {
		Page       bool `json:"page,omitempty" required:"false" doc:"Setup & features was opened: what the server's version has is seen."`
		Strip      bool `json:"strip,omitempty" required:"false" doc:"Home's note of new features was put away."`
		SetupStrip bool `json:"setupStrip,omitempty" required:"false" doc:"Home's steps of setup left to do were put away."`
	}
}

// featuresSeenFor is what u has seen of the features, for an admin; nil
// for a member, and when it can't be read.
func featuresSeenFor(ctx context.Context, deps Deps, u auth.User) *auth.FeaturesSeen {
	if !u.IsAdmin || deps.Queries == nil {
		return nil
	}
	row, err := deps.Queries.GetFeaturesSeen(ctx, u.ID)
	if err != nil {
		deps.Log.WarnContext(ctx, "could not read what an admin has seen of the features", "err", err)
		return nil
	}
	return &auth.FeaturesSeen{Page: row.FeaturesSeenPage, Strip: row.FeaturesSeenStrip, SetupStrip: row.FeaturesSeenSetupStrip}
}

func registerFeaturesSeen(h huma.API, deps Deps) {
	// An admin's own record, not the server's settings, so not adminOp:
	// an admin away from home whom admin settings keep out still puts
	// Home's note away.
	huma.Register(h, huma.Operation{
		OperationID:   "markFeaturesSeen",
		Method:        http.MethodPost,
		Path:          Prefix + "/auth/me/features-seen",
		Summary:       "Say what of the server's features an admin has seen (admin)",
		Description:   "Keeps this server's own version, as getServer gives it, as what the signed-in admin has seen: of Setup & features with page, of Home's note of new features with strip, of Home's steps of setup left to do with setupStrip. getMe and getAuthStatus read it back as featuresSeen. Members are refused with 403.",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *MarkFeaturesSeenInput) (*struct{}, error) {
		u, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if !u.IsAdmin {
			return nil, huma.Error403Forbidden("only admins have the server's features to see")
		}
		if !in.Body.Page && !in.Body.Strip && !in.Body.SetupStrip {
			return nil, nil
		}
		return nil, deps.Queries.MarkFeaturesSeen(ctx, db.MarkFeaturesSeenParams{
			Page: db.BoolInt(in.Body.Page), Strip: db.BoolInt(in.Body.Strip), SetupStrip: db.BoolInt(in.Body.SetupStrip), Version: deps.Version, ID: u.ID})
	})
}
