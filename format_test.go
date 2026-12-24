package main

import (
	"strings"
	"testing"

	"github.com/yz4230/lore-kernel-mcp/lore"
)

func TestFormatThread(t *testing.T) {
	long := strings.Repeat("0123456789\n", 3000)
	messages := []*lore.Message{{ID: "a@x", Subject: "[PATCH] x", From: "A", Body: long}}
	for range 5 {
		messages = append(messages, &lore.Message{ID: "r@x", InReplyTo: "a@x", Subject: "Re: [PATCH] x", From: "B", Body: long})
	}

	first, err := formatThread(messages, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"6 messages", "(reply to 1)", "## [1/6] [PATCH] x", "[truncated: ", "[page 1 of 2; call again with page=2"} {
		if !strings.Contains(first, want) {
			t.Errorf("missing %q", want)
		}
	}
	second, err := formatThread(messages, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		if strings.Count(first+second, "## ["+n+"/6]") != 1 {
			t.Errorf("message %s does not appear exactly once", n)
		}
	}
	if _, err := formatThread(messages, 3); err == nil {
		t.Error("page after the last: want an error")
	}
}

func TestFormatMessagePagesKeepWholeBody(t *testing.T) {
	body := strings.Repeat("+	line of a patch\n", 6000) + "end"
	m := &lore.Message{ID: "a@x", Subject: "S", Body: body}
	var all string
	for page := 1; ; page++ {
		text, err := formatMessage(m, page)
		if err != nil {
			break
		}
		if len(text) > pageBytes+200 {
			t.Errorf("page %d has %d bytes", page, len(text))
		}
		text, _, _ = strings.Cut(text, "\n[page ")
		all += text
	}
	if !strings.Contains(all, body) {
		t.Error("pages do not add up to the body")
	}
}
