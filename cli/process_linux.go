package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const startField = 19

func lookUp(process int) (parent int, started string) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", process))
	if err != nil {
		return 0, ""
	}
	stat := string(raw)
	fields := strings.Fields(stat[strings.LastIndexByte(stat, ')')+1:])
	if len(fields) <= startField {
		return 0, ""
	}
	parent, _ = strconv.Atoi(fields[1])
	ticks, _ := strconv.ParseInt(fields[startField], 10, 64)
	return parent, startText(ticks, 0)
}

func programOf(process int) string {
	path, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", process))
	return path
}
