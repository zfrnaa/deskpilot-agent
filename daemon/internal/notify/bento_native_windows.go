//go:build windows

package notify

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procShowWindow         = user32.NewProc("ShowWindow")
	procUpdateWindow       = user32.NewProc("UpdateWindow")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procBeginPaint         = user32.NewProc("BeginPaint")
	procEndPaint           = user32.NewProc("EndPaint")
	procFillRect           = user32.NewProc("FillRect")
	procDrawTextW          = user32.NewProc("DrawTextW")
	procSetTimer           = user32.NewProc("SetTimer")
	procKillTimer          = user32.NewProc("KillTimer")
	procSystemParamsInfoW  = user32.NewProc("SystemParametersInfoW")
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procCreateSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procSetBkMode          = gdi32.NewProc("SetBkMode")
	procSetTextColor       = gdi32.NewProc("SetTextColor")
	procCreateFontW        = gdi32.NewProc("CreateFontW")
	procRoundRect          = gdi32.NewProc("RoundRect")
	procCreatePen          = gdi32.NewProc("CreatePen")
)

const (
	bentoW = 320
	bentoH = 160

	wsPopup          = 0x80000000
	wsExTopMost      = 0x00000008
	wsExToolWindow   = 0x00000080
	wsExNoActivate   = 0x08000000
	swShowNoActivate = 4
	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmTimer          = 0x0113
	wmLButtonUp      = 0x0202
	spiGetWorkArea   = 0x0030
	idcArrow         = 32512
	transparentBk    = 1
	dtLeft           = 0x00000000
	dtRight          = 0x00000002
	dtCenter         = 0x00000001
	dtVCenter        = 0x00000004
	dtSingleLine     = 0x00000020
	dtWordBreak      = 0x00000010
	dtEndEllipsis    = 0x00008000
	psSolid          = 0
	fwNormal         = 400
	fwSemiBold       = 600
	fwBold           = 700
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type msgStruct struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

type bentoInstance struct {
	title     string
	body      string
	actionCmd string
	openRect  rect
	closeRect rect
}

func showNativeBento(title, body, actionCommand string) error {
	go func() {
		_ = showNativeBentoBlocking(title, body, actionCommand)
	}()
	return nil
}

func showNativeBentoBlocking(title, body, actionCommand string) error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		inst := &bentoInstance{
			title:     title,
			body:      body,
			actionCmd: actionCommand,
		}
		if actionCommand != "" {
			inst.openRect = rect{16, bentoH - 42, 16 + 178, bentoH - 14}
			inst.closeRect = rect{16 + 186, bentoH - 42, bentoW - 16, bentoH - 14}
		} else {
			inst.closeRect = rect{16, bentoH - 42, bentoW - 16, bentoH - 14}
		}

		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("DeskPilotBentoToast")
		cursor, _, _ := procLoadCursorW.Call(0, idcArrow)

		wndProc := syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
			switch msg {
			case wmPaint:
				var ps paintStruct
				hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
				paintBento(hdc, inst)
				procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
				return 0
			case wmLButtonUp:
				x := int32(lParam & 0xFFFF)
				y := int32((lParam >> 16) & 0xFFFF)
				if inst.actionCmd != "" && ptInRect(inst.openRect, x, y) {
					_ = exec.Command("cmd", "/c", "start", "", inst.actionCmd).Start()
					procDestroyWindow.Call(hwnd)
					return 0
				}
				if ptInRect(inst.closeRect, x, y) {
					procDestroyWindow.Call(hwnd)
					return 0
				}
				return 0
			case wmTimer:
				procKillTimer.Call(hwnd, 1)
				procDestroyWindow.Call(hwnd)
				return 0
			case wmDestroy:
				procPostQuitMessage.Call(0)
				return 0
			}
			ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
			return ret
		})

		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   wndProc,
			HInstance:     hInst,
			HCursor:       cursor,
			LpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		var wa rect
		procSystemParamsInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0)
		x := wa.Right - bentoW - 16
		y := wa.Bottom - bentoH - 16
		if wa.Right == 0 {
			x, y = 100, 100
		}

		winTitle, _ := syscall.UTF16PtrFromString("DeskPilot Alert")
		hwnd, _, _ := procCreateWindowExW.Call(
			wsExTopMost|wsExToolWindow|wsExNoActivate,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(winTitle)),
			wsPopup,
			uintptr(x), uintptr(y), bentoW, bentoH,
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			return nil
		}

		rgn, _, _ := procCreateRoundRectRgn.Call(0, 0, bentoW+1, bentoH+1, 24, 24)
		if rgn != 0 {
			procSetWindowRgn.Call(hwnd, rgn, 1)
		}

		procSetTimer.Call(hwnd, 1, 8000, 0)
		procShowWindow.Call(hwnd, swShowNoActivate)
		procUpdateWindow.Call(hwnd)

		var m msgStruct
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	return nil
}

