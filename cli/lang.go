package main

import (
	"os"
	"strings"
	"sync"
)

var korean = sync.OnceValue(func() bool {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(name); value != "" && value != "C" && value != "POSIX" && !strings.HasPrefix(value, "C.") {
			return strings.HasPrefix(value, "ko")
		}
	}
	return systemKorean()
})

func say(ko, en string) string {
	if korean() {
		return ko
	}
	return en
}
