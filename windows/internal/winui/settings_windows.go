package winui

import (
	"context"
	"errors"
	"strings"
	"unsafe"

	"watchmymedia/windows/internal/worker"
)

// Settings is everything setup chose for the worker, to change later: the
// plays it takes, its server, its name and when it starts. The server's
// worker page changes the same settings; the worker program keeps both
// sides in step and says so in its status.

// Settings' controls.
const (
	idSetTitle = 1101 + iota
	idSetIcon
	idSetDot
	idSetHead
	idSetSub
	idOpen
	idNoticeBody
	idNotice0
	idNotice1
	idConverting
	idTakeLabel
	idTakeHelp
	idTake
	idPlaysLabel
	idPlaysHelp
	idPlays
	idServerLabel
	idServerHelp
	idChange
	idThisPC
	idNameLabel
	idNameHelp
	idName
	idStartsLabel
	idStartsHelp
	idShield
	idStartsAdmin
	idStarts
	idAwakeLabel
	idAwakeHelp
	idAwakeShield
	idAwake
	idUpdateLabel
	idUpdateHelp
	idUpdate
	idLogs
	idUseServer
	idLeave
)

// noticeHeight is the room, in dialog units, a fault's words and buttons
// take under the heading; the controls under it move down by as much.
const noticeHeight = 50

// belowNotice are the controls a notice moves down.
var belowNotice = []uint16{idConverting, idTakeLabel, idTakeHelp, idTake, idPlaysLabel, idPlaysHelp, idPlays,
	idServerLabel, idServerHelp, idChange, idThisPC, idNameLabel, idNameHelp, idName, idStartsLabel, idStartsHelp,
	idShield, idStartsAdmin, idStarts, idAwakeLabel, idAwakeHelp, idAwakeShield, idAwake, idUpdateLabel, idUpdateHelp,
	idUpdate, idLogs, idUseServer, idLeave}

// The labels and their lines, set in bold and plain.
var (
	settingsLabels   = []uint16{idTakeLabel, idPlaysLabel, idServerLabel, idNameLabel, idStartsLabel, idAwakeLabel, idUpdateLabel}
	settingsHeadings = []uint16{idConverting, idThisPC}
	// needsServer are the rows that need a server joined, greyed without
	// one: their labels and lines as well as their controls.
	needsServer = []uint16{idTakeLabel, idTakeHelp, idTake, idPlaysLabel, idPlaysHelp, idPlays,
		idNameLabel, idNameHelp, idName, idUpdateLabel, idUpdateHelp, idUpdate, idLeave}
	// noticeIDs are a fault's fixes, left to right.
	noticeIDs = [...]uint16{idNotice0, idNotice1}
)

// Where the status's words start, after the app's icon, and its second
// line and a notice's words and fixes, under the dot.
const statusIcon, statusDot, statusText = 22, 10, 22 + 10

// playsShown is how many of Plays at once's choices its list shows
// before it scrolls.
const playsShown = 9

type settingsWindow struct {
	*window
	w *workerUI
	// The window thread's own: what the controls show, so a change made
	// here isn't sent back, and a name being typed isn't replaced.
	plays   string // the plays list as shown
	starts  worker.Starts
	icon    uintptr // the app's, at the status's size
	dotSize int     // the status's dot, in pixels
	// notice is the fault shown at the top, if any; noticed, whether the
	// controls under it have moved down for it.
	notice  worker.Notice
	noticed bool
}

// openSettings shows Settings, or brings it forward.
func (w *workerUI) openSettings() {
	w.mu.Lock()
	if s := w.settings; s != nil {
		w.mu.Unlock()
		showWindow.Call(s.hwnd, 9)
		setForeground.Call(s.hwnd)
		return
	}
	s := &settingsWindow{w: w, starts: -1}
	s.window = &window{tmpl: settingsTemplate(), init: s.init, command: s.command, message: s.message}
	w.settings = s
	w.mu.Unlock()
	go func() {
		s.run()
		w.mu.Lock()
		w.settings = nil
		w.mu.Unlock()
	}()
}

