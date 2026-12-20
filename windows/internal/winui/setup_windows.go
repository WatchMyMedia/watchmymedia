package winui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"watchmymedia/windows/internal/worker"
)

// Setup asks three things: what the PC does, which server it helps, and an
// admin's approval; then it says the PC is ready. It moves on by itself as
// the worker program's status changes. worker.Setup decides the page and
// worker.Screen its words; this window shows them.

// Setup's controls, in the order Tab moves through them.
const (
	idStep = 1001 + iota
	idCheck
	idAboveMark
	idAboveHead
	idAboveBody
	idMark
	idHeading
	idBody
	idAct0
	idAct1
	idChoiceServerIcon
	idChoiceWorkerIcon
	idChoiceServer
	idChoiceWorker
	idChoiceServerNote
	idChoiceWorkerNote
	idBusy
	idFill
	idList
	idUnder
	idUnderNote
	idAddress
	idCode
	idNote
	idWait
	idRowLabels
	idRowValues
	idHint
	idOther
	idBack
	idPrimary
)

// actIDs are the buttons of a fault's card, left to right.
var actIDs = [...]uint16{idAct0, idAct1}

// fillTimer moves the bar that fills while the graphics card is tested.
const fillTimer = 1

// How long setup looks for servers before it says none answered.
const lookFor = 6 * time.Second

type setupWindow struct {
	*window
	w *workerUI
	// The rest is the window thread's own.
	setup   worker.Setup
	screen  worker.Screen
	listed  []worker.Server
	browse  context.CancelFunc
	browsed sync.Mutex
	found   []worker.Server // the browse's latest, under browsed
	// due shows the page again when a server that turned this PC away
	// lets it ask again, at dueAt.
	due   *time.Timer
	dueAt time.Time
	// filling is when the test's bar began to fill.
	filling time.Time
	// done is the sign that setup is done, made for the window's DPI.
	done uintptr
}

// openSetup shows setup, at step, or brings it forward.
func (w *workerUI) openSetup(step worker.Step) {
	w.mu.Lock()
	if s := w.setup; s != nil {
		w.mu.Unlock()
		if step != 0 {
			s.post(msgGo, uintptr(step))
		}
		s.front()
		return
	}
	role := w.saved.Role
	if w.opts.Service {
		role = worker.RoleWorker
	}
	// The server it follows is the program's, in its status.
	s := &setupWindow{w: w}
	s.setup = worker.Setup{Role: role, At: step}
	s.window = &window{tmpl: setupTemplate(), init: s.init, command: s.command, message: s.message, closed: s.closed}
	w.setup = s
	w.mu.Unlock()
	go func() {
		s.run()
		w.mu.Lock()
		w.setup = nil
		w.mu.Unlock()
	}()
}

// markIcons are the signs a fault's heading has, Windows' own error,
// warning and information icons (SIID_ERROR, SIID_WARNING, SIID_INFO), by
// worker.Mark, made once.
var markIcons = sync.OnceValue(func() map[worker.Mark]uintptr {
	return map[worker.Mark]uintptr{worker.MarkError: stockIcon(80), worker.MarkWarning: stockIcon(78), worker.MarkInfo: stockIcon(79)}
})

// Where setup's words go, in dialog units: a fault's heading and words
// stand beside its mark. The page is at least setupHeight high; one with
// more on it grows to fit.
const (
	setupLeft, setupWidth, markWidth = 14, 272, 14
	setupHeight                      = 212
	dotsHigh                         = 7  // the step's dots
	checkSize                        = 20 // the sign that setup is done
	optionIndent                     = 14 // a choice's words, after its icon
)

// The icons the first question's choices have: Windows' own for a server
// and for video files (SIID_SERVER, SIID_VIDEOFILES), made once.
var optionIcons = sync.OnceValue(func() [2]uintptr { return [2]uintptr{stockIcon(15), stockIcon(73)} })