func ptInRect(r rect, x, y int32) bool {
	return x >= r.Left && x <= r.Right && y >= r.Top && y <= r.Bottom
}

func makeFont(height int32, weight int32, face string) uintptr {
	f, _ := syscall.UTF16PtrFromString(face)
	h, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(f)),
	)
	return h
}

func drawText(hdc uintptr, text string, r rect, color uint32, flags uint32) {
	t, _ := syscall.UTF16FromString(text)
	procSetTextColor.Call(hdc, uintptr(color))
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&t[0])), uintptr(len(t)-1), uintptr(unsafe.Pointer(&r)), uintptr(flags))
}

func fillRoundBox(hdc uintptr, r rect, fillColor, borderColor uint32, radius int32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(fillColor))
	pen, _, _ := procCreatePen.Call(psSolid, 1, uintptr(borderColor))
	oldB, _, _ := procSelectObject.Call(hdc, brush)
	oldP, _, _ := procSelectObject.Call(hdc, pen)
	procRoundRect.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(radius), uintptr(radius))
	procSelectObject.Call(hdc, oldB)
	procSelectObject.Call(hdc, oldP)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)
}

func paintBento(hdc uintptr, inst *bentoInstance) {
	bgBrush, _, _ := procCreateSolidBrush.Call(0x00221b16) // #161b22
	full := rect{0, 0, bentoW, bentoH}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&full)), bgBrush)
	procDeleteObject.Call(bgBrush)
	procSetBkMode.Call(hdc, transparentBk)

	fBrand := makeFont(-11, fwBold, "Consolas")
	fTitle := makeFont(-15, fwSemiBold, "Segoe UI")
	fBody := makeFont(-12, fwNormal, "Segoe UI")
	fBtn := makeFont(-12, fwSemiBold, "Segoe UI")
	defer func() {
		procDeleteObject.Call(fBrand)
		procDeleteObject.Call(fTitle)
		procDeleteObject.Call(fBody)
		procDeleteObject.Call(fBtn)
	}()

	oldF, _, _ := procSelectObject.Call(hdc, fBrand)
	drawText(hdc, "DESKPILOT", rect{16, 14, 180, 30}, 0x00509df6, dtLeft|dtSingleLine)
	drawText(hdc, "just now", rect{180, 14, bentoW - 16, 30}, 0x009e948b, dtRight|dtSingleLine)

	procSelectObject.Call(hdc, fTitle)
	drawText(hdc, inst.title, rect{16, 36, bentoW - 16, 58}, 0x0079eaff, dtLeft|dtSingleLine|dtEndEllipsis)

	procSelectObject.Call(hdc, fBody)
	drawText(hdc, inst.body, rect{16, 60, bentoW - 16, 106}, 0x00d9d1c9, dtLeft|dtWordBreak|dtEndEllipsis)

	procSelectObject.Call(hdc, fBtn)
	if inst.actionCmd != "" {
		fillRoundBox(hdc, inst.openRect, 0x00509df6, 0x00509df6, 10)
		drawText(hdc, "Open Dashboard", inst.openRect, 0x00221b16, dtCenter|dtVCenter|dtSingleLine)
	}
	fillRoundBox(hdc, inst.closeRect, 0x002d2621, 0x003d3630, 10)
	drawText(hdc, "Dismiss", inst.closeRect, 0x00d9d1c9, dtCenter|dtVCenter|dtSingleLine)

	procSelectObject.Call(hdc, oldF)
}
