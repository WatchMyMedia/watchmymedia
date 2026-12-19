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
	idHeading
	idBody
	idChoiceServer
	idChoiceWorker
	idBusy
	idList
	idAddress
	idCode
	idNote
	idRowLabels
	idRowValues
	idFix
	idBack
	idOther
	idPrimary
)

const (
	bsCommandLink = 0xe
	bcmSetNote    = 0x1609
)

// How long setup looks for servers before it says none answered.
const lookFor = 6 * time.Second

type setupWindow struct {
	*window
	w *workerUI
	// The rest is the window thread's own.
	setup   worker.Setup
	screen  worker.Screen
	typing  bool // the address box shows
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

func setupTemplate() []byte {
	const left, width = 14, 272
	button := func(id uint16, x, cx int16) control {
		return control{id: id, class: classButton, style: wsTabStop | bsPushButton, x: x, y: 190, cx: cx, cy: 14}
	}
	return template("Set up WatchMyMedia", 300, 212, []control{
		{id: idStep, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 10, cx: width, cy: 9},
		{id: idHeading, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 21, cx: width, cy: 18},
		{id: idBody, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 42, cx: width, cy: 32},
		{id: idChoiceServer, class: classButton, style: wsTabStop | wsGroup | bsCommandLink, x: left, y: 80, cx: width, cy: 40},
		{id: idChoiceWorker, class: classButton, style: wsTabStop | bsCommandLink, x: left, y: 124, cx: width, cy: 40},
		{id: idBusy, class: "msctls_progress32", style: pbsMarquee, x: left, y: 78, cx: width, cy: 6},
		{id: idList, class: classListBox, style: wsTabStop | wsGroup | wsBorder | wsVScroll | lbsNotify | lbsNoIntegral, x: left, y: 90, cx: width, cy: 54},
		{id: idAddress, class: classEdit, style: wsTabStop | wsBorder | esAutoHScroll, x: left, y: 148, cx: width, cy: 14},
		{id: idCode, class: classStatic, style: ssCenter | ssNoPrefix, x: left, y: 86, cx: width, cy: 36},
		{id: idNote, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 128, cx: width, cy: 26},
		{id: idRowLabels, class: classStatic, style: ssLeft | ssNoPrefix, x: left, y: 82, cx: 70, cy: 48},
		{id: idRowValues, class: classStatic, style: ssLeft | ssNoPrefix, x: left + 74, y: 82, cx: width - 74, cy: 48},
		{id: idFix, class: classButton, style: wsTabStop | bsPushButton, x: left, y: 166, cx: 130, cy: 14},
		button(idBack, left, 56),
		button(idOther, 106, 86),
		button(idPrimary, 196, 90),
	})
}

func (s *setupWindow) init(*window) {
	s.font(idHeading, 160, true)
	s.font(idCode, 340, true)
	s.setText(idChoiceServer, "Run my media server")
	s.send(idChoiceServer, bcmSetNote, 0, uintptr(unsafe.Pointer(u16("Keep your library on this PC and stream it to your phones, TVs and browsers."))))
	s.setText(idChoiceWorker, "Help a server convert video")
	s.send(idChoiceWorker, bcmSetNote, 0, uintptr(unsafe.Pointer(u16("This PC converts video for a WatchMyMedia server on your network, so it can stream to more people at once."))))
	s.send(idBusy, pbmSetMarquee, 1, 30)
	s.send(idAddress, emLimitText, 200, 0)
	s.send(idAddress, emSetCueBnr, 1, uintptr(unsafe.Pointer(u16("The server's address, such as 192.168.1.20"))))
	s.setText(idBack, "Back")
	s.render()
	setForeground.Call(s.hwnd)
}

func (s *setupWindow) front() {
	showWindow.Call(s.hwnd, 9) // SW_RESTORE
	setForeground.Call(s.hwnd)
}

// render shows the page for the worker's latest view.
func (s *setupWindow) render() {
	v := s.w.c.View()
	s.setup.Install, s.setup.Left = s.w.installing(), s.w.leftServer()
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
	sc := s.setup.Screen(page, v, worker.Details{Person: displayName(), Starts: s.w.starts(), AppVersion: s.w.app.version, Service: s.w.opts.Service, Now: time.Now()})
	s.screen = sc
	s.setText(idStep, sc.Step)
	s.setText(idHeading, sc.Heading)
	s.setText(idBody, sc.Body)
	s.show(sc.Choices, idChoiceServer, idChoiceWorker)
	s.show(sc.Busy, idBusy)
	s.show(sc.List, idList)
	s.show(sc.List && s.typing, idAddress)
	s.setText(idCode, sc.Code)
	s.show(sc.Code != "", idCode)
	s.setText(idNote, sc.Note)
	s.show(sc.Note != "", idNote)
	var labels, values []string
	for _, r := range sc.Rows {
		labels, values = append(labels, r[0]), append(values, r[1])
	}
	s.setText(idRowLabels, strings.Join(labels, "\n"))
	s.setText(idRowValues, strings.Join(values, "\n"))
	s.show(len(sc.Rows) > 0, idRowLabels, idRowValues)
	other := sc.Other
	if other.Act == worker.ActAddress && s.typing {
		other = worker.Button{}
	}
	for id, b := range map[uint16]worker.Button{idFix: sc.Fix, idOther: other, idPrimary: sc.Primary} {
		s.setText(id, b.Text)
		s.shield(id, b.Shield)
		s.show(b.Act != worker.ActNone, id)
	}
	s.show(sc.Back, idBack)
	if sc.List {
		s.listServers()
		s.startBrowsing()
		s.enable(s.chosen() != nil, idPrimary)
	} else {
		s.stopBrowsing()
		s.enable(true, idPrimary)
	}
	// The default button is the page's own.
	sendMessage.Call(s.hwnd, 0x401 /* DM_SETDEFID */, idPrimary, 0)
}

// chosen is the server picked in the list or typed in, or none.
func (s *setupWindow) chosen() *worker.Server {
	if s.typing {
		if addr, ok := worker.ParseAddress(s.text(idAddress)); ok {
			return &worker.Server{Address: addr}
		}
		return nil
	}
	i := int(int32(s.send(idList, lbGetCurSel, 0, 0)))
	if i < 0 || i >= len(s.listed) {
		return nil
	}
	return &s.listed[i]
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
	s.browsed.Lock()
	found := worker.Merge(s.found, s.w.c.View().Status.Servers)
	s.browsed.Unlock()
	if s.listed != nil && slices.Equal(found, s.listed) {
		return
	}
	picked := s.chosen()
	s.send(idList, lbReset, 0, 0)
	s.listed = found
	sel := -1
	for i, f := range found {
		label := f.Label()
		if f.Name != "" {
			label += "  ·  " + f.Host()
		}
		s.send(idList, lbAddString, 0, uintptr(unsafe.Pointer(u16(label))))
		if picked != nil && !s.typing && (f.ID != "" && f.ID == picked.ID || f.Address == picked.Address) {
			sel = i
		}
	}
	if sel < 0 && len(found) == 1 {
		sel = 0
	}
	s.send(idList, lbSetCurSel, uintptr(sel), 0)
	s.setup.Found = len(found)
}

func (s *setupWindow) message(_ *window, msg uint32, wp, _ uintptr) bool {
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
		s.font(idHeading, 160, true)
		s.font(idCode, 340, true)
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
	case idChoiceServer:
		s.act(worker.ActServer)
	case idChoiceWorker:
		s.act(worker.ActWorker)
	case idFix:
		s.act(s.screen.Fix.Act)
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
	case s.screen.List && s.typing:
		s.typing = false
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
	case worker.ActServer:
		go w.toServer(s.hwnd)
	case worker.ActWorker:
		s.setup.Role, s.setup.At = worker.RoleWorker, 0
	case worker.ActAddress:
		// From a refusal, it's the server's own address that's asked for.
		s.setup.At, s.typing = worker.StepServer, true
		s.render()
		s.focus(idAddress)
		return
	case worker.ActContinue:
		c := s.chosen()
		if c == nil {
			return
		}
		chosen := *c
		s.setup.Server, s.setup.At, s.setup.Processor = &chosen, 0, false
		s.typing = false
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
		addr := v.Status.Server.Address
		if addr == "" && s.setup.Server != nil {
			addr = s.setup.Server.Address
		}
		go OpenURL(worker.ApproveURL(addr, v.Status.Code))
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
		go w.do(func(ctx context.Context) error {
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