func setupTemplate() []byte {
	const left, width = setupLeft, setupWidth
	button := func(id uint16) control {
		return control{id: id, class: classButton, style: wsTabStop | bsPushButton, x: left, y: 190, cx: buttonLeast, cy: buttonHeight}
	}
	text := func(id uint16, style uint32) control {
		return control{id: id, class: classStatic, style: style | ssLeft | ssNoPrefix, x: left, y: 10, cx: width, cy: 10}
	}
	icon := func(id uint16) control {
		return control{id: id, class: classStatic, style: ssIcon, x: left, y: 10, cx: 10, cy: 10}
	}
	// render places each control on the page it shows on.
	return template("WatchMyMedia", 300, setupHeight, []control{
		// The step's dots, drawn: their words are for a screen reader.
		{id: idStep, class: classStatic, style: ssOwnerDraw, x: left, y: 10, cx: 24, cy: dotsHigh},
		{id: idCheck, class: classStatic, style: ssIcon | ssCenterImage, x: left, y: 10, cx: checkSize, cy: checkSize},
		// A notice above the step, with its mark.
		icon(idAboveMark),
		text(idAboveHead, 0),
		text(idAboveBody, 0),
		icon(idMark),
		text(idHeading, 0),
		text(idBody, 0),
		// A fault's fixes, under its words.
		button(idAct0),
		button(idAct1),
		// The first question's two choices, each with Windows' icon for it
		// and a line under it. The lines come after both, so the arrow
		// keys move between the two.
		icon(idChoiceServerIcon),
		icon(idChoiceWorkerIcon),
		{id: idChoiceServer, class: classButton, style: wsTabStop | wsGroup | bsAutoRadio, x: left, y: 80, cx: width, cy: 10},
		{id: idChoiceWorker, class: classButton, style: bsAutoRadio, x: left, y: 114, cx: width, cy: 10},
		text(idChoiceServerNote, wsGroup),
		text(idChoiceWorkerNote, 0),
		{id: idBusy, class: "msctls_progress32", style: pbsMarquee, x: left, y: 78, cx: width, cy: 6},
		{id: idFill, class: "msctls_progress32", x: left, y: 78, cx: width, cy: 6},
		{id: idList, class: classListBox, style: wsTabStop | wsGroup | wsBorder | wsVScroll | lbsNotify | lbsNoIntegral | lbsOwnerDrawFixed | lbsHasStrings,
			x: left, y: 88, cx: width, cy: 68},
		{id: idUnder, class: classButton, style: wsTabStop | bsPushButton, x: left, y: 162, cx: 82, cy: 14},
		{id: idUnderNote, class: classStatic, style: ssLeft | ssNoPrefix, x: left + 88, y: 165, cx: width - 88, cy: 10},
		{id: idAddress, class: classEdit, style: wsTabStop | wsBorder | esAutoHScroll, x: left, y: 162, cx: width, cy: 14},
		{id: idCode, class: classStatic, style: ssCenter | ssNoPrefix, x: left, y: 86, cx: width, cy: 36},
		{id: idNote, class: classStatic, style: ssCenter | ssNoPrefix, x: left, y: 128, cx: width, cy: 10},
		{id: idWait, class: "msctls_progress32", style: pbsMarquee, x: left + width/2 - 50, y: 141, cx: 100, cy: 5},
		{id: idRowLabels, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 80, cx: 120, cy: 54},
		{id: idRowValues, class: classStatic, style: ssLeft | ssNoPrefix, x: left + 124, y: 80, cx: width - 124, cy: 54},
		{id: idHint, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 150, cx: width, cy: 18},
		// The foot: Other at the left; Back beside the page's own button,
		// at the right.
		button(idOther),
		button(idBack),
		button(idPrimary),
	})
}

func (s *setupWindow) init(*window) {
	s.fonts()
	s.sizeRows(idList)
	s.send(idBusy, pbmSetMarquee, 1, 30)
	s.send(idWait, pbmSetMarquee, 1, 30)
	s.send(idFill, pbmSetRange32, 0, fillEnd)
	icons := optionIcons()
	s.send(idChoiceServerIcon, stmSetIcon, icons[0], 0)
	s.send(idChoiceWorkerIcon, stmSetIcon, icons[1], 0)
	s.setText(idBack, "Back")
	s.send(idAddress, emLimitText, 200, 0)
	s.send(idAddress, emSetCueBnr, 1, uintptr(unsafe.Pointer(u16("The server's address, such as 192.168.1.20"))))
	// The choice picked to begin with.
	sc := s.setup.Screen(worker.Page{Step: worker.StepRole}, worker.View{}, worker.Details{})
	for i, id := range []uint16{idChoiceServer, idChoiceWorker} {
		s.check(id, sc.Options[i].On)
	}
	s.render()
	setForeground.Call(s.hwnd)
}