// settingsTemplate: the status and Open server at the top, then two
// groups of rows, each a label with a line under it and its control at
// the right; Show logs and the ways out at the foot. Every change applies
// at once, so there is no OK; Esc and the title bar's close button close
// it.
func settingsTemplate() []byte {
	const left, right, field, labels = 14, 326, 200, 180
	text := func(id uint16, y, cy int16) control {
		return control{id: id, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: y, cx: labels, cy: cy}
	}
	// row is a label, the line under it, and the control at the right.
	row := func(label, help uint16, y int16, ctl control) []control {
		ctl.y += y
		return []control{text(label, y, 10), text(help, y+10, 10), ctl}
	}
	// A switch: Win32 has none, so a check box, with On or Off before the
	// box as Windows Settings words a switch.
	toggle := func(id uint16) control {
		return control{id: id, class: classButton, style: wsTabStop | bsAutoCheck | bsLeftText | bsRight, x: right - 40, y: 3, cx: 40, cy: 12}
	}
	controls := []control{
		{id: idSetTitle, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 8, cx: right - left, cy: 16},
		// The status: the app's icon, the dot of the state's colour, and
		// the menu's two lines.
		{id: idSetIcon, class: classStatic, style: ssIcon | ssCenterImage, x: left, y: 30, cx: 18, cy: 18},
		{id: idSetDot, class: classStatic, style: ssIcon | ssCenterImage, x: left + statusIcon, y: 30, cx: statusDot, cy: 10},
		{id: idSetHead, class: classStatic, style: ssLeft | ssNoPrefix, x: left + statusText, y: 30, cx: right - left - statusText - 76, cy: 10},
		{id: idSetSub, class: classStatic, style: ssLeft | ssNoPrefix, x: left + statusIcon, y: 42, cx: right - left - statusIcon - 76, cy: 10},
		{id: idOpen, class: classButton, style: wsTabStop | bsPushButton, x: right - 70, y: 32, cx: 70, cy: 14},
		// A fault after joining: what it is and its fixes, in place of the
		// second line, shown by render.
		{id: idNoticeBody, class: classStatic, style: ssLeft | ssNoPrefix, x: left + statusIcon, y: 42, cx: right - left - statusIcon, cy: 34},
		{id: idNotice0, class: classButton, style: wsTabStop | bsPushButton, x: left + statusIcon, y: 80, cx: 104, cy: 14},
		{id: idNotice1, class: classButton, style: wsTabStop | bsPushButton, x: left + statusIcon + 110, y: 80, cx: 104, cy: 14},
		text(idConverting, 62, 12),
	}
	controls = append(controls, row(idTakeLabel, idTakeHelp, 78, toggle(idTake))...)
	controls = append(controls, row(idPlaysLabel, idPlaysHelp, 102,
		control{id: idPlays, class: classComboBox, style: wsTabStop | wsVScroll | cbsDropList, x: field, y: 2, cx: right - field, cy: 160})...)
	controls = append(controls, row(idServerLabel, idServerHelp, 126,
		control{id: idChange, class: classButton, style: wsTabStop | bsPushButton, x: right - 50, y: 2, cx: 50, cy: 14})...)
	controls = append(controls, text(idThisPC, 152, 12))
	controls = append(controls, row(idNameLabel, idNameHelp, 168,
		control{id: idName, class: classEdit, style: wsTabStop | wsBorder | esAutoHScroll, x: field, y: 2, cx: right - field, cy: 14})...)
	// Starts' line is two, and the shield's sentence a third.
	controls = append(controls,
		text(idStartsLabel, 192, 10),
		text(idStartsHelp, 202, 18),
		control{id: idShield, class: classStatic, style: ssIcon, x: left, y: 220, cx: 10, cy: 10},
		control{id: idStartsAdmin, class: classStatic, style: ssLeft | ssNoPrefix, x: left + 12, y: 221, cx: labels - 12, cy: 10},
		control{id: idStarts, class: classComboBox, style: wsTabStop | wsVScroll | cbsDropList, x: field, y: 194, cx: right - field, cy: 60},
	)
	// The service's Keep awake is the PC's, and needs an administrator.
	awake := row(idAwakeLabel, idAwakeHelp, 238, toggle(idAwake))
	awake = append(awake, control{id: idAwakeShield, class: classStatic, style: ssIcon, x: right - 48, y: 241, cx: 10, cy: 10})
	controls = append(controls, awake...)
	controls = append(controls, row(idUpdateLabel, idUpdateHelp, 262, toggle(idUpdate))...)
	controls = append(controls,
		control{id: idLogs, class: classButton, style: wsTabStop | bsPushButton, x: left, y: 292, cx: 60, cy: 14},
		control{id: idUseServer, class: classButton, style: wsTabStop | bsPushButton, x: right - 208, y: 292, cx: 84, cy: 14},
		control{id: idLeave, class: classButton, style: wsTabStop | bsPushButton, x: right - 120, y: 292, cx: 120, cy: 14},
	)
	return template("WatchMyMedia Settings", 340, 314, controls)
}

