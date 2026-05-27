//go:build windows

package danmaku

import (
	"errors"
	"math"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/lxn/win"
)

const (
	windowClassName = "ZhiMuDanmakuWindow"
	timerID         = 1
	timerIntervalMS = 16
	hPadding        = 24
	vPadding        = 12
	errorClassExist = 1410
	maNoActivate    = 3
	ulwAlpha        = 0x00000002
	acSrcOver       = 0x00
)

var (
	errEmptyText      = errors.New("弹幕内容不能为空")
	errRegisterWindow error
	registerOnce      sync.Once
	windowProc        = syscall.NewCallback(danmakuWindowProc)
	windowMap         sync.Map
	globalTracks      trackPool
	user32DLL         = syscall.NewLazyDLL("user32.dll")
	procUpdateLayered = user32DLL.NewProc("UpdateLayeredWindow")
)

// Color represents danmaku text color.
type Color struct {
	R byte // Red channel.
	G byte // Green channel.
	B byte // Blue channel.
}

// Config controls danmaku rendering behavior.
type Config struct {
	FontSize     int     // Font size, default is 32.
	FontName     string  // Font face name.
	FontWeight   int     // Font weight, default is 700.
	Color        Color   // Text color.
	Opacity      byte    // Window opacity, default is 255.
	Speed        float64 // Move speed in pixels per second.
	TrackHeight  int     // Track height, default is font size plus padding.
	MarginTop    int     // Top margin before the first track.
	Shadow       bool    // Whether to render text shadow.
	ShadowColor  Color   // Shadow color.
	ShadowOffset int     // Shadow offset in pixels.
}

type virtualScreen struct {
	left   int
	top    int
	right  int
	bottom int
	width  int
	height int
}

type bulletWindow struct {
	hwnd        win.HWND
	text        string
	cfg         Config
	screen      virtualScreen
	fontHeight  int32
	textWidth   int
	textHeight  int
	windowWidth int
	windowH     int
	x           float64
	y           int
	speed       float64
	lastTick    time.Time
	release     func()
}

type trackPool struct {
	mu     sync.Mutex
	inUse  []bool
	cursor int
}

// Send shows one danmaku message across the virtual screen.
func Send(cfg Config, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errEmptyText
	}

	cfg = normalizeConfig(cfg)
	if err := ensureWindowClass(); err != nil {
		return err
	}

	screen := getVirtualScreen()
	if screen.width <= 0 || screen.height <= 0 {
		return errors.New("无法获取屏幕尺寸")
	}

	textWidth, textHeight, fontHeight, err := measureText(text, cfg)
	if err != nil {
		return err
	}

	windowWidth := textWidth + hPadding*2
	windowHeight := textHeight + vPadding*2
	trackHeight := cfg.TrackHeight
	if trackHeight < windowHeight+8 {
		trackHeight = windowHeight + 8
	}

	y, release := globalTracks.acquire(screen, trackHeight, cfg.MarginTop)
	item := &bulletWindow{
		text:        text,
		cfg:         cfg,
		screen:      screen,
		fontHeight:  fontHeight,
		textWidth:   textWidth,
		textHeight:  textHeight,
		windowWidth: windowWidth,
		windowH:     windowHeight,
		x:           float64(screen.right),
		y:           y,
		speed:       cfg.Speed,
		release:     release,
	}

	initErr := make(chan error, 1)
	go item.run(initErr)
	return <-initErr
}

func normalizeConfig(cfg Config) Config {
	if cfg.FontSize <= 0 {
		cfg.FontSize = 32
	}
	if cfg.FontName == "" {
		cfg.FontName = "Microsoft YaHei UI"
	}
	if cfg.FontWeight <= 0 {
		cfg.FontWeight = 700
	}
	if cfg.Color == (Color{}) {
		cfg.Color = Color{R: 0, G: 0, B: 0}
	}
	if cfg.Opacity == 0 {
		cfg.Opacity = 255
	}
	if cfg.Speed <= 0 {
		cfg.Speed = 120
	}
	if cfg.MarginTop < 0 {
		cfg.MarginTop = 0
	}
	if cfg.ShadowOffset < 0 {
		cfg.ShadowOffset = 0
	}
	if cfg.ShadowColor == (Color{}) {
		cfg.ShadowColor = Color{}
	}
	if cfg.ShadowOffset == 0 {
		cfg.ShadowOffset = 2
	}
	if cfg.TrackHeight <= 0 {
		cfg.TrackHeight = cfg.FontSize + 20
	}
	return cfg
}

