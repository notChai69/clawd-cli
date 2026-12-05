//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

func procRunning(name string) bool {
	c := exec.Command("tasklist", "/FI", "IMAGENAME eq "+name+".exe", "/NH", "/FO", "CSV")
	hideWindow(c)
	out, _ := c.Output()
	return strings.Contains(strings.ToLower(string(out)), strings.ToLower(name)+".exe")
}

func killTree(pid int) {
	c := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	hideWindow(c)
	_ = c.Run()
}

var (
	jobOnce sync.Once
	jobH    windows.Handle
)

// jobAdd — процесс в job object с KILL_ON_JOB_CLOSE: закрыли окно clawd — серверы умерли вместе с ним.
func jobAdd(pid int) {
	jobOnce.Do(func() {
		h, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(h)
			return
		}
		jobH = h
	})
	if jobH == 0 {
		return
	}
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(p)
	_ = windows.AssignProcessToJobObject(jobH, p)
}
