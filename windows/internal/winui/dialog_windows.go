package winui

import (
	"encoding/binary"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Task dialogs, Windows' own dialogs with a main instruction, a shield on
// the button that asks for an administrator and a progress bar, for
// switching the server to a service and back. They need common controls 6,
// which the app's manifest asks for; without them a message box stands in.

var comctl32 = windows.NewLazySystemDLL("comctl32.dll")
var taskDialogIndirect = comctl32.NewProc("TaskDialogIndirect")
var sendMessage = user32.NewProc("SendMessageW")

const (
	idOK     = 1
	idCancel = 2
	idClose  = 8

	tdWarningIcon     = 0xFFFF
	tdErrorIcon       = 0xFFFE
	tdInformationIcon = 0xFFFD
	tdShieldIcon      = 0xFFFC

	tdmClickButton      = 0x400 + 102
	tdmSetProgressPos   = 0x400 + 106
	tdmSetProgressRange = 0x400 + 105
	tdmSetElementText   = 0x400 + 108
	tdmEnableButton     = 0x400 + 111
	tdmSetShield        = 0x400 + 115
	tdeContent          = 0
	tdeMainInstruction  = 3
)

type dialogButton struct {
	id   int32
	text string
}

// dialog is one task dialog. timer runs every 200 ms on the dialog's
// thread while it shows.
type dialog struct {
	owner                               uintptr // the window it belongs to, or none
	title, instruction, content, footer string
	icon                                uintptr
	footerIcon                          uintptr // the footer's, as icon is the instruction's
	buttons                             []dialogButton
	common                              uint32 // 1 OK, 8 Cancel, 0x20 Close
	defaultButton                       int32
	shield                              int32 // the button that asks for an administrator
	progress                            bool
	timer                               func(d *dialog)
	hwnd                                uintptr
	texts                               []*uint16 // kept alive while it shows
}

var (
	dialogsMu   sync.Mutex
	dialogs     = map[uintptr]*dialog{}
	nextDialog  uintptr
	callbackPtr = syscall.NewCallback(dialogCallback)
)

func dialogCallback(hwnd uintptr, message uint32, w, l, ref uintptr) uintptr {
	dialogsMu.Lock()
	d := dialogs[ref]
	dialogsMu.Unlock()
	if d == nil {
		return 0
	}
	switch message {
	case 0: // TDN_CREATED
		d.hwnd = hwnd
		if d.shield != 0 {
			sendMessage.Call(hwnd, tdmSetShield, uintptr(d.shield), 1)
		}
		if d.progress {
			sendMessage.Call(hwnd, tdmSetProgressRange, 0, 1000<<16)
		}
	case 4: // TDN_TIMER
		if d.timer != nil {
			d.timer(d)
		}
	}
	return 0
}

// set changes the content or the main instruction while it shows.
func (d *dialog) set(element uintptr, text string) {
	p := u16(text)
	d.texts = append(d.texts, p)
	sendMessage.Call(d.hwnd, tdmSetElementText, element, uintptr(unsafe.Pointer(p)))
}

func (d *dialog) progressTo(perMille int) {
	sendMessage.Call(d.hwnd, tdmSetProgressPos, uintptr(perMille), 0)
}
func (d *dialog) click(id int32) { sendMessage.Call(d.hwnd, tdmClickButton, uintptr(id), 0) }

// show shows the dialog on this thread, which it locks, and returns the
// button chosen.
func (d *dialog) show() int32 {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if taskDialogIndirect.Find() != nil {
		return d.messageBox()
	}
	dialogsMu.Lock()
	nextDialog++
	ref := nextDialog
	dialogs[ref] = d
	dialogsMu.Unlock()
	defer func() { dialogsMu.Lock(); delete(dialogs, ref); dialogsMu.Unlock() }()

	put := func(b []byte, at int, v uintptr) { binary.LittleEndian.PutUint64(b[at:], uint64(v)) }
	str := func(s string) uintptr {
		if s == "" {
			return 0
		}
		p := u16(s)
		d.texts = append(d.texts, p)
		return uintptr(unsafe.Pointer(p))
	}
	// TASKDIALOG_BUTTON and TASKDIALOGCONFIG are byte-packed (pshpack1).
	buttons := make([]byte, 12*len(d.buttons)+1)
	for i, b := range d.buttons {
		binary.LittleEndian.PutUint32(buttons[12*i:], uint32(b.id))
		put(buttons, 12*i+4, str(b.text))
	}
	flags := uint32(0x8 | 0x1000000) // TDF_ALLOW_DIALOG_CANCELLATION, TDF_SIZE_TO_CONTENT
	if d.progress {
		flags |= 0x200 // TDF_SHOW_PROGRESS_BAR
	}
	if d.timer != nil {
		flags |= 0x800 // TDF_CALLBACK_TIMER
	}
	if d.common&(0x8|0x20) == 0 { // no Cancel or Close button: Esc does nothing
		flags &^= 0x8
	}
	title := d.title
	if title == "" {
		title = "WatchMyMedia"
	}
	cfg := make([]byte, 160)
	binary.LittleEndian.PutUint32(cfg[0:], 160)
	put(cfg, 4, d.owner)
	binary.LittleEndian.PutUint32(cfg[20:], flags)
	binary.LittleEndian.PutUint32(cfg[24:], d.common)
	put(cfg, 28, str(title))
	put(cfg, 36, d.icon)
	put(cfg, 44, str(d.instruction))
	put(cfg, 52, str(d.content))
	binary.LittleEndian.PutUint32(cfg[60:], uint32(len(d.buttons)))
	if len(d.buttons) > 0 {
		put(cfg, 64, uintptr(unsafe.Pointer(&buttons[0])))
	}
	binary.LittleEndian.PutUint32(cfg[72:], uint32(d.defaultButton))
	put(cfg, 124, d.footerIcon)
	put(cfg, 132, str(d.footer))
	put(cfg, 140, callbackPtr)
	put(cfg, 148, ref)
	var chosen int32
	r, _, _ := taskDialogIndirect.Call(uintptr(unsafe.Pointer(&cfg[0])), uintptr(unsafe.Pointer(&chosen)), 0, 0)
	runtime.KeepAlive(buttons)
	runtime.KeepAlive(d)
	if r != 0 {
		return d.messageBox()
	}
	return chosen
}

// messageBox stands in for a task dialog: OK goes to the first button.
func (d *dialog) messageBox() int32 {
	if d.progress {
		for d.timer != nil && !d.done() {
			windows.SleepEx(200, false)
			d.timer(d)
		}
		return idClose
	}
	text := d.instruction
	if d.content != "" {
		text += "\n\n" + d.content
	}
	if d.footer != "" {
		text += "\n\n" + d.footer
	}
	style := uintptr(0x40) // MB_ICONINFORMATION
	if d.icon == tdWarningIcon || d.icon == tdErrorIcon {
		style = 0x30
	}
	if len(d.buttons) > 0 && d.common != 0 {
		style |= 1 // MB_OKCANCEL
	}
	r, _, _ := messageBox.Call(d.owner, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16("WatchMyMedia"))), style)
	if r == 1 && len(d.buttons) > 0 {
		return d.buttons[0].id
	}
	return idCancel
}

// finish closes a progress dialog from its timer.
func (d *dialog) finish() {
	if d.hwnd != 0 && d.hwnd != ^uintptr(0) {
		d.click(idClose)
	}
	d.hwnd = ^uintptr(0)
}

func (d *dialog) done() bool { return d.hwnd == ^uintptr(0) }