func ensureWindowClass() error {
	registerOnce.Do(func() {
		hInstance := win.GetModuleHandle(nil)
		className := syscall.StringToUTF16Ptr(windowClassName)

		var wc win.WNDCLASSEX
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		wc.HInstance = hInstance
		wc.LpszClassName = className
		wc.LpfnWndProc = windowProc
		wc.HCursor = win.LoadCursor(0, win.MAKEINTRESOURCE(uintptr(win.IDC_ARROW)))
		wc.HbrBackground = 0

		if atom := win.RegisterClassEx(&wc); atom == 0 {
			lastErr := win.GetLastError()
			if lastErr != 0 && lastErr != errorClassExist {
				errRegisterWindow = syscall.Errno(lastErr)
			}
		}
	})
	return errRegisterWindow
}

func getVirtualScreen() virtualScreen {
	left := int(win.GetSystemMetrics(win.SM_XVIRTUALSCREEN))
	top := int(win.GetSystemMetrics(win.SM_YVIRTUALSCREEN))
	width := int(win.GetSystemMetrics(win.SM_CXVIRTUALSCREEN))
	height := int(win.GetSystemMetrics(win.SM_CYVIRTUALSCREEN))
	return virtualScreen{
		left:   left,
		top:    top,
		right:  left + width,
		bottom: top + height,
		width:  width,
		height: height,
	}
}

func measureText(text string, cfg Config) (int, int, int32, error) {
	screenDC := win.GetDC(0)
	if screenDC == 0 {
		return 0, 0, 0, errors.New("获取屏幕上下文失败")
	}
	defer win.ReleaseDC(0, screenDC)

	dpiY := win.GetDeviceCaps(screenDC, win.LOGPIXELSY)
	fontHeight := -win.MulDiv(int32(cfg.FontSize), dpiY, 72)
	font := createFont(cfg, fontHeight)
	if font == 0 {
		return 0, 0, 0, errors.New("创建字体失败")
	}
	defer win.DeleteObject(win.HGDIOBJ(font))

	oldObj := win.SelectObject(screenDC, win.HGDIOBJ(font))
	defer win.SelectObject(screenDC, oldObj)

	var size win.SIZE
	utf16Text := syscall.StringToUTF16(text)
	if len(utf16Text) == 0 {
		return 0, 0, 0, errEmptyText
	}
	if !win.GetTextExtentPoint32(screenDC, &utf16Text[0], int32(len(utf16Text)-1), &size) {
		return 0, 0, 0, errors.New("测量文字尺寸失败")
	}

	return int(size.CX), int(size.CY), fontHeight, nil
}

func createFont(cfg Config, fontHeight int32) win.HFONT {
	var logFont win.LOGFONT
	logFont.LfHeight = fontHeight
	logFont.LfWeight = int32(cfg.FontWeight)
	logFont.LfCharSet = win.DEFAULT_CHARSET
	logFont.LfOutPrecision = win.OUT_TT_PRECIS
	logFont.LfClipPrecision = win.CLIP_DEFAULT_PRECIS
	logFont.LfQuality = win.NONANTIALIASED_QUALITY
	logFont.LfPitchAndFamily = win.DEFAULT_PITCH | win.FF_DONTCARE

	fontName := syscall.StringToUTF16(cfg.FontName)
	if len(fontName) > 0 {
		copy(logFont.LfFaceName[:], fontName[:len(fontName)-1])
	}
	return win.CreateFontIndirect(&logFont)
}

func (p *trackPool) acquire(screen virtualScreen, trackHeight, marginTop int) (int, func()) {
	p.mu.Lock()
	defer p.mu.Unlock()

	usableHeight := screen.height - marginTop
	if usableHeight < trackHeight {
		usableHeight = trackHeight
	}
	trackCount := usableHeight / trackHeight
	if trackCount < 1 {
		trackCount = 1
	}

	if len(p.inUse) != trackCount {
		p.inUse = make([]bool, trackCount)
		p.cursor = 0
	}

	index := -1
	for i := 0; i < len(p.inUse); i++ {
		candidate := (p.cursor + i) % len(p.inUse)
		if !p.inUse[candidate] {
			index = candidate
			break
		}
	}
	if index == -1 {
		index = p.cursor % len(p.inUse)
	}

	p.inUse[index] = true
	p.cursor = (index + 1) % len(p.inUse)
	y := screen.top + marginTop + index*trackHeight

	var once sync.Once
	return y, func() {
		once.Do(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if index >= 0 && index < len(p.inUse) {
				p.inUse[index] = false
			}
		})
	}
}

