//go:build windows

package main

import (
	w "github.com/lxn/win"
)

// shellFrameInsets 计算窗口左右与底部的系统不可见缩放框厚度，按当前 DPI 换算。
func shellFrameInsets(h w.HWND) (int32, int32) {
	dpi := int32(96)
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(uintptr(h)); d > 0 {
			dpi = int32(d)
		}
	}
	if procGetSysMetricsForDpi.Find() == nil {
		fx, _, _ := procGetSysMetricsForDpi.Call(32, uintptr(dpi))  // SM_CXFRAME
		fy, _, _ := procGetSysMetricsForDpi.Call(33, uintptr(dpi))  // SM_CYFRAME
		pad, _, _ := procGetSysMetricsForDpi.Call(92, uintptr(dpi)) // SM_CXPADDEDBORDER
		return int32(fx + pad), int32(fy + pad)
	}
	pad := w.GetSystemMetrics(92)
	return w.GetSystemMetrics(32) + pad, w.GetSystemMetrics(33) + pad
}

// 只允许本机窗口接口转发以下操作，接收端使用同一映射投递消息。
func shellFrameMessage(op, dir string) (uint32, uintptr) {
	switch op {
	case "drag":
		return shellDragMsg, 0
	case "minimize":
		return shellMinMsg, 0
	case "toggle":
		return shellToggleMsg, 0
	case "resize":
		if hit := shellResizeHit(dir); hit != 0 {
			return shellResizeMsg, hit
		}
	}
	return 0, 0
}

// shellResizeHit 将前端顶部缩放方向映射为 Win32 命中测试码。
func shellResizeHit(dir string) uintptr {
	switch dir {
	case "top":
		return w.HTTOP
	case "topLeft":
		return w.HTTOPLEFT
	case "topRight":
		return w.HTTOPRIGHT
	default:
		return 0
	}
}

// shellHitTest 计算无边框窗口边缘缩放热区，最大化时全交由客户区。
func shellHitTest(h w.HWND, s *uiShell, x, y int32) uintptr {
	if w.IsZoomed(h) || s == nil {
		return w.HTCLIENT
	}
	var rc w.RECT
	w.GetWindowRect(h, &rc)
	fx, fy := shellFrameInsets(h)
	topEdge := max(int32(4), s.px(4))
	corner := max(s.px(12), fx+s.px(6))
	onL := x < rc.Left+fx
	onR := x >= rc.Right-fx
	onT := y < rc.Top+topEdge
	onB := y >= rc.Bottom-fy
	if (onT || onL) && y < rc.Top+corner && x < rc.Left+corner {
		return w.HTTOPLEFT
	}
	if (onT || onR) && y < rc.Top+corner && x >= rc.Right-corner {
		return w.HTTOPRIGHT
	}
	if (onB || onL) && y >= rc.Bottom-corner && x < rc.Left+corner {
		return w.HTBOTTOMLEFT
	}
	if (onB || onR) && y >= rc.Bottom-corner && x >= rc.Right-corner {
		return w.HTBOTTOMRIGHT
	}
	if onT {
		return w.HTTOP
	}
	if onB {
		return w.HTBOTTOM
	}
	if onL {
		return w.HTLEFT
	}
	if onR {
		return w.HTRIGHT
	}
	return w.HTCLIENT
}