// fonts are the page's bigger and bolder ones, and the check, for the
// window's DPI.
func (s *setupWindow) fonts() {
	s.font(idHeading, 160, true)
	s.font(idAboveHead, 100, true)
	s.font(idCode, 340, true)
	s.font(idChoiceServer, 100, true)
	s.font(idChoiceWorker, 100, true)
	s.font(idRowLabels, 100, true)
	if s.done != 0 {
		destroyIcon.Call(s.done)
	}
	px, _ := s.pixels(checkSize, 0)
	s.done = iconOf(check(int(px)), int(px))
	s.send(idCheck, stmSetIcon, s.done, 0)
}

func (s *setupWindow) front() {
	showWindow.Call(s.hwnd, 9) // SW_RESTORE
	setForeground.Call(s.hwnd)
}

// render shows the page for the worker's latest view.
func (s *setupWindow) render() {
	v := s.w.c.View()
	s.setup.Install, s.setup.Left = s.w.installing(), s.w.leftServer()
	s.setup.First = s.w.kept().Role == "" && !s.w.opts.Service
	s.setup.Near = ""
	if found := s.servers(); len(found) > 0 {
		s.setup.Near = found[0].Label()
	}
	page := s.setup.Page(v, time.Now())
	if page.Step == worker.StepReady && !s.w.kept().Done {
		s.w.save(func(k *worker.Saved) { k.Done = true })
	}
	if at := v.Status.RetryAt; page.Fault == worker.FaultTurned && at.After(time.Now()) && !at.Equal(s.dueAt) {
		if s.due != nil {
			s.due.Stop()
		}
		s.dueAt = at
		s.due = time.AfterFunc(time.Until(at), func() { s.post(msgRefresh, 0) })
	}
	sc := s.setup.Screen(page, v, worker.Details{Person: displayName(), Starts: s.w.starts(), AppVersion: s.w.app.version, Service: s.w.opts.Service,
		Now: time.Now(), Clock: localTime})
	s.present(sc)
}

// present shows a page: its controls, the servers it lists, its default
// button and its bar.
func (s *setupWindow) present(sc worker.Screen) {
	s.screen = sc
	s.lay(sc)
	// The list is also looked for under the first question, which names a
	// server it found.
	if sc.List || len(sc.Options) == 2 {
		s.startBrowsing()
	} else {
		s.stopBrowsing()
	}
	if sc.List {
		s.listServers()
		s.enable(s.chosen() != nil, idPrimary)
	} else {
		s.enable(!sc.Primary.Disabled, idPrimary)
	}
	// Enter presses the page's default button, where it has one; with
	// none, the dialog's IDOK, which does nothing here.
	def := uintptr(idOK)
	if id, ok := s.defaultID(); ok {
		def = uintptr(id)
	}
	sendMessage.Call(s.hwnd, 0x401 /* DM_SETDEFID */, def, 0)
	s.fill(sc.Filling)
}

// defaultID is the button the page has as its default, if any.
func (s *setupWindow) defaultID() (uint16, bool) {
	sc := s.screen
	if sc.Primary.Default {
		return idPrimary, true
	}
	for i, b := range sc.Acts {
		if b.Default && i < len(actIDs) {
			return actIDs[i], true
		}
	}
	return 0, false
}