func (b *bulletWindow) run(initErr chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className := syscall.StringToUTF16Ptr(windowClassName)
	title := syscall.StringToUTF16Ptr("ZhiMuDanmaku")
	hwnd := win.CreateWindowEx(
		win.WS_EX_LAYERED|win.WS_EX_TOPMOST|win.WS_EX_TOOLWINDOW|win.WS_EX_TRANSPARENT|win.WS_EX_NOACTIVATE,
		className,
		title,
		win.WS_POPUP,
		int32(math.Round(b.x)),
		int32(b.y),
		int32(b.windowWidth),
		int32(b.windowH),
		0,
		0,
		win.GetModuleHandle(nil),
		nil,
	)
	if hwnd == 0 {
		if b.release != nil {
			b.release()
		}
		initErr <- errors.New("创建弹幕窗口失败")
		return
	}

	b.hwnd = hwnd
	windowMap.Store(hwnd, b)
	b.lastTick = time.Now()

	if err := b.renderLayered(); err != nil {
		windowMap.Delete(hwnd)
		if b.release != nil {
			b.release()
		}
		win.DestroyWindow(hwnd)
		initErr <- err
		return
	}

	win.ShowWindow(hwnd, win.SW_SHOWNOACTIVATE)
	if win.SetTimer(hwnd, timerID, timerIntervalMS, 0) == 0 {
		windowMap.Delete(hwnd)
		if b.release != nil {
			b.release()
		}
		win.DestroyWindow(hwnd)
		initErr <- errors.New("启动弹幕动画失败")
		return
	}

	initErr <- nil

	var msg win.MSG
	for {
		ret := win.GetMessage(&msg, 0, 0, 0)
		if ret <= 0 {
			return
		}
		win.TranslateMessage(&msg)
		win.DispatchMessage(&msg)
	}
}

func (b *bulletWindow) updatePosition() {
	now := time.Now()
	elapsed := now.Sub(b.lastTick).Seconds()
	if elapsed <= 0 {
		return
	}
	b.lastTick = now
	b.x -= b.speed * elapsed

	if int(b.x)+b.windowWidth < b.screen.left {
		win.DestroyWindow(b.hwnd)
		return
	}

	win.SetWindowPos(
		b.hwnd,
		win.HWND_TOPMOST,
		int32(math.Round(b.x)),
		int32(b.y),
		0,
		0,
		win.SWP_NOSIZE|win.SWP_NOACTIVATE|win.SWP_SHOWWINDOW,
	)
}

func rgb(c Color) win.COLORREF {
	return win.RGB(byte(c.R), byte(c.G), byte(c.B))
}

func updateLayeredWindow(hwnd win.HWND, dstDC win.HDC, dstPt *win.POINT, size *win.SIZE, srcDC win.HDC, srcPt *win.POINT, colorKey uint32, blend *win.BLENDFUNCTION, flags uint32) bool {
	ret, _, _ := procUpdateLayered.Call(
		uintptr(hwnd),
		uintptr(dstDC),
		uintptr(unsafe.Pointer(dstPt)),
		uintptr(unsafe.Pointer(size)),
		uintptr(srcDC),
		uintptr(unsafe.Pointer(srcPt)),
		uintptr(colorKey),
		uintptr(unsafe.Pointer(blend)),
		uintptr(flags),
	)
	return ret != 0
}

