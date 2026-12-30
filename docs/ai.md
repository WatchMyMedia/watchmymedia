# AI features

WatchMyMedia can ask an AI model for help with a few things: proposing matches for files the
server couldn't match, explaining why a play stalled, reading a question about the library as
a search, recapping a show up to where you are, picking something for tonight, and answering
questions about the scene you are watching. They are all off until an admin turns them on,
and they use a key from a provider you choose. With them off, nothing is sent anywhere and
every page and app looks as it did.

None of this is needed to run a server: the library, matching by hand, Activity and every app
work the same without it.

## Turning AI on

An admin turns AI on in **Settings › Server › AI** with a key and a model:

- a key from [Anthropic](https://console.anthropic.com/), [OpenAI](https://platform.openai.com/)
  or [Google](https://aistudio.google.com/);
- or the address of a model you run yourself that answers in OpenAI's format (Ollama, LM Studio,
  vLLM and others can). An address can be the server's key only, not a person's own, so pages
  name it as this server's own model. A model at an address is taken to read no pictures.

**Check key** asks the provider which models the key can use, with a suggested one first, and
costs nothing. Every feature fills in a form the server reads, so a model has to be one that
can; the page says which models can also read pictures, which Questions while watching uses.

The models offered are the ones the provider lists for that key, asked each time: a model a
provider adds is offered the day it is, with no new server. The server has a name, a note and
a price for the models it knows, and offers those first. One it doesn't know comes after
them, under the provider's own name, marked as newer than the server and with no price
shown. From OpenAI's list the server offers the GPT
models from GPT-5 on, and from Google's the Gemini models from Gemini 3 on; it leaves out
the ones for speech, pictures, search and code.

A provider's list is of the models a key may name, not of what its plan pays for. Google's free
plan answers with only some of the models it lists: on 2026-12-12 it had Gemini 4 Hydrogen and
the Flash models, and no Gemini 4 Carbon or Gemini 4 Neon. A model the key's plan has none of
fails when it is first asked, with "Google won't answer with Gemini 4 Carbon on this key's
plan": choose another model on the same page, or set up billing in
[Google AI Studio](https://aistudio.google.com/). The same words show when a plan's quota for
the day is used up; Google starts a new day at midnight Pacific time.

Then choose the features to turn on, who may use the server's key, whether people may add
their own, and the monthly limit. Away from home, turning AI on and saving or removing the
server's key ask for the admin's password again, as other sensitive settings do
([Admin settings away from home](accounts-and-security.md#admin-settings-away-from-home)).

Turning AI off keeps the keys and every setting, and sends nothing while it is off. Turning a
feature off for the server takes it out of every app.

## Keys

A key is checked with its provider before it is saved, and then kept in a file in the data
folder (`ai-keys`) that only the server's account can read. It is never shown again: pages
show its provider, model and last four characters. It isn't in the database, the log or any
reply. A key the provider refuses later is marked as refused and not tried again until it is
checked again or replaced. While that is the server's key, everyone on it has no AI features, so
Settings › Server › AI and Setup & features say it needs attention. The AI page offers Replace the
key and Check it again; the second is enough for a key whose account had run out of credit, once
some is added.

Keys are not in backups. After a restore, add each key again; the switches, people's access,
the limit and the counts are restored with the rest.

## Whose key a request uses

- A person with a key of their own always uses it, and never the server's, even when theirs
  stops working.
- Otherwise the server's key, for the people an admin lets use it.

Each person has one of three kinds of access, set on their row in **Settings › Server › AI**:
none, their own key, or the server's key. Admins start on the server's key, accounts with
limits on what they watch start with none, and everyone else may add their own key in
**Settings › You › AI**. One switch turns own keys off for everyone: saved keys stay, unused,
until it is turned back on.

Of a person who uses their own key, an admin sees only that they have one, not its provider,
model or use. When an admin sets a person's password, or an account is deleted, that person's
key is deleted first, so whoever sets the password never gains the key.

Each person can also turn features off for themselves in **Settings › You › AI**. Tonight
starts off for everyone, since it sends what they watched; the others start on.

## The monthly limit

The limit applies to the server's key only. It is counted in tokens over a calendar month in
the server's time zone, with each person's share of it: to begin with, 5 million tokens and
a share of 20%. Over the limit, AI on the server's key pauses until the month turns; a person
over their share pauses alone. Find matches runs count toward the month but not against the
admin's share.

Every call that reaches the provider counts, including ones that failed or that the model
declined. The dollar figures beside the counts are estimates from the provider's listed
prices: the provider's bill is the real figure, and a model with no listed price shows tokens
only.

## What each feature sends

Each feature sends only what it needs, built from what the person asking can see, and never
titles outside their limits. Settings shows the same lines beside each switch.

| Feature | Who | Sends | Never sends |
|---|---|---|---|
| Fix matches | Admins | File and folder names, file dates and lengths, TMDB's candidates and episode lists | Watch history, people's names, addresses |
| Why a play stuttered | Admins | One play's record and log lines, the file's name and format, the device's model | Addresses, tokens, folder paths, the person's name |
| Ask the library | Everyone with access | The question, and the library's genres and ratings | Titles, watch history |
| Recap | Everyone with access | One show's description and cast, its episode summaries up to the person's place and the subtitles of the last episode they finished | Anything about the person, anything of a later episode |
| Questions while watching | Everyone with access | One frame of the picture (to a model that reads pictures), the title and its description, the subtitles up to that moment, the cast with who plays them, earlier episodes' summaries and the question | Anything about the person |
| Tonight | Each person who turns it on | About 150 titles with a line each, the last 30 the person watched with how long ago, and which of the last picks they didn't start | The person's name, the rest of the library |

What comes back is checked by the server before anyone sees it: a match, a pick or a title
has to be one the server offered, and text is shown as plain text, marked as made by AI.

## Fix matches

On a library's Unmatched page, **Find matches** works through the files the server couldn't
match, a folder's season at a time (60 files at most), and proposes a match for each with its
reason. It needs AI on and the Fix matches feature. Before it starts, it says how many files
and groups it will send, what it sends and about what it will cost.

- The model chooses only among the candidates the server found on TMDB, with one more search
  of its own, and the server checks each proposal.
- **Ready** proposals have a candidate, fail none of the server's checks and pass at least two
  others. **Needs a look** fail a check, and are applied only when you say so. **Can't tell**
  are groups the model couldn't decide, or declined.
- Nothing in the library changes until you apply a proposal, one at a time or **Apply ready**.
  Applying can remember the match for the folder, so later files in it match on their own.
- One run a library at a time. **Stop** finishes the group in hand first. Starting a new run
  drops the open proposals of the one before.
- Files whose match was undone stay unmatched, and Find matches leaves them out, so the undo
  stands. Before it starts, it says how many it leaves out. Match them by hand when you're ready.

Every applied proposal is in the library's Changes, with its undo, like any other change.

## Changes, undo and Check matches

These ask no model and need no key. The web app shows them once AI is on.

- **Changes** lists every change to what a file is matched to: when, who or what made it (a
  person, a scan, a remembered match, or AI's proposal applied by an admin), and before and
  after. A library's first scan isn't listed. One change can be undone, and so can a whole
  Find matches run. An undo is blocked when a file has gone, when it was changed again
  later, or when another file now has the episode it would go back to; a run's undo says which
  changes it skipped and why. Watched marks made from a file follow it to its new episode or
  movie, and an undo moves them back, except where the person has already marked the new one
  themselves.
- **Check matches** is the server's own check of matched files: for episodes, whether the
  file's name carries another episode's title, whether the file is older than the episode's
  air date, and whether its length is far from TMDB's running time; for movies, the date
  alone, since cuts of one film differ in length. **Accept** keeps a match and takes it off
  the list until the file is matched again. Matching a file by hand doesn't put it on the list.
- A file's evidence shows what the server read from its name and folder.

## Activity: a play's log and Why a play stuttered

The server keeps each play's own lines from its log, for as long as Activity keeps the play:
at most 300 lines a play (the first 100 and the newest 200), with the play's start, jumps,
waits, changes of sound, subtitles or quality, and stop. Admins read them on the viewing's page
in Activity, under **The server's log for this viewing**, whether or not AI is on. Before a line
is kept, addresses become "at home" or "away", paths become file names, and query strings and
anything named like a secret or a person are left out.

With AI on, **Ask about this viewing** beside it offers **Why did it stall?**, or **Why did it
play like this?** where nothing waited. It sends the play's record and those lines and explains
what happened in plain words, marking the lines it is based on. It is made once and kept with the
play: asking again shows the same answer.

The model is told how the server plays a file, so that it can read the record: what each way
of serving a play costs, how a conversion runs ahead of the player and what a piece that
isn't ready means, what a wait is, and what each reason for a change of quality points at.
It is asked to tell five causes apart: the server converting too slowly, the connection, the
file or the disk, the device or the app, and nothing wrong. Where there is something to
change it names the setting as its page does, such as Settings › Server › Transcoding ›
Encoder. When the lines don't show a cause it is asked to say so.

## Ask the library

In search, a question in words ("short comedies from the 90s I haven't seen") becomes filters
the server runs: lengths, genres, years, ratings, people and whether you've seen it. The model
only reads the question; the library's titles aren't sent, only its genres and ratings. People
are found by exact name in the cast, and a title named in the question is found in the
library, or, when requests are on, on TMDB.

A question filters can't say ("something like Arrival", "films about chess", a director's
work) is answered another way: the model names up to 25 titles it knows that fit, and the
server shows the ones the library has, up to ten, held to whatever the question also said
about length, years or having seen it. The model never learns which of them you have. When
requests are on, up to four it named that you lack are offered to request.

The filters show on the result page and can be changed there without AI. When nothing matches
it offers to widen the search, and when the question can't be read it shows what plain search
finds.

## Recap

On a show's page, **Recap** tells the story so far, up to the episode you reached and nothing
after it. It needs a place in the show and summaries to work from. A recap is kept for the
show, the episode and the language, and shared by everyone at the same place, so it is made
once. **Report** throws a recap away and tells the admins, as a problem on the episode.

It is made from what the server has of the show up to your place:

- the show's own description, who made it and its main cast;
- what the pages of the seasons you finished say;
- the summaries of the episodes up to your place. These are written to advertise an episode,
  so they seldom say how it ended;
- the subtitles of the last episode you finished, when the server has read them, which it
  does in the background from a file's first play. This is what lets "Last time" say how the
  episode ended. A file that holds two episodes is left out, and so are subtitles that are
  pictures.

The model is told that the one mistake that matters is giving away what comes later, and to
leave out whatever it isn't sure had happened by your place. It may use what it knows of the
show to read those summaries rightly. Under a recap, the page says it was made from what the
server has of the show up to your place; this list is what that is, and it is also in
Settings beside the feature's switch. An app before its own 3.1.1 names the episode summaries
alone.

## Tonight

Tonight is a row on Home with a few picks from the library, each with a reason, and, when
requests are on and the person has no rating limit, titles worth asking for. Each person
turns it on for themselves, from the offer on Home or in **Settings › You › AI**, and off the
same way or from the row.

It is made at most once a day, on a day the person opens Home, from a shortlist of up to 150
titles they haven't seen or started, with the last 30 they watched. Titles outside their
limits are never sent or shown. When a day's picks can't be made, the row keeps the last ones
and says why. Turning Tonight off deletes the row and its picks.

- **The shortlist** is two thirds what is most like what the person finished in the last 90
  days, and one third the best of every other kind in turn, their watchlist and what is new
  in the library first. So a run of one kind still leaves something else to pick.
- **Each title's line** has its year, genres, length or seasons, score and age rating, the
  start of its description, and whether it is new or on their watchlist. A title they
  watched also says how long ago, and for a show whether they are still in it.
- **Yesterday's picks** that they didn't start are named, and at most three come back.
- The model is asked for half the row to fit their taste and half to be a change, no more
  than five of one genre, and a reason of about ten words tied to something particular.

## Questions while watching

At the top of the player, a person can ask who is in this scene, what just happened, what they
missed, or a question of their own. The player pauses while the answer comes, which takes a
few seconds on a quick model and can take half a minute or more on a slow one.

In the web app the questions fold into the gold sparkle, the first of the round buttons at the
top right of the player, named "Ask about this moment". Resting the pointer on it, or reaching
it with Tab, opens them, with a field under them for a question of your own; Down goes into
them and Enter asks. On a phone, press the sparkle, slide to a question and let go to ask in
one touch, or tap it and then tap the question. Recordings and trailer files have no
questions, and the sparkle isn't there for them.

On iPhone and iPad the questions fold into the same gold sparkle, under Close. The tap that
brings up the player's controls also brings the questions out beside it, so one more tap
asks, as before. They fold away after 3 seconds untouched, or as soon as you touch another
control. When they are folded, press the sparkle, slide to a question and let go, or tap it
and then the question. On iPad, resting the pointer on the sparkle brings them out. With
VoiceOver on they stay out. Ask something else… opens a field for a question of your own.

In the Android app on a phone or tablet the sparkle sits under Back. The tap that shows the
controls pulls the questions out beside it, with Ask something else… for a question of your
own. They fold back after three seconds untouched, at a touch on another control, or when the
controls hide; then a tap on the sparkle opens a menu of the same questions. On Android TV
the sparkle sits under the title and is never focused: Up from the controls opens it with the
first question chosen, and Down or Back folds it and goes back where you were. After an
answer the questions stay folded. Trailer files have no questions there either.

Someone who asks who is in a scene can see what the people look like. What they have usually
lost is the thread, so the answer is asked for story first: where the story has got to, who
each character is to the others and why they are in this scene now. What picks each person out
in the frame, and how the model knows who they are, are asked for in a few words.

- With a model that reads pictures, one frame is taken from the file at that moment. It is
  sent, kept 15 minutes for the answer's picture, and never stored. A model that reads none
  gets no frame: the answer comes from the text alone and says so, and a person's AI page
  leaves the frame out of what the feature sends for them.
- What is being watched is sent as its own page describes it: the title and year, its
  original title where that differs, its genres, tagline and description, who directed or
  created it, the collection a film is part of, when an episode first aired, and how far in
  the moment is. For an episode that is the show's description; the episode's own summary is
  never sent, because it tells what is still to come.
- The subtitles sent go back up to 4 minutes for who and what just happened, and up to 12 for
  what you missed and your own question. They come from a text track in the file, a file
  beside it or a downloaded one. A file whose only subtitles are pictures (as on most discs)
  has none to send, and the answer says it had less to go on.
- People are named when they come into a story and seldom after, so the lines just before a
  moment rarely say who is in it. Once the server has read the whole track, which it does in
  the background from a file's first play, the earlier lines that name a character are sent
  too, each with the line either side of it, up to about 3,000 characters.
- The cast is sent with who plays each character, so that a model which knows the film or
  its actors can use what it knows. It is asked to work out who is who from all of it: the
  picture, the dialogue, the description and the cast list, and to say "probably" when it
  isn't certain. Some models won't say who a real person is from a picture, whatever they
  are asked; those answer from the story alone. The actor shown beside a character always
  comes from the cast list.
- For an episode, the summaries of up to six earlier episodes are sent, never this one's own.
- The instructions are written for small models: what to look at in what order, and a form
  that is filled in that order. A larger model still answers better, above all on who is who.

It doesn't work for Live TV or for a file played offline.
