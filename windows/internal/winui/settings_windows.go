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
	idSetHead = 1101 + iota
	idSetSub
	idTake
	idPlaysLabel
	idPlays
	idServerLabel
	idServerName
	idChange
	idNameLabel
	idName
	idStartsLabel
	idStarts
	idShield
	idAwake
	idAwakeShield
	idLogs
	idUseServer
	idLeave
	idVersion
	idNoticeBody
	idNoticePrimary
	idNoticeOther
)

// noticeHeight is the room, in dialog units, a fault's words and buttons
// take under the heading; the controls under it move down by as much.
const noticeHeight = 50

// belowNotice are the controls a notice moves down.
var belowNotice = []uint16{idTake, idPlaysLabel, idPlays, idServerLabel, idServerName, idChange, idNameLabel, idName,
	idStartsLabel, idStarts, idShield, idAwake, idAwakeShield, idLogs, idUseServer, idLeave, idVersion, idCancel}

type settingsWindow struct {
	*window
	w *workerUI
	// The window thread's own: what the controls show, so a change made
	// here isn't sent back, and a name being typed isn't replaced.
	plays  int
	starts worker.Starts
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
	s := &settingsWindow{w: w, plays: -1, starts: -1}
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

func settingsTemplate() []byte {
	const left, labels, field, width = 14, 92, 106, 266
	label := func(id uint16, y int16, text string) control {
		return control{id: id, class: classStatic, text: text, style: ssLeft | ssNoPrefix, x: left, y: y + 2, cx: labels, cy: 10}
	}
	return template("WatchMyMedia worker", 280, 214, []control{
		{id: idSetHead, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 10, cx: width - left, cy: 14},
		{id: idSetSub, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 25, cx: width - left, cy: 10},
		// A fault after joining: what it is and its fix, in place of the
		// second line, shown by render.
		{id: idNoticeBody, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 26, cx: width - left, cy: 40},
		{id: idNoticePrimary, class: classButton, style: wsTabStop | bsPushButton, x: left, y: 69, cx: 104, cy: 14},
		{id: idNoticeOther, class: classButton, style: wsTabStop | bsPushButton, x: left + 108, y: 69, cx: 104, cy: 14},
		{id: idTake, class: classButton, text: "Take new plays", style: wsTabStop | wsGroup | bsAutoCheck, x: left, y: 44, cx: width - left, cy: 12},
		label(idPlaysLabel, 62, "Plays at once"),
		{id: idPlays, class: classComboBox, style: wsTabStop | wsVScroll | cbsDropList, x: field, y: 62, cx: width - field, cy: 160},
		label(idServerLabel, 82, "Server"),
		{id: idServerName, class: classStatic, style: ssLeft | ssNoPrefix | ssEditControl, x: field, y: 84, cx: width - field - 54, cy: 10},
		{id: idChange, class: classButton, text: "Change…", style: wsTabStop | bsPushButton, x: width - 50, y: 81, cx: 50, cy: 14},
		label(idNameLabel, 102, "Name"),
		{id: idName, class: classEdit, style: wsTabStop | wsBorder | esAutoHScroll, x: field, y: 101, cx: width - field, cy: 14},
		label(idStartsLabel, 122, "Starts"),
		{id: idStarts, class: classComboBox, style: wsTabStop | wsVScroll | cbsDropList, x: field, y: 121, cx: width - field - 14, cy: 60},
		{id: idShield, class: classStatic, style: ssIcon, x: width - 10, y: 122, cx: 10, cy: 10},
		// It stays awake while it converts, whatever this says.
		{id: idAwake, class: classButton, text: "Keep this PC awake on power, ready to convert", style: wsTabStop | bsAutoCheck, x: left, y: 142, cx: width - left - 14, cy: 12},
		{id: idAwakeShield, class: classStatic, style: ssIcon, x: width - 10, y: 143, cx: 10, cy: 10},
		{id: idLogs, class: classButton, text: "Show logs", style: wsTabStop | bsPushButton, x: left, y: 164, cx: 70, cy: 14},
		{id: idUseServer, class: classButton, text: "Use as a server…", style: wsTabStop | bsPushButton, x: left + 74, y: 164, cx: 84, cy: 14},
		{id: idLeave, class: classButton, style: wsTabStop | bsPushButton, x: left + 162, y: 164, cx: width - left - 162, cy: 14},
		{id: idVersion, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 192, cx: 150, cy: 10},
		// Not the default button: Enter in the name sends it.
		{id: idCancel, class: classButton, text: "Close", style: wsTabStop | bsPushButton, x: width - 60, y: 189, cx: 60, cy: 14},
	})
}

func (s *settingsWindow) init(*window) {
	s.font(idSetHead, 130, true)
	s.send(idName, emLimitText, 60, 0)
	for _, c := range worker.StartsChoices(displayName()) {
		s.send(idStarts, cbAddString, 0, uintptr(unsafe.Pointer(u16(c))))
	}
	// Windows' shield beside Starts: the service needs an administrator.
	if icon := smallShield(); icon != 0 {
		s.send(idShield, stmSetIcon, icon, 0)
		s.send(idAwakeShield, stmSetIcon, icon, 0)
	}
	// The service's Keep awake is the PC's, and needs one too.
	s.show(s.w.opts.Service, idAwakeShield)
	s.setText(idVersion, "WatchMyMedia "+s.w.app.version)
	s.render()
	setForeground.Call(s.hwnd)
}

func (s *settingsWindow) render() {
	w := s.w
	v := w.c.View()
	st := v.Status
	head, sub := worker.Describe(v, w.installing())
	n, noticed := worker.Setup{}.Notice(v, worker.Details{Service: w.opts.Service})
	if noticed && w.installing().Running == "" {
		head, sub = n.Heading, ""
	} else {
		n, noticed = worker.Notice{}, false
	}
	s.notice = n
	s.setText(idSetHead, head)
	s.setText(idSetSub, sub)
	s.setText(idNoticeBody, n.Body)
	for id, b := range map[uint16]worker.Button{idNoticePrimary: n.Primary, idNoticeOther: n.Other} {
		s.setText(id, b.Text)
		s.shield(id, b.Shield)
		s.show(b.Act != worker.ActNone, id)
	}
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
	have := v.Have && st.Joined()
	s.check(idTake, have && !st.Paused && st.State != worker.StatePaused)
	if st.MeasuredPlays != s.plays || s.send(idPlays, cbGetCurSel, 0, 0) != uintptr(worker.PlaysIndex(st.MaxPlays)) {
		s.plays = st.MeasuredPlays
		s.send(idPlays, cbReset, 0, 0)
		for _, c := range worker.PlaysChoices(st.MeasuredPlays) {
			s.send(idPlays, cbAddString, 0, uintptr(unsafe.Pointer(u16(c))))
		}
		s.send(idPlays, cbSetCurSel, uintptr(worker.PlaysIndex(st.MaxPlays)), 0)
	}
	server := "Not chosen yet"
	if st.Server.Address != "" {
		server = st.ServerName()
	}
	s.setText(idServerName, server)
	if call(getFocus) != s.item(idName) {
		s.setText(idName, st.Name)
	}
	s.enable(have, idTake, idPlays, idName)
	if starts := w.starts(); starts != s.starts {
		s.starts = starts
		s.send(idStarts, cbSetCurSel, uintptr(starts), 0)
	}
	s.check(idAwake, w.keepAwakeSetting())
	s.setText(idLeave, "Leave "+st.ServerName()+"…")
	s.shield(idLeave, w.opts.Service)
	s.enable(have, idLeave)
}

func (s *settingsWindow) message(_ *window, msg uint32, _, _ uintptr) bool {
	switch msg {
	case msgRefresh:
		s.render()
		return true
	case msgFonts:
		s.font(idSetHead, 130, true)
		return true
	}
	return false
}

func (s *settingsWindow) command(_ *window, id, code uint16) bool {
	w := s.w
	switch {
	case id == idPlays && code == cbnSelChange:
		n := worker.PlaysAt(int(s.send(idPlays, cbGetCurSel, 0, 0)))
		go w.do(func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{MaxPlays: &n}) })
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
	case code != bnClicked:
		return false
	case id == idTake:
		paused := !s.checked(idTake)
		go w.do(func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{Paused: &paused}) })
	case id == idChange:
		w.openSetup(worker.StepServer)
	case id == idAwake:
		on := s.checked(idAwake)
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
	case id == idNoticePrimary:
		w.fix(s.notice.Primary.Act)
	case id == idNoticeOther:
		w.fix(s.notice.Other.Act)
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
	go s.w.do(func(ctx context.Context) error { return s.w.c.Change(ctx, worker.Settings{Name: &name}) })
}