func (s *settingsWindow) init(*window) {
	s.fonts()
	s.send(idName, emLimitText, 60, 0)
	for _, c := range worker.StartsChoices(displayName()) {
		s.send(idStarts, cbAddString, 0, uintptr(unsafe.Pointer(u16(c))))
	}
	// Windows' shield: Before anyone signs in needs an administrator.
	if icon := smallShield(); icon != 0 {
		s.send(idShield, stmSetIcon, icon, 0)
		s.send(idAwakeShield, stmSetIcon, icon, 0)
	}
	s.show(s.w.opts.Service, idAwakeShield)
	s.send(idPlays, cbSetMinVisible, playsShown, 0)
	s.render()
	setForeground.Call(s.hwnd)
}

// fonts are the title's, the headings' and the labels', for the window's
// DPI.
func (s *settingsWindow) fonts() {
	s.font(idSetTitle, 160, true)
	s.font(idSetHead, 100, true)
	for _, id := range settingsHeadings {
		s.font(id, 115, true)
	}
	for _, id := range settingsLabels {
		s.font(id, 100, true)
	}
	// The app's icon, at the size the status has for it.
	if s.icon != 0 {
		destroyIcon.Call(s.icon)
	}
	px, _ := s.pixels(18, 0)
	s.icon = call(loadImage, module(), 1, 1, uintptr(px), uintptr(px), 0)
	s.send(idSetIcon, stmSetIcon, s.icon, 0)
	_, dotPx := s.pixels(0, 10)
	s.dotSize = int(dotPx)
}

func (s *settingsWindow) render() {
	w := s.w
	v := w.c.View()
	st := v.Status
	words := worker.SettingsWords(st)
	status := worker.SettingsStatus(v, w.installing(), localTime)
	head, sub, tone := status.Head, status.Sub, status.Tone
	n, noticed := worker.Setup{}.Notice(v, worker.Details{Service: w.opts.Service})
	if noticed && w.installing().Running == "" {
		head, sub, tone = n.Heading, "", worker.ToneWarn
		if n.Mark == worker.MarkError {
			tone = worker.ToneErr
		}
	} else {
		n, noticed = worker.Notice{}, false
	}
	s.notice = n
	s.send(idSetDot, stmSetIcon, toneIcon(tone, s.dotSize), 0)
	for id, t := range map[uint16]string{idSetTitle: words.Title, idSetHead: head, idSetSub: sub, idOpen: words.Open,
		idConverting: words.Converting, idThisPC: words.ThisPC,
		idTakeLabel: words.Take, idTakeHelp: words.TakeHelp, idPlaysLabel: words.Plays, idPlaysHelp: words.PlaysHelp,
		idServerLabel: words.Server, idServerHelp: words.ServerHelp, idChange: words.Change,
		idNameLabel: words.Name, idNameHelp: words.NameHelp, idStartsLabel: words.Starts, idStartsHelp: words.StartsHelp,
		idStartsAdmin: words.StartsAdmin, idAwakeLabel: words.Awake, idAwakeHelp: words.AwakeHelp,
		idUpdateLabel: words.Update, idUpdateHelp: words.UpdateHelp,
		idLogs: words.Logs, idUseServer: words.UseServer, idLeave: words.Leave} {
		s.setText(id, t)
	}
	s.setText(idNoticeBody, n.Body)
	// The fault's fixes, left to right, each as wide as its words; Enter
	// presses the one the fault has as its default.
	var widths []int16
	def := uintptr(idOK)
	for i, b := range n.Acts[:min(len(n.Acts), len(noticeIDs))] {
		widths = append(widths, s.button(noticeIDs[i], b))
		if b.Default {
			def = uintptr(noticeIDs[i])
		}
	}
	for i, x := range row(14+statusIcon, widths...) {
		s.place(noticeIDs[i], x, 80, widths[i], buttonHeight)
	}
	for i, id := range noticeIDs {
		s.show(i < len(widths), id)
	}
	sendMessage.Call(s.hwnd, 0x401 /* DM_SETDEFID */, def, 0)
	s.show(noticed, idNoticeBody)
	s.show(!noticed, idSetSub)
	if noticed != s.noticed {
		s.noticed = noticed
		dy := int16(noticeHeight)
		if !noticed {
			dy = -dy
		}
		s.shift(dy, belowNotice...)
	}
	_, web := worker.WebAddress(st.Server.Address)
	s.enable(web && st.State != worker.StateUnreachable, idOpen)
	have := v.Have && st.Joined()
	s.toggle(idTake, have && !st.Paused && st.State != worker.StatePaused)
	choices := worker.PlaysChoices(st.MeasuredPlays, st.MaxPlays)
	if list := strings.Join(choices, "\n"); list != s.plays || s.send(idPlays, cbGetCurSel, 0, 0) != uintptr(worker.PlaysIndex(st.MaxPlays)) {
		s.plays = list
		s.send(idPlays, cbReset, 0, 0)
		for _, c := range choices {
			s.send(idPlays, cbAddString, 0, uintptr(unsafe.Pointer(u16(c))))
		}
		s.send(idPlays, cbSetCurSel, uintptr(worker.PlaysIndex(st.MaxPlays)), 0)
	}
	if call(getFocus) != s.item(idName) {
		s.setText(idName, st.Name)
	}
	s.enable(have, needsServer...)
	if starts := w.starts(); starts != s.starts {
		s.starts = starts
		s.send(idStarts, cbSetCurSel, uintptr(starts), 0)
	}
	s.toggle(idAwake, w.keepAwakeSetting())
	s.toggle(idUpdate, st.AutoUpdates())
	s.shield(idLeave, w.opts.Service)
}