// lay shows the page's controls and places them, top to bottom: a
// notice above the step, the step's dots or the check, the heading and
// words beside a fault's mark, its fixes, and what the page has under
// them; the buttons at the foot.
func (s *setupWindow) lay(sc worker.Screen) {
	const left, width = setupLeft, setupWidth
	y := int16(10)
	// flow places a control of words at x, y, as many lines high as they
	// take, and gives the line under it, gap below.
	flow := func(id uint16, text string, x, cx, gap int16) {
		s.setText(id, text)
		cy := s.textHeight(id, text, cx)
		s.place(id, x, y, cx, cy)
		y += cy + gap
	}
	above := sc.Above != nil
	if above {
		s.send(idAboveMark, stmSetIcon, markIcons()[sc.Above.Mark], 0)
		s.place(idAboveMark, left, y, 10, 10)
		flow(idAboveHead, sc.Above.Heading, left+markWidth, width-markWidth, 2)
		flow(idAboveBody, sc.Above.Body, left+markWidth, width-markWidth, 10)
	}
	s.show(above, idAboveMark, idAboveHead, idAboveBody)
	if sc.Step > 0 {
		s.setText(idStep, worker.StepName(sc.Step))
		s.place(idStep, left, y, dotsHigh*(worker.Steps+1), dotsHigh)
		y += dotsHigh + 6
	}
	s.show(sc.Step > 0, idStep)
	if sc.Check {
		s.place(idCheck, left, y, checkSize, checkSize)
		y += checkSize + 6
	}
	s.show(sc.Check, idCheck)
	// A fault's mark, Windows' own, with its words and fixes beside it.
	indent := int16(0)
	if icon := markIcons()[sc.Mark]; icon != 0 {
		s.send(idMark, stmSetIcon, icon, 0)
		s.place(idMark, left, y+2, 10, 10)
		indent = markWidth
	}
	s.show(indent != 0, idMark)
	flow(idHeading, sc.Heading, left+indent, width-indent, 4)
	if sc.Body != "" {
		flow(idBody, sc.Body, left+indent, width-indent, 8)
	}
	s.show(sc.Body != "", idBody)
	var widths []int16
	for i, b := range sc.Acts[:min(len(sc.Acts), len(actIDs))] {
		widths = append(widths, s.button(actIDs[i], b))
	}
	for i, x := range row(left+indent, widths...) {
		s.place(actIDs[i], x, y, widths[i], buttonHeight)
		s.enable(!sc.Acts[i].Disabled, actIDs[i])
	}
	for i, id := range actIDs {
		s.show(i < len(widths), id)
	}
	if len(widths) > 0 {
		y += buttonHeight + 10
	}
	choices := len(sc.Options) == 2
	if choices {
		for i, c := range [...]struct{ icon, radio, note uint16 }{
			{idChoiceServerIcon, idChoiceServer, idChoiceServerNote}, {idChoiceWorkerIcon, idChoiceWorker, idChoiceWorkerNote}} {
			s.setText(c.radio, sc.Options[i].Title)
			s.place(c.icon, left, y, 10, 10)
			s.place(c.radio, left+optionIndent, y, width-optionIndent, 10)
			y += 12
			flow(c.note, sc.Options[i].Note, left+optionIndent+12, width-optionIndent-12, 8)
		}
	}
	s.show(choices, idChoiceServerIcon, idChoiceWorkerIcon, idChoiceServer, idChoiceWorker, idChoiceServerNote, idChoiceWorkerNote)
	for _, bar := range []struct {
		id uint16
		on bool
	}{{idBusy, sc.Busy}, {idFill, sc.Filling}} {
		if bar.on {
			s.place(bar.id, left, y, width, 6)
		}
		s.show(bar.on, bar.id)
	}
	if sc.Busy || sc.Filling {
		y += 12
	}
	if sc.List {
		s.place(idList, left, y, width, 68)
		y += 74
	}
	s.show(sc.List, idList)
	typing := sc.List && s.setup.Typing
	under := sc.Under.Act != worker.ActNone
	switch {
	case typing:
		s.place(idAddress, left, y, width, 14)
		y += 20
	case under:
		cx := s.button(idUnder, sc.Under)
		s.place(idUnder, left, y, cx, buttonHeight)
		s.setText(idUnderNote, sc.UnderNote)
		s.place(idUnderNote, left+cx+6, y+3, width-cx-6, 10)
		y += 20
	}
	s.show(typing, idAddress)
	s.show(under && !typing, idUnder, idUnderNote)
	if sc.Code != "" {
		s.setText(idCode, sc.Code)
		s.place(idCode, left, y, width, 36)
		y += 42
	}
	s.show(sc.Code != "", idCode)
	if sc.Note != "" {
		s.setText(idNote, sc.Note)
		s.place(idNote, left, y, width, 10)
		y += 13
	}
	s.show(sc.Note != "", idNote)
	if sc.Spin {
		s.place(idWait, left+width/2-50, y, 100, 5)
		y += 11
	}
	s.show(sc.Spin, idWait)
	if len(sc.Rows) > 0 {
		var labels, values []string
		for _, r := range sc.Rows {
			labels, values = append(labels, r[0]), append(values, r[1])
		}
		s.setText(idRowLabels, strings.Join(labels, "\n"))
		s.setText(idRowValues, strings.Join(values, "\n"))
		cy := int16(11 * len(sc.Rows))
		s.place(idRowLabels, left, y, 120, cy)
		s.place(idRowValues, left+124, y, width-124, cy)
		y += cy + 6
	}
	s.show(len(sc.Rows) > 0, idRowLabels, idRowValues)
	if sc.Hint != "" {
		flow(idHint, sc.Hint, left, width, 6)
	}
	s.show(sc.Hint != "", idHint)
	// The foot: Other at the left, Back just left of the page's own button.
	foot := max(setupHeight-22, y+4)
	var other, back, primary int16
	if sc.Other.Act != worker.ActNone {
		other = s.button(idOther, sc.Other)
	}
	if sc.Back {
		back = s.button(idBack, worker.Button{Text: "Back"})
	}
	if sc.Primary.Act != worker.ActNone {
		primary = s.button(idPrimary, sc.Primary)
	}
	xo, xb, xp := footer(left, left+width, other, back, primary)
	for _, b := range []struct {
		id    uint16
		x, cx int16
	}{{idOther, xo, other}, {idBack, xb, back}, {idPrimary, xp, primary}} {
		if b.cx > 0 {
			s.place(b.id, b.x, foot, b.cx, buttonHeight)
		}
		s.show(b.cx > 0, b.id)
	}
	s.fit(foot + 22)
}

