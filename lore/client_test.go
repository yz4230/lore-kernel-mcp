package lore

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakeClient answers every request with one response and records the request.
func fakeClient(status int, contentType, body string) (*Client, *http.Request) {
	seen := new(http.Request)
	return &Client{http: &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		*seen = *r
		return &http.Response{
			StatusCode: status, Status: fmt.Sprint(status), Request: r,
			Header: http.Header{"Content-Type": {contentType}},
			Body:   io.NopCloser(strings.NewReader(body)),
		}, nil
	})}}, seen
}

func gz(s string) string {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	io.WriteString(w, s)
	w.Close()
	return b.String()
}

func rawMail(id, date, extra, body string) string {
	return "From mboxrd@z Thu Jan  1 00:00:00 1970\nMessage-ID: <" + id + ">\nDate: " + date + "\nSubject: " + id + "\n" + extra + "\n" + body + "\n"
}

const (
	day1 = "Tue, 01 Dec 2026 10:00:00 +0000"
	day2 = "Wed, 02 Dec 2026 10:00:00 +0900"
	day3 = "Thu, 03 Dec 2026 10:00:00 +0000"
)

func TestSearchPages(t *testing.T) {
	box := gz(rawMail("a@x", day3, "", "1") + rawMail("b@x", day2, "", "2") + rawMail("c@x", day1, "", "3"))
	for _, tt := range []struct {
		page int
		want string
		more bool
	}{{1, "a@x b@x", true}, {2, "c@x", false}, {3, "", false}} {
		c, req := fakeClient(200, "application/gzip", box)
		got, err := c.Search(context.Background(), "netdev", "s:seg6 AND d:20261201..", tt.page, 2)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, m := range got.Messages {
			ids = append(ids, m.ID)
		}
		if strings.Join(ids, " ") != tt.want || got.HasMore != tt.more {
			t.Errorf("page %d: got %v more=%v, want %q more=%v", tt.page, ids, got.HasMore, tt.want, tt.more)
		}
		if req.Method != http.MethodPost || req.URL.Path != "/netdev/" || req.URL.Query().Get("q") != "s:seg6 AND d:20261201.." {
			t.Errorf("unexpected request %s %s", req.Method, req.URL)
		}
	}

	// A page that ends exactly at the last message has nothing after it.
	c, _ := fakeClient(200, "application/gzip", box)
	if got, err := c.Search(context.Background(), "", "x", 1, 3); err != nil || got.HasMore {
		t.Errorf("got %+v, %v; want HasMore=false", got, err)
	}
}

func TestResponses(t *testing.T) {
	ctx := context.Background()
	c, _ := fakeClient(404, "text/plain", "No results found\n")
	if got, err := c.Search(ctx, "", "x", 1, 5); err != nil || len(got.Messages) != 0 {
		t.Errorf("no results: got %+v, %v", got, err)
	}
	c, _ = fakeClient(404, "text/plain", "Not Found")
	if _, err := c.Search(ctx, "nolist", "x", 1, 5); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown list: got %v", err)
	}
	c, _ = fakeClient(200, "text/html", "Making sure you're not a bot!")
	if _, err := c.Thread(ctx, "", "a@x"); err == nil {
		t.Error("bot check page: want an error")
	}
	whole := gz(rawMail("a@x", day1, "", strings.Repeat("random text 123\n", 50)))
	c, _ = fakeClient(200, "application/gzip", whole[:len(whole)-12])
	if _, err := c.Thread(ctx, "", "a@x"); err == nil {
		t.Error("cut download: want an error")
	}
}

