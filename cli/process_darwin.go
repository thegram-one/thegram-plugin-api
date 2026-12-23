package main

import (
	"bytes"

	"golang.org/x/sys/unix"
)

const countSize = 4

func lookUp(process int) (parent int, started string) {
	held, err := unix.SysctlKinfoProc("kern.proc.pid", process)
	if err != nil {
		return 0, ""
	}
	at := held.Proc.P_starttime
	return int(held.Eproc.Ppid), startText(at.Sec, int64(at.Usec))
}

func programOf(process int) string {
	raw, err := unix.SysctlRaw("kern.procargs2", process)
	if err != nil || len(raw) < countSize {
		return ""
	}
	path, _, _ := bytes.Cut(raw[countSize:], []byte{0})
	return string(path)
}
