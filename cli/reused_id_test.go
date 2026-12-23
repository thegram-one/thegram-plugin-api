package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

type writer func([]byte)

func (f writer) Write(raw []byte) (int, error) {
	f(raw)
	return len(raw), nil
}

func TestACallThatEndsLeavesTheNextOneWithItsNumberAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inside, in := io.Pipe()
		answers := 0
		bot := newRelay("http://thegram.test", "claude", fixed("good"), writer(func([]byte) {
			if answers++; answers == 1 {
				_, _ = io.WriteString(in, call(1, "second")+"\n")
				synctest.Wait()
			}
		}))
		bot.client.Transport = transport(func(request *http.Request) (*http.Response, error) {
			select {
			case <-time.After(time.Second):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{}}`))}, nil
			case <-request.Context().Done():
				return nil, request.Context().Err()
			}
		})
		done := make(chan error, 1)
		go func() { done <- bot.serve(t.Context(), inside) }()
		_, _ = io.WriteString(in, call(1, "first")+"\n")
		time.Sleep(5 * time.Second)
		in.Close()
		if err := <-done; err != nil || answers != 2 {
			t.Fatalf("%d answers to 2 calls: %v", answers, err)
		}
	})
}