// fill shows the test's bar filling over the minute it takes, from when
// it began; it stops short of the end until the test is done.
func (s *setupWindow) fill(on bool) {
	switch {
	case on && s.filling.IsZero():
		s.filling = time.Now()
		setTimer.Call(s.hwnd, fillTimer, 500, 0)
	case !on && !s.filling.IsZero():
		s.filling = time.Time{}
		killTimer.Call(s.hwnd, fillTimer)
	}
	if on {
		s.send(idFill, pbmSetPos, uintptr(filled(time.Since(s.filling))), 0)
	}
}

// chosen is the server picked in the list or typed in, or none. One below
// the floor can't be chosen.
func (s *setupWindow) chosen() *worker.Server {
	if s.setup.Typing {
		if addr, ok := worker.ParseAddress(s.text(idAddress)); ok {
			return &worker.Server{Address: addr}
		}
		return nil
	}
	i := int(int32(s.send(idList, lbGetCurSel, 0, 0)))
	if i < 0 || i >= len(s.listed) || s.listed[i].Behind() {
		return nil
	}
	return &s.listed[i]
}

// servers are those Windows found and those the program found.
func (s *setupWindow) servers() []worker.Server {
	s.browsed.Lock()
	defer s.browsed.Unlock()
	return worker.Merge(s.found, s.w.c.View().Status.Servers)
}

// startBrowsing looks for servers with Windows' DNS-SD, and asks Windows
// whether the network is public, while the list shows.
func (s *setupWindow) startBrowsing() {
	if s.browse != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.browse = cancel
	s.setup.Looked, s.setup.Found = false, len(s.listed)
	go func() {
		err := worker.Browse(ctx, func(list []worker.Server) {
			s.browsed.Lock()
			s.found = list
			s.browsed.Unlock()
			s.post(msgServers, 0)
		})
		if err != nil && ctx.Err() == nil {
			s.post(msgLooked, 0)
		}
	}()
	go func() {
		public := uintptr(0)
		if publicNetwork() {
			public = 1
		}
		s.post(msgNetwork, public)
	}()
	t := time.AfterFunc(lookFor, func() { s.post(msgLooked, 0) })
	context.AfterFunc(ctx, func() { t.Stop() })
}