func TestInvalidInput(t *testing.T) {
	ctx := context.Background()
	c, req := fakeClient(200, "application/gzip", gz(""))
	for name, call := range map[string]func() error{
		"empty query": func() error { _, err := c.Search(ctx, "", " ", 1, 5); return err },
		"page 0":      func() error { _, err := c.Search(ctx, "", "x", 0, 5); return err },
		"page size":   func() error { _, err := c.Search(ctx, "", "x", 1, MaxPerPage+1); return err },
		"list path":   func() error { _, err := c.Search(ctx, "../x", "x", 1, 5); return err },
		"list dots":   func() error { _, err := c.Thread(ctx, "..", "a@x"); return err },
		"URL as id":   func() error { _, err := c.Thread(ctx, "", "https://lore.kernel.org/all/a@x/"); return err },
		"no id":       func() error { _, err := c.Message(ctx, "", ""); return err },
	} {
		if call() == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if req.URL != nil {
		t.Errorf("invalid input was sent to %s", req.URL)
	}
}

func TestThreadAndMessage(t *testing.T) {
	box := gz(rawMail("c@x", day3, "", "3") + rawMail("a/1@x", day1, "", "1") + rawMail("b@x", day2, "References: <z@x> <a/1@x>\n", "2"))
	c, req := fakeClient(200, "application/gzip", box)
	got, err := c.Thread(context.Background(), "", "<a/1@x>")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != "a/1@x" || got[1].ID != "b@x" || got[2].ID != "c@x" || got[1].InReplyTo != "a/1@x" {
		t.Errorf("unexpected thread: %+v", got)
	}
	if want := "/all/a%2F1@x/t.mbox.gz"; req.URL.EscapedPath() != want {
		t.Errorf("path %s, want %s", req.URL.EscapedPath(), want)
	}
	if m, err := c.Message(context.Background(), "", "b@x"); err != nil || m.Body != "2" {
		t.Errorf("message: got %+v, %v", m, err)
	}
	if _, err := c.Message(context.Background(), "", "other@x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing message: got %v", err)
	}
}

func TestParseMessage(t *testing.T) {
	var raws [][]byte
	splitMbox(strings.NewReader("From mboxrd@z Thu Jan  1 00:00:00 1970\n"+
		"Subject: =?UTF-8?B?44OG44K544OI?=\n folded\nFrom: =?ISO-8859-1?Q?J=F6rg?= <j@x>\n"+
		"Content-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\n\n"+
		">From here\n>>From there\nJ=F6rg\nFrom somebody\n"+
		"From mboxrd@z Thu Jan  1 00:00:00 1970\nContent-Type: multipart/mixed; boundary=b\n\n"+
		"--b\nContent-Type: text/plain\n\nhello\n--b\nContent-Type: text/x-patch; name=f.patch\n\n+line\n"+
		"--b\nContent-Type: image/png; name=i.png\n\nxx\n--b--\n"+
		"From mboxrd@z Thu Jan  1 00:00:00 1970\nContent-Type: text/plain; charset=nonsense\n\nstill here\n"),
		func(raw []byte, err error) bool {
			if err != nil {
				t.Fatal(err)
			}
			raws = append(raws, raw)
			return true
		})
	if len(raws) != 3 {
		t.Fatalf("got %d messages, want 3", len(raws))
	}

	m := parseMessage(raws[0])
	if m.Subject != "テスト folded" || m.From != "Jörg <j@x>" || m.Body != "From here\n>From there\nJörg\nFrom somebody" {
		t.Errorf("unexpected message: %+v", m)
	}
	for _, want := range []string{"hello", "[attachment: f.patch]\n+line", "[attachment omitted: image/png i.png]"} {
		if body := parseMessage(raws[1]).Body; !strings.Contains(body, want) {
			t.Errorf("missing %q in %q", want, body)
		}
	}
	if m := parseMessage(raws[2]); m.Body != "still here" || !m.Date.IsZero() {
		t.Errorf("unknown charset: %+v", m)
	}
}

func TestCappedReader(t *testing.T) {
	_, err := io.ReadAll(&cappedReader{r: strings.NewReader("12345"), left: 3})
	if !errors.Is(err, errTooLarge) {
		t.Errorf("got %v, want errTooLarge", err)
	}
}
