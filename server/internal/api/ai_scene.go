package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
)

// Questions while watching: who is in this scene, what just happened, what
// have I missed, or a question in the person's own words, answered from
// one frame of the file at that moment and the text up to it. Part of the
// viewers' area (ai_viewing.go).
//
// The server takes the frame from the file itself, so every app works the
// same way and none captures its screen. Nothing sent goes past the
// moment: the subtitles up to it, the cast with their characters, and the
// summaries of the episodes before. A model does not recognise a face: who
// someone is comes from the dialogue and the cast list, and when neither
// says, the answer is unsure and lists who is in the episode. Not for
// Live TV, and not for a file played offline.

// SceneBox is where someone is on the frame, in fractions of its width and
// height from the top left.
type SceneBox struct {
	X      float64 `json:"x" minimum:"0" maximum:"1"`
	Y      float64 `json:"y" minimum:"0" maximum:"1"`
	Width  float64 `json:"width" minimum:"0" maximum:"1"`
	Height float64 `json:"height" minimum:"0" maximum:"1"`
}

// ScenePerson is someone in the picture.
type ScenePerson struct {
	Number      int          `json:"number" doc:"1, 2, 3 from the left: the number to draw on the frame and beside their lines."`
	Description string       `json:"description" example:"In the grey coat, at the window" doc:"Who they are in the shot, by what they wear and do, as plain text. Made by AI from the frame."`
	Character   string       `json:"character,omitempty" required:"false" doc:"The character, when the dialogue, a caption or the scene supports it. Absent: it can't tell which of the cast this is."`
	Actor       string       `json:"actor,omitempty" required:"false" doc:"Who plays them, from the title's cast list once the character is known; never from the face."`
	PersonID    int64        `json:"personId,omitempty" required:"false" doc:"TMDB's person ID for the actor, as getPerson takes."`
	ProfilePath string       `json:"profilePath,omitempty" required:"false" doc:"The actor's picture on TMDB, as a cast row's."`
	How         string       `json:"how,omitempty" required:"false" example:"Named in the dialogue a moment ago" doc:"How it knows who this is, as plain text."`
	Story       string       `json:"story,omitempty" required:"false" doc:"The character's story so far, from the text up to the moment only, as plain text."`
	Box         *SceneBox    `json:"box,omitempty" required:"false" doc:"Where they are on the frame, when the model said."`
	AlsoIn      []BrowseItem `json:"alsoIn" nullable:"false" doc:"Also in your library: a few other titles with the actor, from what the person can see. Added by the server, not the model."`
}

// SceneCast is someone in the film or episode, for an answer that can't
// tell who is who.
type SceneCast struct {
	Character   string `json:"character"`
	Actor       string `json:"actor"`
	PersonID    int64  `json:"personId,omitempty" required:"false"`
	ProfilePath string `json:"profilePath,omitempty" required:"false"`
}

// SceneMadeFrom says what an answer was made from, for the line under it.
type SceneMadeFrom struct {
	Picture          bool   `json:"picture" doc:"One frame of the file at the moment was sent. False with a model that reads no pictures: the answer is from the text alone."`
	Subtitles        string `json:"subtitles" enum:"file,downloaded,none" doc:"The subtitles up to the moment that were sent: a text track of the file, a downloaded one, or none because the file's are pictures or it has none."`
	SubtitleLanguage string `json:"subtitleLanguage,omitempty" required:"false" example:"en" doc:"Their language."`
	Cast             bool   `json:"cast" doc:"The cast list, with characters, was sent."`
	Summaries        int64  `json:"summaries" doc:"How many summaries of the episodes before this one were sent."`
	LessToGoOn       bool   `json:"lessToGoOn" doc:"It had no subtitles to read, so the answer comes from the picture and the summaries alone: say it had less to go on."`
}