func (b *bulletWindow) renderLayered() error {
	screenDC := win.GetDC(0)
	if screenDC == 0 {
		return errors.New("获取屏幕上下文失败")
	}
	defer win.ReleaseDC(0, screenDC)

	memDC := win.CreateCompatibleDC(screenDC)
	if memDC == 0 {
		return errors.New("创建内存画布失败")
	}
	defer win.DeleteDC(memDC)

	var bits unsafe.Pointer
	bitmapInfo := win.BITMAPINFOHEADER{
		BiSize:        uint32(unsafe.Sizeof(win.BITMAPINFOHEADER{})),
		BiWidth:       int32(b.windowWidth),
		BiHeight:      -int32(b.windowH),
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: win.BI_RGB,
	}
	bitmap := win.CreateDIBSection(memDC, &bitmapInfo, win.DIB_RGB_COLORS, &bits, 0, 0)
	if bitmap == 0 || bits == nil {
		return errors.New("创建弹幕位图失败")
	}
	defer win.DeleteObject(win.HGDIOBJ(bitmap))

	oldBitmap := win.SelectObject(memDC, win.HGDIOBJ(bitmap))
	defer win.SelectObject(memDC, oldBitmap)

	font := createFont(b.cfg, b.fontHeight)
	if font == 0 {
		return errors.New("创建字体失败")
	}
	defer win.DeleteObject(win.HGDIOBJ(font))

	oldFont := win.SelectObject(memDC, win.HGDIOBJ(font))
	defer win.SelectObject(memDC, oldFont)

	text := syscall.StringToUTF16(b.text)
	if len(text) == 0 {
		return errEmptyText
	}

	pixels := unsafe.Slice((*byte)(bits), b.windowWidth*b.windowH*4)
	output := make([]byte, len(pixels))
	baseX := int32(hPadding)
	baseY := int32(vPadding / 2)

	if b.cfg.Shadow {
		b.rasterizeText(memDC, pixels, output, text, baseX+int32(b.cfg.ShadowOffset), baseY+int32(b.cfg.ShadowOffset), b.cfg.ShadowColor)
	}
	b.rasterizeText(memDC, pixels, output, text, baseX, baseY, b.cfg.Color)
	copy(pixels, output)

	dstPt := win.POINT{X: int32(math.Round(b.x)), Y: int32(b.y)}
	srcPt := win.POINT{}
	size := win.SIZE{CX: int32(b.windowWidth), CY: int32(b.windowH)}
	blend := win.BLENDFUNCTION{
		BlendOp:             acSrcOver,
		SourceConstantAlpha: b.cfg.Opacity,
		AlphaFormat:         win.AC_SRC_ALPHA,
	}
	if !updateLayeredWindow(b.hwnd, screenDC, &dstPt, &size, memDC, &srcPt, 0, &blend, ulwAlpha) {
		return errors.New("更新弹幕窗口失败")
	}
	return nil
}

func (b *bulletWindow) rasterizeText(hdc win.HDC, pixels, output []byte, text []uint16, x, y int32, color Color) {
	clear(pixels)
	win.SetBkMode(hdc, win.TRANSPARENT)
	win.SetTextColor(hdc, win.RGB(255, 255, 255))
	win.TextOut(hdc, x, y, &text[0], int32(len(text)-1))

	for i := 0; i < len(pixels); i += 4 {
		alpha := pixels[i]
		if pixels[i+1] > alpha {
			alpha = pixels[i+1]
		}
		if pixels[i+2] > alpha {
			alpha = pixels[i+2]
		}
		if alpha == 0 {
			continue
		}
		blendPixel(output[i:i+4], color, alpha)
	}
}

func blendPixel(dst []byte, color Color, alpha byte) {
	srcA := int(alpha)
	invA := 255 - srcA

	srcB := int(color.B) * srcA / 255
	srcG := int(color.G) * srcA / 255
	srcR := int(color.R) * srcA / 255
	dstB := int(dst[0])
	dstG := int(dst[1])
	dstR := int(dst[2])
	dstA := int(dst[3])

	dst[0] = byte(srcB + dstB*invA/255)
	dst[1] = byte(srcG + dstG*invA/255)
	dst[2] = byte(srcR + dstR*invA/255)
	dst[3] = byte(srcA + dstA*invA/255)
}

func danmakuWindowProc(hwnd win.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	value, ok := windowMap.Load(hwnd)
	var item *bulletWindow
	if ok {
		item = value.(*bulletWindow)
	}

	switch msg {
	case win.WM_PAINT:
		if item != nil {
			var ps win.PAINTSTRUCT
			win.BeginPaint(hwnd, &ps)
			win.EndPaint(hwnd, &ps)
			return 0
		}
	case win.WM_TIMER:
		if item != nil && wParam == timerID {
			item.updatePosition()
			return 0
		}
	case win.WM_ERASEBKGND:
		return 1
	case win.WM_MOUSEACTIVATE:
		return maNoActivate
	case win.WM_NCHITTEST:
		return ^uintptr(0)
	case win.WM_DESTROY:
		if item != nil {
			win.KillTimer(hwnd, timerID)
			if item.release != nil {
				item.release()
			}
			windowMap.Delete(hwnd)
		}
		win.PostQuitMessage(0)
		return 0
	}

	return win.DefWindowProc(hwnd, msg, wParam, lParam)
}