func (s *setupWindow) stopBrowsing() {
	if s.browse != nil {
		s.browse()
		s.browse = nil
	}
}

// listServers shows the servers Windows found and those the program found,
// keeping the one picked.
func (s *setupWindow) listServers() {
	found := s.servers()
	if s.listed != nil && slices.Equal(found, s.listed) {
		return
	}
	picked := s.chosen()
	s.send(idList, lbReset, 0, 0)
	s.listed = found
	sel := -1
	for i, f := range found {
		s.send(idList, lbAddString, 0, uintptr(unsafe.Pointer(u16(rowText(f)))))
		if picked != nil && !s.setup.Typing && (f.ID != "" && f.ID == picked.ID || f.Address == picked.Address) {
			sel = i
		}
	}
	// With one server that can be chosen, it's picked, whatever else is
	// listed beside it.
	if sel < 0 {
		for i, f := range found {
			if f.Behind() {
				continue
			}
			if sel >= 0 {
				sel = -1
				break
			}
			sel = i
		}
	}
	s.send(idList, lbSetCurSel, uintptr(sel), 0)
	s.setup.Found = len(found)
}

func (s *setupWindow) message(_ *window, msg uint32, wp, lp uintptr) bool {
	switch msg {
	case msgRefresh:
	case msgServers:
		s.listServers()
	case msgNetwork:
		s.setup.Public = wp == 1
	case msgLooked:
		s.setup.Looked = true
	case msgGo:
		s.setup.At = worker.Step(wp)
		if s.setup.At == worker.StepServer {
			s.setup.Role = worker.RoleWorker
		}
	case msgFonts:
		s.fonts()
		s.sizeRows(idList)
		// The words take other room at the new DPI.
	case wmTimer:
		if wp != fillTimer {
			return false
		}
		s.send(idFill, pbmSetPos, uintptr(filled(time.Since(s.filling))), 0)
		return true
	case wmDrawItem:
		d := *(**drawItem)(unsafe.Pointer(&lp)) // the message's DRAWITEMSTRUCT
		switch {
		case d.CtlID == idStep:
			drawDots(d, s.screen.Step)
			return true
		case d.CtlID != idList || int(int32(d.ItemID)) < 0 || int(d.ItemID) >= len(s.listed):
			return false
		}
		s.drawServer(d, s.listed[d.ItemID])
		return true
	default:
		return false
	}
	s.render()
	return true
}

func (s *setupWindow) command(_ *window, id, code uint16) bool {
	switch id {
	case idList:
		switch code {
		case lbnSelChange:
			s.enable(s.chosen() != nil, idPrimary)
		case lbnDblClk:
			if s.chosen() != nil {
				s.act(worker.ActContinue)
			}
		}
		return true
	case idAddress:
		if code == 0x300 { // EN_CHANGE
			s.enable(s.chosen() != nil, idPrimary)
		}
		return true
	case idOK:
		// Enter with no default button does nothing; with one, Windows
		// presses it.
		return true
	}
	if code != bnClicked {
		return false
	}
	switch id {
	case idChoiceServer, idChoiceWorker:
		// Picking a choice does nothing until Continue.
	case idUnder:
		s.act(s.screen.Under.Act)
	case idAct0, idAct1:
		if i := slices.Index(actIDs[:], id); i < len(s.screen.Acts) {
			s.act(s.screen.Acts[i].Act)
		}
	case idOther:
		s.act(s.screen.Other.Act)
	case idPrimary:
		s.act(s.screen.Primary.Act)
	case idBack:
		s.back()
	default:
		return false
	}
	return true
}

func (s *setupWindow) back() {
	switch {
	case s.screen.List && s.setup.Typing:
		s.setup.Typing = false
	case s.screen.List:
		s.setup.At = worker.StepRole
	default:
		s.setup.At = worker.StepServer
	}
	s.render()
}

