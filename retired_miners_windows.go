//go:build windows

package main

import (
	"fmt"
	"reflect"
	"strconv"
	"syscall"
	"unsafe"
)

var retiredWindow struct {
	h, list, summary, retention uintptr
	rows                        [][]string
}

var retiredColumnLabels = [...]string{"IP 地址", "矿机型号", "矿工名", "最后在线", "移入时间", "备注"}
var retiredColumnWidths = []int32{120, 145, 155, 150, 150, 190}

func editRetiredMinerDays() {
	a := desktop.app
	a.mu.Lock()
	days := a.config.retiredMinerDays()
	a.mu.Unlock()
	openTextDialog("下机记录保留天数", "", "输入 1–365 天。每条记录从移入「已下机」时开始计时，到期后自动清除。", strconv.Itoa(days), a.setRetiredMinerDays)
}

func openRetiredMiners() {
	if retiredWindow.h == 0 {
		instance := call(kernel, "GetModuleHandleW", 0)
		cls := wc{Size: uint32(unsafe.Sizeof(wc{})), Proc: syscall.NewCallback(retiredWindowProc), Instance: instance, Cursor: call(user, "LoadCursorW", 0, 32512), Name: wide("MineWatchRetiredMiners")}
		call(user, "RegisterClassExW", uintptr(unsafe.Pointer(&cls)))
		h := newNativeWindow(cls.Name, tr("已下机矿机"), 0x00cf0000, desktop.h, instance, 980, 475, 620, 275)
		if h == 0 {
			return
		}
		retiredWindow.h = h
		child := func(class string, style, id uintptr) uintptr {
			handle := call(user, "CreateWindowExW", 0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(""))), style|0x50010000, 0, 0, 0, 0, h, id, instance, 0)
			setControlFont(handle)
			return handle
		}
		retiredWindow.summary = child("STATIC", 0, 0)
		retiredWindow.retention = child("BUTTON", 0x0b, 1)
		retiredWindow.list = child("SysListView32", 0x0001004d, 2)
		send.Call(retiredWindow.list, 0x1036, 0, 0x10020)
		for i, name := range retiredColumnLabels {
			c := column{Mask: 7, Text: wide(tr(name)), Sub: int32(i)}
			send.Call(retiredWindow.list, 0x1061, uintptr(i), uintptr(unsafe.Pointer(&c)))
		}
		layoutRetiredMiners()
		applyNativeTheme()
	}
	refreshRetiredMinerLabels()
	call(user, "ShowWindow", retiredWindow.h, 5)
	call(user, "SetForegroundWindow", retiredWindow.h)
}

func layoutRetiredMiners() {
	w, h := canvasSize(retiredWindow.h)
	if w <= 0 || h <= 0 {
		return
	}
	place(retiredWindow.summary, 16, 20, w-188, 34)
	place(retiredWindow.retention, w-166, 16, 150, 34)
	place(retiredWindow.list, 16, 62, w-32, max(int32(52), h-78))
	setDisplayColumnWidths(retiredWindow.list, retiredColumnWidths)
}

func refreshRetiredMinerLabels() {
	if retiredWindow.h == 0 {
		return
	}
	txt(retiredWindow.h, tr("已下机矿机"))
	txt(retiredWindow.retention, tr("保留天数…"))
	for i, name := range retiredColumnLabels {
		setColumnText(retiredWindow.list, i, tr(name))
	}
	refreshRetiredMiners()
}

func refreshRetiredMiners() {
	if retiredWindow.h == 0 || retiredWindow.list == 0 {
		return
	}
	entries, days := desktop.app.retiredMinerList()
	summary := fmt.Sprintf(tr("已下机 %d 台 · 每条记录保留 %d 天"), len(entries), days)
	if value(retiredWindow.summary) != summary {
		txt(retiredWindow.summary, summary)
	}
	rows := make([][]string, 0, len(entries))
	const clock = "2006-01-02 15:04"
	for _, entry := range entries {
		d := entry.Device
		lastSeen := "—"
		if !d.LastSeen.IsZero() {
			lastSeen = d.LastSeen.Local().Format(clock)
		}
		rows = append(rows, []string{d.IP, d.Model, currentLanguage().workerDisplay(d), lastSeen, entry.At.Local().Format(clock), d.Note})
	}
	if reflect.DeepEqual(rows, retiredWindow.rows) {
		return
	}
	retiredWindow.rows = rows
	send.Call(retiredWindow.list, 0xb, 0, 0)
	send.Call(retiredWindow.list, 0x1009, 0, 0)
	for i, values := range rows {
		for j, text := range values {
			command := uintptr(0x1074)
			if j == 0 {
				command = 0x104d
			}
			row := item{Mask: 1, Index: int32(i), Sub: int32(j), Text: wide(text)}
			send.Call(retiredWindow.list, command, uintptr(i), uintptr(unsafe.Pointer(&row)))
		}
	}
	send.Call(retiredWindow.list, 0xb, 1, 0)
	invalidate.Call(retiredWindow.list, 0, 0)
}

func retiredWindowProc(h uintptr, m uint32, w, l uintptr) uintptr {
	if result, handled := displayMessage(h, m, w, l); handled {
		return result
	}
	switch m {
	case 5:
		if retiredWindow.list != 0 {
			layoutRetiredMiners()
		}
		return 0
	case 0x14:
		return 1
	case 15:
		paintUtilityWindow(h)
		return 0
	case 0x138:
		return glassLabelColor(w, l)
	case 0x2b:
		paintButton(l)
		return 1
	case 0x111:
		if w&65535 == 1 {
			editRetiredMinerDays()
		}
		return 0
	case 0x10:
		call(user, "DestroyWindow", h)
		return 0
	case 2:
		retiredWindow.h, retiredWindow.list, retiredWindow.summary, retiredWindow.retention = 0, 0, 0, 0
		retiredWindow.rows = nil
		return 0
	}
	return call(user, "DefWindowProcW", h, uintptr(m), w, l)
}
