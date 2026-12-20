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

// Setup's controls.
const (
	idStep = 1001 + iota
	idMark
	idHeading
	idBody
	idChoiceServer
	idChoiceWorker
	idChoiceServerNote
	idChoiceWorkerNote
	idBusy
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
	idFix
	idBack
	idOther
	idPrimary
)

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
// stand beside its mark.
const setupLeft, setupWidth, markWidth = 14, 272, 14

func setupTemplate() []byte {
	const left, width = setupLeft, setupWidth
	button := func(id uint16, x, cx int16) control {
		return control{id: id, class: classButton, style: wsTabStop | bsPushButton, x: x, y: 190, cx: cx, cy: 14}
	}
	note := func(id uint16, y int16, style uint32) control {
		return control{id: id, class: classStatic, style: style | ssLeft | ssNoPrefix, x: left + 12, y: y, cx: width - 12, cy: 18}
	}
	return template("WatchMyMedia", 300, 212, []control{
		{id: idStep, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 10, cx: width, cy: 9},
		{id: idMark, class: classStatic, style: ssIcon, x: left, y: 23, cx: 10, cy: 10},
		{id: idHeading, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 21, cx: width, cy: 18},
		{id: idBody, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 42, cx: width, cy: 32},
		// The first question's two choices, each with a line under it. The
		// lines come after both, so the arrow keys move between the two.
		{id: idChoiceServer, class: classButton, style: wsTabStop | wsGroup | bsAutoRadio, x: left, y: 80, cx: width, cy: 10},
		{id: idChoiceWorker, class: classButton, style: bsAutoRadio, x: left, y: 114, cx: width, cy: 10},
		note(idChoiceServerNote, 92, wsGroup),
		note(idChoiceWorkerNote, 126, 0),
		{id: idBusy, class: "msctls_progress32", style: pbsMarquee, x: left, y: 78, cx: width, cy: 6},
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
		{id: idFix, class: classButton, style: wsTabStop | bsPushButton, x: left, y: 166, cx: 130, cy: 14},
		button(idBack, left, 56),
		button(idOther, 106, 86),
		button(idPrimary, 196, 90),
	})
}

func (s *setupWindow) init(*window) {
	s.fonts()
	s.sizeRows(idList)
	s.send(idBusy, pbmSetMarquee, 1, 30)
	s.send(idWait, pbmSetMarquee, 1, 30)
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

// fonts are the page's bigger and bolder ones, for the window's DPI.
func (s *setupWindow) fonts() {
	s.font(idHeading, 160, true)
	s.font(idCode, 340, true)
	s.font(idChoiceServer, 100, true)
	s.font(idChoiceWorker, 100, true)
	s.font(idRowLabels, 100, true)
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
	s.screen = sc
	s.setText(idStep, sc.Step)
	s.setText(idHeading, sc.Heading)
	s.setText(idBody, sc.Body)
	// A fault's mark, Windows' own, with its words beside it; a page of
	// words alone lets them run down to the buttons.
	indent, tall := int16(0), int16(32)
	if icon := markIcons()[sc.Mark]; icon != 0 {
		s.send(idMark, stmSetIcon, icon, 0)
		indent = markWidth
	}
	if !sc.List && sc.Code == "" && sc.Note == "" && len(sc.Rows) == 0 && len(sc.Options) == 0 && !sc.Busy && sc.Hint == "" {
		tall = 112 // to just above the buttons under it
	}
	s.show(indent != 0, idMark)
	s.place(idHeading, setupLeft+indent, 21, setupWidth-indent, 18)
	s.place(idBody, setupLeft+indent, 42, setupWidth-indent, tall)
	choices := len(sc.Options) == 2
	if choices {
		s.setText(idChoiceServer, sc.Options[0].Title)
		s.setText(idChoiceServerNote, sc.Options[0].Note)
		s.setText(idChoiceWorker, sc.Options[1].Title)
		s.setText(idChoiceWorkerNote, sc.Options[1].Note)
	}
	s.show(choices, idChoiceServer, idChoiceWorker, idChoiceServerNote, idChoiceWorkerNote)
	s.show(sc.Busy, idBusy)
	s.show(sc.List, idList)
	s.show(sc.List && s.setup.Typing, idAddress)
	s.setText(idUnder, sc.Under.Text)
	s.setText(idUnderNote, sc.UnderNote)
	s.show(sc.Under.Act != worker.ActNone, idUnder, idUnderNote)
	s.setText(idCode, sc.Code)
	s.show(sc.Code != "", idCode)
	s.setText(idNote, sc.Note)
	s.show(sc.Note != "", idNote)
	s.show(sc.Spin, idWait)
	s.setText(idHint, sc.Hint)
	s.show(sc.Hint != "", idHint)
	var labels, values []string
	for _, r := range sc.Rows {
		labels, values = append(labels, r[0]), append(values, r[1])
	}
	s.setText(idRowLabels, strings.Join(labels, "\n"))
	s.setText(idRowValues, strings.Join(values, "\n"))
	s.show(len(sc.Rows) > 0, idRowLabels, idRowValues)
	other := sc.Other
	if other.Act == worker.ActAddress && s.setup.Typing {
		other = worker.Button{}
	}
	for id, b := range map[uint16]worker.Button{idFix: sc.Fix, idOther: other, idPrimary: sc.Primary} {
		s.setText(id, b.Text)
		s.shield(id, b.Shield)
		s.show(b.Act != worker.ActNone, id)
	}
	// On the first launch, Quit stands where Back does.
	back := "Back"
	if sc.Quit {
		back = "Quit"
	}
	s.setText(idBack, back)
	s.show(sc.Back || sc.Quit, idBack)
	// The list is also looked for under the first question, which names a
	// server it found.
	if sc.List || choices {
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
	// The default button is the page's own.
	sendMessage.Call(s.hwnd, 0x401 /* DM_SETDEFID */, idPrimary, 0)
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
	if sel < 0 && len(found) == 1 && !found[0].Behind() {
		sel = 0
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
		return true
	case wmDrawItem:
		d := *(**drawItem)(unsafe.Pointer(&lp)) // the message's DRAWITEMSTRUCT
		if d.CtlID != idList || int(int32(d.ItemID)) < 0 || int(d.ItemID) >= len(s.listed) {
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
		// Enter: the page's own button, when it shows.
		if s.visible(idPrimary) && s.enabled(idPrimary) {
			s.act(s.screen.Primary.Act)
		}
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
	case idFix:
		s.act(s.screen.Fix.Act)
	case idOther:
		s.act(s.screen.Other.Act)
	case idPrimary:
		s.act(s.screen.Primary.Act)
	case idBack:
		if s.screen.Quit {
			s.act(worker.ActQuit)
			break
		}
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
		go w.do(notRetested, func(ctx context.Context) error {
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
			w.do(notSaved, func(ctx context.Context) error { return w.c.Change(ctx, worker.Settings{AutoUpdate: &on}) })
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
	if s.due != nil {
		s.due.Stop()
	}
	// Closed at the first question with nothing chosen, there is nothing
	// for the tray to do.
	if s.w.kept().Role == "" && !s.w.opts.Service {
		postMessage.Call(s.w.app.window, closeMessage, 0, 0)
	}
}