// toggle sets a switch, and the word beside it.
func (s *settingsWindow) toggle(id uint16, on bool) {
	s.check(id, on)
	s.setText(id, worker.OnOff(on))
}

func (s *settingsWindow) message(_ *window, msg uint32, _, lp uintptr) bool {
	switch msg {
	case msgRefresh:
		s.render()
		return true
	case msgFonts:
		s.fonts()
		s.render()
		return true
	case wmNotify:
		// Leave's words in red, as a way out that can't be undone.
		nm := *(**nmCustomDraw)(unsafe.Pointer(&lp))
		if nm.ID != idLeave || nm.Code != nmCustomDrawCode {
			return false
		}
		s.result(redWords(nm, s.w.opts.Service))
		return true
	}
	return false
}

func (s *settingsWindow) command(_ *window, id, code uint16) bool {
	w := s.w
	switch {
	case id == idPlays && code == cbnSelChange:
		n := worker.PlaysAt(int(s.send(idPlays, cbGetCurSel, 0, 0)))
		go w.do(s.hwnd, notSaved, func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{MaxPlays: &n}) })
	case id == idStarts && code == cbnSelChange:
		to := worker.Starts(s.send(idStarts, cbGetCurSel, 0, 0))
		// It shows what the PC does until the change is made.
		s.starts = -1
		go func() {
			w.changeStarts(s.hwnd, to)
			s.post(msgRefresh, 0)
		}()
	case id == idName && code == enKillFocus:
		s.rename()
	case id == idOK: // Enter in the name
		s.rename()
	case (id == idNotice0 || id == idNotice1) && call(getFocus) == s.item(idName):
		// Enter in the name, which Windows gives the default button: a
		// click would have taken the focus to the button.
		s.rename()
	case code != bnClicked:
		return false
	case id == idTake:
		paused := !s.checked(idTake)
		s.setText(idTake, worker.OnOff(!paused))
		go w.do(s.hwnd, notSaved, func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{Paused: &paused}) })
	case id == idUpdate:
		on := s.checked(idUpdate)
		s.setText(idUpdate, worker.OnOff(on))
		go func() {
			w.do(s.hwnd, notSaved, func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{AutoUpdate: &on}) })
			// It shows what the program kept.
			s.post(msgRefresh, 0)
		}()
	case id == idOpen:
		go openServer(w.c.View().Status.Server.Address)
	case id == idChange:
		w.openSetup(worker.StepServer)
	case id == idAwake:
		on := s.checked(idAwake)
		s.setText(idAwake, worker.OnOff(on))
		go func() {
			if err := w.setKeepAwakeSetting(on); err != nil && !errors.Is(err, errQuiet) {
				Error(err)
			}
			// It shows what was kept, which a declined change isn't.
			s.post(msgRefresh, 0)
			postMessage.Call(w.app.window, statusMessage, 0, 0)
		}()
	case id == idLogs:
		w.showLogs()
	case id == idUseServer:
		go w.toServer(s.hwnd)
	case id == idLeave:
		go w.leave(s.hwnd)
	case id == idNotice0 || id == idNotice1:
		if i := int(id - idNotice0); i < len(s.notice.Acts) {
			w.fix(s.notice.Acts[i].Act)
		}
	default:
		return false
	}
	return true
}

// rename sends the name typed, once it changed.
func (s *settingsWindow) rename() {
	name := strings.TrimSpace(s.text(idName))
	v := s.w.c.View()
	if name == "" || !v.Have || name == v.Status.Name {
		return
	}
	go s.w.do(s.hwnd, notSaved, func(ctx context.Context) error { return s.w.c.Change(ctx, worker.Settings{Name: &name}) })
}