// act does what one of setup's buttons does.
func (s *setupWindow) act(a worker.Action) {
	w := s.w
	v := w.c.View()
	switch a {
	case worker.ActRole:
		// Continue, with the choice picked.
		if len(s.screen.Options) == 2 {
			pick := s.screen.Options[1].Act
			if s.checked(idChoiceServer) {
				pick = s.screen.Options[0].Act
			}
			s.act(pick)
		}
		return
	case worker.ActQuit:
		// On the first launch, closing setup quits the app (closed).
		s.close(idCancel)
		return
	case worker.ActServer:
		go w.toServer(s.hwnd)
	case worker.ActWorker:
		s.setup.Role, s.setup.At = worker.RoleWorker, 0
	case worker.ActAddress:
		// From a refusal, it's the server's own address that's asked for.
		s.setup.At, s.setup.Typing = worker.StepServer, true
		s.render()
		s.focus(idAddress)
		return
	case worker.ActOpenServer:
		addr := v.Status.Server.Address
		if s.setup.Server != nil {
			addr = s.setup.Server.Address
		}
		go openServer(addr)
		return
	case worker.ActContinue:
		c := s.chosen()
		if c == nil {
			return
		}
		chosen := *c
		s.setup.Server, s.setup.At, s.setup.Processor = &chosen, 0, false
		s.setup.Typing = false
		w.setLeft(nil)
		if !w.opts.Service {
			w.save(func(k *worker.Saved) { k.Role, k.Done = worker.RoleWorker, false })
		}
		go func() {
			if err := w.follow(chosen); err != nil {
				// Not told, it is still on this step.
				s.post(msgGo, uintptr(worker.StepServer))
			}
		}()
	case worker.ActApprove:
		if u, ok := worker.ApproveLink(v, s.setup.Server); ok {
			w.c.Approving(v.Status.Request)
			go OpenURL(u)
		}
		return
	case worker.ActAskAgain, worker.ActJoinNew:
		w.askAgain(a == worker.ActJoinNew)
		s.setup.At = 0
	case worker.ActNetwork:
		go OpenURL("ms-settings:network-status")
		return
	case worker.ActChoose:
		s.setup.At = worker.StepServer
	case worker.ActTryAgain:
		w.c.Restart()
	case worker.ActShowLogs:
		w.showLogs()
		return
	case worker.ActTestAgain:
		go w.do(s.hwnd, notRetested, func(ctx context.Context) error {
			err := w.c.Retest(ctx)
			var h *worker.HTTPError
			if errors.As(err, &h) && h.Status == 404 {
				// A program without the route tests again as it starts.
				w.c.Restart()
				return nil
			}
			return err
		})
	case worker.ActProcessor:
		s.setup.Processor = true
	case worker.ActAutoUpdate:
		on := true
		go func() {
			w.do(s.hwnd, notSaved, func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{AutoUpdate: &on}) })
			s.post(msgRefresh, 0)
		}()
	case worker.ActInstall:
		// Windows asks for an administrator, who runs the update task's
		// own install.
		if u := v.Status.Update; u != nil {
			go w.installNow(u.Version)
		}
	case worker.ActSettings:
		s.close(idOK)
		w.openSettings()
		return
	case worker.ActDone:
		s.close(idOK)
		return
	}
	s.render()
}

// openServer opens a server's page in the browser: a web address only,
// never another kind Windows would open some other way.
func openServer(address string) {
	if u, ok := worker.WebAddress(address); ok {
		OpenURL(u)
	}
}

// follow tells the worker program the server chosen, starting it first
// if it isn't running. The program keeps the server, and asks it.
func (w *workerUI) follow(s worker.Server) error {
	if !w.opts.Service {
		w.c.Start()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := w.c.Follow(ctx, worker.Choice{ID: s.ID, Address: s.Address})
	if err != nil && !errors.Is(err, errQuiet) {
		Error(err)
	}
	return err
}

func (s *setupWindow) closed(*window) {
	s.stopBrowsing()
	s.fill(false)
	if s.done != 0 {
		destroyIcon.Call(s.done)
	}
	if s.due != nil {
		s.due.Stop()
	}
	// Closed at the first question with nothing chosen, there is nothing
	// for the tray to do.
	if s.w.kept().Role == "" && !s.w.opts.Service {
		postMessage.Call(s.w.app.window, closeMessage, 0, 0)
	}
}
