package logline

// CodeKey is the key a line's code is logged under.
const CodeKey = "code"

// The codes say what a line is to the rules that look for what went wrong
// in the kept log (internal/serverlog), which read a line's code and never
// its words: those can be put better at any time. A line without one is
// none of the rules' business. A code is logged with the line it is of,
// under CodeKey, and a test there fails for one that nothing logs.
const (
	// CodePartFailed: a part of a play or a channel could not be made.
	CodePartFailed = "part-failed"
	// CodeAnswerFailed is a request the server failed to answer, and
	// CodeAnswerWhy the line that says why, before it.
	CodeAnswerFailed = "answer-failed"
	CodeAnswerWhy    = "answer-why"
	// CodeAnswerSlow is a request answered late.
	CodeAnswerSlow = "answer-slow"
	// CodeServiceFailed is a request that failed as another service the
	// server asked, which the line names, didn't answer.
	CodeServiceFailed = "service-failed"
	// CodeRefused is a play, a channel or a recording there was no room for.
	CodeRefused = "refused"
	// CodeWaited is a wait of a player's that counts, and CodeTrouble one
	// with which its play has had trouble, both as Activity decides it.
	CodeWaited  = "waited"
	CodeTrouble = "trouble"
	// CodeFirstPicture is a play's first picture, whose data say how long it
	// took to come.
	CodeFirstPicture = "first-picture"
	// CodeSlowStart is a start that took long, by the server's own timing.
	CodeSlowStart = "slow-start"
	// CodeStalled is a connection that took no more data and was reset.
	CodeStalled = "stalled"
	// CodeWorkerLeft is another machine that left without being asked to,
	// or a job it left behind.
	CodeWorkerLeft = "worker-left"
	// CodeLinesLost: lines of the log or of plays were lost.
	CodeLinesLost = "lines-lost"
)
