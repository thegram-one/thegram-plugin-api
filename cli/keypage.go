package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	keyPageLimit = 5 * time.Minute
	keyFormMost  = 4 << 10
)

//go:embed key.html
var keyForm string

// keyFromBrowser takes the API key on a page of this computer, so that it never passes through the agent that runs the program.
func keyFromBrowser(server string, open func(page string) bool) (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	host, path := listener.Addr().String(), "/"+rand.Text()
	given := make(chan string, 1)
	web := &http.Server{ReadHeaderTimeout: dialLimit * 10, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		header := w.Header()
		header.Set("Content-Type", "text/html; charset=utf-8")
		header.Set("Cache-Control", "no-store")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
		if r.Method != http.MethodPost {
			_, _ = w.Write([]byte(keyPage(server, "", false)))
			return
		}
		if r.Header.Get("Origin") != "http://"+host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, keyFormMost)
		key := strings.TrimSpace(r.PostFormValue("key"))
		if err := checkKey(server, key); err != nil {
			_, _ = w.Write([]byte(keyPage(server, err.Error(), false)))
			return
		}
		_, _ = w.Write([]byte(keyPage(server, "", true)))
		select {
		case given <- key:
		default:
		}
	})}
	go func() { _ = web.Serve(listener) }()
	defer func() {
		ending, cancel := context.WithTimeout(context.Background(), endLimit)
		defer cancel()
		_ = web.Shutdown(ending)
	}()
	page := "http://" + host + path
	if !open(page) {
		return "", errNoBrowser
	}
	fmt.Printf("%s\n  %s\n\n", say("브라우저에 연 페이지에 API 키를 넣어 주세요. 5분 동안 기다려요.", "Enter the API key on the page opened in the browser. It waits five minutes."), page)
	select {
	case key := <-given:
		return key, nil
	case <-time.After(keyPageLimit):
		return "", errors.New(say("5분 안에 API 키를 받지 못했어요. 다시 실행해 주세요", "no API key was entered within five minutes; run it again"))
	}
}

var errNoBrowser = errors.New("no browser")

func keyPage(server, problem string, done bool) string {
	shown, hidden := "", " hidden"
	form, end := shown, hidden
	if done {
		form, end = hidden, shown
	}
	language := "en"
	if korean() {
		language = "ko"
	}
	return strings.NewReplacer(
		"{language}", language,
		"{form}", form,
		"{end}", end,
		"{title}", say("이 컴퓨터를 Thegram에 연결", "Connect this computer to Thegram"),
		"{make}", say("API 키 만들기", "Create an API key"),
		"{page}", html.EscapeString(strings.TrimSuffix(server, "/")+keysPage),
		"{label}", say("만든 키를 여기에 붙여 넣어 주세요", "Paste the key here"),
		"{note}", say("키는 이 컴퓨터에만 저장되고 에이전트에게는 보이지 않아요.", "The key is kept on this computer only. Your agent does not see it."),
		"{connect}", say("연결", "Connect"),
		"{problem}", html.EscapeString(problem),
		"{done}", say("키를 받았어요. 이 창을 닫고 에이전트로 돌아가세요.", "The key was received. Close this window and go back to your agent."),
	).Replace(keyForm)
}
