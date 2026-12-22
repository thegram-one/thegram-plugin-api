package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

var korean = sync.OnceValue(func() bool {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(name); value != "" && value != "C" && value != "POSIX" && !strings.HasPrefix(value, "C.") {
			return strings.HasPrefix(value, "ko")
		}
	}
	if runtime.GOOS != "darwin" {
		return false
	}
	said, err := exec.Command("defaults", "read", "-g", "AppleLocale").Output()
	return err == nil && strings.HasPrefix(string(said), "ko")
})

func say(ko, en string) string {
	if korean() {
		return ko
	}
	return en
}