// SceneAnswer is the answer to a question while watching.
type SceneAnswer struct {
	Outcome    string `json:"outcome" enum:"answer,unsure,failed" doc:"answer: text, and people for a question about who is there. unsure: it can't tell; text says so, and cast lists who is in the film or episode. failed: nothing was made; failure says why, and with reason limit, until when."`
	Question   string `json:"question" enum:"who,happened,missed,own" doc:"The question asked."`
	PositionMs int64  `json:"positionMs" doc:"The moment it answers about: where the frame was taken, which may be a little before the position asked."`
	Text       string `json:"text" doc:"The answer, as plain text. Made by AI; nothing in it goes past positionMs on purpose, though a slip from the model's own knowledge can't be ruled out."`
	// People, Cast and the frame are for a question about who is there.
	People      []ScenePerson `json:"people" nullable:"false" doc:"The people in the picture, from the left."`
	Cast        []SceneCast   `json:"cast" nullable:"false" doc:"unsure: who is in the film or episode, when it can't tell which is which."`
	Frame       string        `json:"frame,omitempty" required:"false" example:"/api/files/12/frames/754000.jpg" doc:"The frame the answer is about, to draw the people's numbers on: a JPEG about 1,280 wide, tone-mapped from HDR, at a path a media token opens as it does seek thumbnails. Absent when no picture was used."`
	FrameWidth  int           `json:"frameWidth,omitempty" required:"false" doc:"The frame's size in pixels, to lay it out before it loads."`
	FrameHeight int           `json:"frameHeight,omitempty" required:"false"`
	MadeFrom    SceneMadeFrom `json:"madeFrom" doc:"What was sent to make it."`
	Failure     *AIFailure    `json:"failure,omitempty" required:"false" doc:"failed: why."`
}

type SceneAnswerOutput struct{ Body SceneAnswer }

type AskAboutSceneInput struct {
	ID   int64 `path:"id" doc:"The file being watched."`
	Body struct {
		PositionMs       int64  `json:"positionMs" minimum:"0" doc:"Where the person is in the file."`
		Question         string `json:"question" enum:"who,happened,missed,own" doc:"who: who is in this scene; happened: what just happened; missed: what have I missed; own: the question in text."`
		Text             string `json:"text,omitempty" required:"false" maxLength:"300" doc:"own: the question, in the person's words, typed or spoken."`
		EpisodeID        int64  `json:"episodeId,omitempty" required:"false" doc:"The episode being watched, for a file that holds more than one."`
		Language         string `json:"language,omitempty" required:"false" maxLength:"35" example:"en-GB" doc:"The language to answer in, as the app's (BCP 47). Absent: the server's."`
		SubtitleLanguage string `json:"subtitleLanguage,omitempty" required:"false" maxLength:"35" doc:"The language of the subtitles showing, when some are; else the person's subtitle language is tried first."`
	}
}

// sceneFramePath is the route of a file's frame at a position.
const sceneFramePath = Prefix + "/files/{id}/frames/{frame}"

// isSceneFrame reports whether p is a frame's path, which a media token
// opens (mediaPath).
func isSceneFrame(p string) bool {
	return strings.HasPrefix(p, Prefix+"/files/") && strings.Contains(p, "/frames/") && strings.HasSuffix(p, ".jpg")
}

func registerScene(h huma.API, r chi.Router, _ Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "askAboutScene",
		Method:      http.MethodPost,
		Path:        Prefix + "/files/{id}/questions",
		Summary:     "Ask about what is on screen at a moment of a file",
		Description: "Takes one frame of the file at the position and sends it, with the subtitles up to then, the cast and the summaries of the episodes before, to a model on the key the person's calls use, and waits for the answer, a few seconds; the player pauses meanwhile. The frame is sent and not kept. A call that fails, or runs into the limit, is outcome failed with the failure, not an error. With a model that reads no pictures the answer is made from the text alone, and madeFrom says so. 403 ai-unavailable while the person has no questions while watching; 404 for a file they can't see. From API level 44.",
		Tags:        []string{aiTag},
	}, func(ctx context.Context, _ *AskAboutSceneInput) (*SceneAnswerOutput, error) {
		if _, err := currentUser(ctx); err != nil {
			return nil, err
		}
		return nil, notBuilt("questions while watching")
	})

	// The frame an answer is about (SceneAnswer.frame): {frame} is the
	// position in milliseconds and ".jpg". Like the seek thumbnails'
	// sheets, it is a plain route that apps load as a picture, outside the
	// API document.
	frame := func(w http.ResponseWriter, _ *http.Request) {
		writeAdminError(w, notBuilt("the frame of an answer"))
	}
	r.Get(sceneFramePath, frame)
	r.Head(sceneFramePath, frame)
}
