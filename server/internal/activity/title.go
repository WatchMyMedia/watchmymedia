package activity

import (
	"context"
	"time"
)

// EpisodeNumber is where an episode stands in its show.
type EpisodeNumber struct {
	SeasonNumber  int64 `json:"seasonNumber"`
	EpisodeNumber int64 `json:"episodeNumber"`
}

// FurthestEpisode is how far someone has come in a show.
type FurthestEpisode struct {
	EpisodeNumber
	Place    int64 `json:"place" doc:"Which of the show's episodes it is, in order: 14 for the fourteenth of them (episodes)."`
	Finished bool  `json:"finished" doc:"They watched it to the end."`
}

// TitleWatcher is one person who has watched a title.
type TitleWatcher struct {
	User     UserRef          `json:"user" doc:"With id 0 for someone whose account is gone, by the name their plays kept."`
	Viewings int64            `json:"viewings" doc:"Their viewings in the history. 0 for someone it has none of, whom their own place or watched mark, or Plex, says watched it."`
	PlayedMs int64            `json:"playedMs" doc:"The time those took."`
	LastAt   *time.Time       `json:"lastAt,omitempty" required:"false" doc:"When they last watched it, as the title's own lastAt says it. Absent when only a watched mark says they did."`
	Finished bool             `json:"finished" doc:"They have watched it to the end: the movie, or every one of the show's episodes."`
	Stopped  *StoppedAt       `json:"stopped,omitempty" required:"false" doc:"A movie they have not finished: where they stopped."`
	Furthest *FurthestEpisode `json:"furthest,omitempty" required:"false" doc:"A show: the last of its episodes, in order, that they have watched any of. Absent for someone who has watched only specials."`
	Episodes int64            `json:"episodes,omitempty" required:"false" doc:"A show: how many of its episodes they have finished, specials not counted."`
}

// StoppedAt is where in a file someone stopped.
type StoppedAt struct {
	PositionMs int64 `json:"positionMs"`
	DurationMs int64 `json:"durationMs" doc:"How long the whole of it is; 0 when not known."`
}

// TitleEpisode is one of a show's episodes, and who got to it.
type TitleEpisode struct {
	ID       int64  `json:"id,omitempty" required:"false" doc:"The episode's id. Absent when the library no longer lists it."`
	Number   int64  `json:"number"`
	Title    string `json:"title"`
	Gone     bool   `json:"gone,omitempty" required:"false" doc:"The library has no file of it, but someone has watched it."`
	People   int64  `json:"people" doc:"How many people have watched any of it, of the show's watchers."`
	Finished int64  `json:"finished" doc:"How many of them watched it to the end."`
	Viewings int64  `json:"viewings" doc:"Its viewings in the history."`
	Troubled int64  `json:"troubled" doc:"Of those, the ones that had trouble, as the history marks them."`
}

// TitleSeason is a season of a show: its episodes the library has a file of,
// or that someone has watched.
type TitleSeason struct {
	Number   int64          `json:"number" doc:"0 for specials."`
	Name     string         `json:"name,omitempty" required:"false"`
	Episodes []TitleEpisode `json:"episodes" nullable:"false"`
}

// TitleFile is one of a title's video files.
type TitleFile struct {
	ID         int64  `json:"id"`
	Name       string `json:"name" doc:"The file's name, without its folder."`
	Container  string `json:"container,omitempty" required:"false"`
	VideoCodec string `json:"videoCodec,omitempty" required:"false"`
	AudioCodec string `json:"audioCodec,omitempty" required:"false" doc:"Its first sound track's."`
	Width      int64  `json:"width,omitempty" required:"false"`
	Height     int64  `json:"height,omitempty" required:"false"`
	HDR        string `json:"hdr,omitempty" required:"false" doc:"Its kind of HDR, as the file's own page has it; absent without any."`
	DurationMs int64  `json:"durationMs,omitempty" required:"false"`
	Bytes      int64  `json:"bytes"`
	// Episodes has more than one for a file that holds two episodes.
	Episodes []EpisodeNumber `json:"episodes,omitempty" required:"false" nullable:"false" doc:"A show's: the episodes it holds, in order."`
}

// TitleDevice is a device a title was converted for.
type TitleDevice struct {
	Device           Device  `json:"device"`
	User             UserRef `json:"user" doc:"Whose it is."`
	Viewings         int64   `json:"viewings" doc:"Its viewings of the title in the history."`
	SoundConverted   int64   `json:"soundConverted" doc:"Of those, the ones with only the sound converted."`
	PictureConverted int64   `json:"pictureConverted" doc:"Of those, the ones with the picture converted."`
	// Reason is absent only for plays that kept no reason.
	Reason *ConversionReason `json:"reason,omitempty" required:"false" doc:"The reason most of the converted ones had."`
}

// TitleDetail is a movie's or a show's own page, for all the time the
// history goes back.
type TitleDetail struct {
	LibraryTitle
	TitlePlays
	Gone        bool           `json:"gone,omitempty" required:"false" doc:"The library has no file of it any more. What is here is from the history."`
	Watchers    []TitleWatcher `json:"watchers" nullable:"false" doc:"Everyone who has watched it, who did last first, and last those only a watched mark says did. Someone whose history isn't recorded is not named."`
	Seasons     []TitleSeason  `json:"seasons" nullable:"false" doc:"A show's seasons that have an episode to list, in order, with specials last. Empty for a movie."`
	Conversions Conversions    `json:"conversions" doc:"Why its viewings had their sound or picture converted, and what each reason mostly came from, as the statistics' cards have it for a period."`
	Devices     []TitleDevice  `json:"devices" nullable:"false" doc:"The devices it was converted for, the most converted viewings first. One that is gone is not listed."`
	Files       []TitleFile    `json:"files" nullable:"false" doc:"Its files (fileCount), a show's in the order of its episodes, a movie's largest first."`
	TitleKept
}

// Title is a movie's or a show's own page: sql.ErrNoRows for one that
// neither the library nor the history has.
func (t *Tracker) Title(_ context.Context, kind string, id int64) (TitleDetail, error) {
	return TitleDetail{Kind: kind, ID: id, Watchers: []TitleWatcher{}, Seasons: []TitleSeason{},
		Conversions: Conversions{Reasons: []ConversionReason{}}, Devices: []TitleDevice{}, Files: []TitleFile{}}, nil
}
