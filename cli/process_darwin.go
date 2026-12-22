package main

import "golang.org/x/sys/unix"

func lookUp(process int) (parent int, started string) {
	held, err := unix.SysctlKinfoProc("kern.proc.pid", process)
	if err != nil {
		return 0, ""
	}
	at := held.Proc.P_starttime
	return int(held.Eproc.Ppid), startText(at.Sec, int64(at.Usec))
}
