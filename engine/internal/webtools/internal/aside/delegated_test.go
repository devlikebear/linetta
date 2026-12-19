package aside

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVerifyIncognitoArgs(t *testing.T) {
	f := &fakeRun{stdout: `{"session":"s1","outcome":"completed","answer":"Clicked it.\nVERDICT: PASS"}`, stderr: "opened page\nclicked Press"}
	c := Client{Path: fakeBinary(t), run: f.run}
	res, err := c.VerifyIncognito(context.Background(), Check{StartURL: "http://127.0.0.1:5199/", Goal: "press shows Clicked"}, 10*time.Minute)
	if err != nil || !res.Passed || res.Incomplete {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if !strings.Contains(res.Steps, "clicked Press") {
		t.Fatalf("steps = %q", res.Steps)
	}
	want := []string{"exec", "--incognito", "--json", "--permission", "guard", "--timeout", "10m0s"}
	if len(f.gotArgs) != len(want)+1 || !slices.Equal(f.gotArgs[:len(want)], want) {
		t.Fatalf("args = %q", f.gotArgs)
	}
	if !strings.Contains(f.gotArgs[len(want)], "Stay on http://127.0.0.1:5199") {
		t.Fatalf("prompt = %q", f.gotArgs[len(want)])
	}
}

func TestVerifyIncognitoRefusesNonLocal(t *testing.T) {
	f := &fakeRun{}
	c := Client{Path: fakeBinary(t), run: f.run}
	_, err := c.VerifyIncognito(context.Background(), Check{StartURL: "https://example.com/", Goal: "x"}, time.Minute)
	if !errors.Is(err, ErrNotLocal) || f.gotArgs != nil {
		t.Fatalf("err = %v, ran = %v", err, f.gotArgs)
	}
}

func TestParseDelegated(t *testing.T) {
	exit1 := errors.New("exit status 1")
	cases := []struct {
		name             string
		stdout, stderr   string
		err              error
		pass, incomplete bool
		reasonHas        string
	}{
		{name: "json pass", stdout: `{"answer":"VERDICT: PASS","outcome":"completed"}`, pass: true},
		{name: "json fail", stdout: `{"answer":"saw nothing\nVERDICT: FAIL: home: expected a list, saw an empty page","outcome":"completed"}`, reasonHas: "expected a list"},
		{name: "fail stands on non-zero exit", stdout: `{"answer":"VERDICT: FAIL: broken"}`, err: exit1, reasonHas: "broken"},
		{name: "answer object", stdout: `{"answer":{"text":"VERDICT: PASS"},"outcome":{"status":"completed"}}`, pass: true},
		{name: "plain text", stdout: "done\nVERDICT: PASS\n", pass: true},
		{name: "rate limit in steps", stdout: `{"answer":""}`, stderr: "thinking\n• Error 429 {rate_limit_error}", err: exit1, incomplete: true, reasonHas: "Error 429"},
		{name: "profile not connected", stdout: "", stderr: "Error: Aside Browser profile is not connected to the daemon.", err: exit1, incomplete: true, reasonHas: "not connected"},
		{name: "timeout outcome", stdout: `{"answer":"","outcome":"timeout"}`, incomplete: true},
		{name: "completed without verdict fails", stdout: `{"answer":"I looked around.","outcome":"completed"}`, reasonHas: "no verdict"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ParseDelegated([]byte(tc.stdout), []byte(tc.stderr), tc.err)
			if res.Passed != tc.pass || res.Incomplete != tc.incomplete || !strings.Contains(res.Reason, tc.reasonHas) {
				t.Fatalf("res = %+v", res)
			}
		})
	}
}

func TestVerifyIncognitoTimeoutIsIncomplete(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeRun{err: context.Canceled}
	c := Client{Path: fakeBinary(t), run: f.run}
	res, err := c.VerifyIncognito(ctx, Check{StartURL: "http://app.localhost/", Goal: "x"}, time.Minute)
	if err != nil || !res.Incomplete || res.Passed {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}
