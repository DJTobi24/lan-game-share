package main

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Symbol neben der Uhr mit Menü und Windows-Benachrichtigungen, direkt über die Windows-API.

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	pNotifyIcon    = shell32.NewProc("Shell_NotifyIconW")
	pRegisterClass = user32.NewProc("RegisterClassExW")
	pCreateWindow  = user32.NewProc("CreateWindowExW")
	pDefWindowProc = user32.NewProc("DefWindowProcW")
	pGetMessage    = user32.NewProc("GetMessageW")
	pDispatch      = user32.NewProc("DispatchMessageW")
	pPostMessage   = user32.NewProc("PostMessageW")
	pRegisterMsg   = user32.NewProc("RegisterWindowMessageW")
	pLoadImage     = user32.NewProc("LoadImageW")
	pGetCursorPos  = user32.NewProc("GetCursorPos")
	pCreateMenu    = user32.NewProc("CreatePopupMenu")
	pAppendMenu    = user32.NewProc("AppendMenuW")
	pTrackMenu     = user32.NewProc("TrackPopupMenu")
	pDestroyMenu   = user32.NewProc("DestroyMenu")
	pForeground    = user32.NewProc("SetForegroundWindow")
	pFindWindow    = user32.NewProc("FindWindowW")
	pShowWindow    = user32.NewProc("ShowWindow")
	pIsIconic      = user32.NewProc("IsIconic")
)

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            windows.GUID
	BalloonIcon     uintptr
}

type wndClass struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct{ X, Y int32 }

type winMsg struct {
	Wnd     uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

const (
	nimAdd, nimModify, nimDelete               = 0, 1, 2
	nifMessage, nifIcon, nifTip, nifInfo       = 1, 2, 4, 0x10
	wmTray                                     = 0x8001
	wmLButtonUp, wmRButtonUp, balloonUserClick = 0x202, 0x205, 0x405
)

type tray struct {
	mu         sync.Mutex
	wnd        uintptr
	icon, big  uintptr
	tip        string
	open, quit func()
	ok         bool
	ready      chan struct{}
}

func u16(dst []uint16, s string) {
	r := windows.StringToUTF16(s) // endet mit 0
	if len(r) > len(dst) {
		r = r[:len(dst)-1]
		if n := len(r); r[n-1] >= 0xD800 && r[n-1] < 0xDC00 { // kein halbes Zeichen stehen lassen
			r = r[:n-1]
		}
	}
	clear(dst)
	copy(dst, r)
}

// startTray kehrt sofort zurück. Windows kann für das Symbol einige Sekunden brauchen,
// darauf darf das Programm weder beim Start noch beim Beenden warten.
func startTray(open, quit func()) *tray {
	t := &tray{open: open, quit: quit, tip: "LAN Game Share", ready: make(chan struct{})}
	go func() {
		runtime.LockOSThread() // Fenster und Nachrichten gehören zu diesem Thread
		ok := t.create()
		close(t.ready)
		if !ok {
			return
		}
		var m winMsg
		for {
			r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			pDispatch.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return t
}

func (t *tray) create() bool {
	var inst windows.Handle
	windows.GetModuleHandleEx(0, nil, &inst)
	name, _ := windows.UTF16PtrFromString("LanGameShareTray")
	taskbar, _ := windows.UTF16PtrFromString("TaskbarCreated")
	created, _, _ := pRegisterMsg.Call(uintptr(unsafe.Pointer(taskbar)))
	proc := syscall.NewCallback(func(wnd, msg, w, l uintptr) uintptr {
		switch {
		case msg == wmTray:
			switch l & 0xffff {
			case wmLButtonUp, balloonUserClick:
				go t.open()
			case wmRButtonUp:
				t.menu(wnd)
			}
			return 0
		case msg == created && created != 0: // Explorer wurde neu gestartet
			t.add()
			return 0
		}
		r, _, _ := pDefWindowProc.Call(wnd, msg, w, l)
		return r
	})
	wc := wndClass{WndProc: proc, Instance: uintptr(inst), ClassName: name}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, _ := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return false
	}
	res, _ := windows.UTF16PtrFromString("APP") // Icon aus der exe
	load := func(size uintptr) uintptr {
		h, _, _ := pLoadImage.Call(uintptr(inst), uintptr(unsafe.Pointer(res)), 1, size, size, 0)
		return h
	}
	t.icon, t.big = load(32), load(48)
	wnd, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, uintptr(inst), 0)
	if wnd == 0 {
		return false
	}
	t.mu.Lock()
	t.wnd = wnd
	t.mu.Unlock()
	t.add()
	return true
}

func (t *tray) call(op uintptr, d *notifyIconData) bool {
	d.Size, d.Wnd, d.ID = uint32(unsafe.Sizeof(*d)), t.wnd, 1
	r, _, _ := pNotifyIcon.Call(op, uintptr(unsafe.Pointer(d)))
	return r != 0
}

func (t *tray) add() {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := &notifyIconData{Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTray, Icon: t.icon}
	u16(d.Tip[:], t.tip)
	t.ok = t.call(nimAdd, d)
}

func (t *tray) setTip(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.wnd == 0 || s == t.tip {
		return
	}
	t.tip = s
	d := &notifyIconData{Flags: nifTip}
	u16(d.Tip[:], s)
	t.call(nimModify, d)
}

func (t *tray) notify(title, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.wnd == 0 {
		return
	}
	d := &notifyIconData{Flags: nifInfo, BalloonIcon: t.big}
	if t.big != 0 {
		d.InfoFlags = 4 | 0x20 // eigenes, großes Icon
	}
	u16(d.Info[:], text)
	u16(d.InfoTitle[:], title)
	t.call(nimModify, d)
}

func (t *tray) close() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.wnd != 0 {
			t.call(nimDelete, &notifyIconData{})
		}
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

func (t *tray) menu(wnd uintptr) {
	m, _, _ := pCreateMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	item := func(id, flags uintptr, s string) {
		p, _ := windows.UTF16PtrFromString(s)
		pAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(p)))
	}
	item(1, 0, "Öffnen")
	item(0, 0x800, "") // Trennlinie
	item(2, 0, "Beenden")
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pForeground.Call(wnd) // sonst schließt sich das Menü nicht beim Klick daneben
	r, _, _ := pTrackMenu.Call(m, 0x100|0x80|0x2, uintptr(p.X), uintptr(p.Y), 0, wnd, 0)
	pPostMessage.Call(wnd, 0, 0, 0)
	switch r {
	case 1:
		go t.open()
	case 2:
		go t.quit()
	}
}

// focusUI holt ein schon offenes Programmfenster nach vorn.
func focusUI() bool {
	class, _ := windows.UTF16PtrFromString("Chrome_WidgetWin_1") // Edge und Chrome
	title, _ := windows.UTF16PtrFromString("LAN Game Share")
	h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
	if h == 0 {
		return false
	}
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, 9)
	}
	r, _, _ := pForeground.Call(h)
	return r != 0
}
