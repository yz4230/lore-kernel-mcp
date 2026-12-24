package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/yz4230/lore-kernel-mcp/lore"
)

const (
	// pageBytes keeps a tool result within what clients accept in one reply.
	pageBytes = 50_000
	// threadMessageBytes keeps one long patch from filling a thread page.
	threadMessageBytes = 15_000
)

// paginate packs blocks into pages of at most limit bytes. A block that is
// longer than limit gets a page of its own.
func paginate(blocks []string, limit int) []string {
	var pages []string
	var b strings.Builder
	for _, block := range blocks {
		if b.Len() > 0 && b.Len()+len(block) > limit {
			pages = append(pages, b.String())
			b.Reset()
		}
		b.WriteString(block)
	}
	return append(pages, b.String())
}

func selectPage(pages []string, page int) (string, error) {
	if page < 1 || page > len(pages) {
		return "", fmt.Errorf("page %d does not exist: there are %d pages", page, len(pages))
	}
	text := pages[page-1]
	if len(pages) > 1 {
		text += fmt.Sprintf("\n[page %d of %d", page, len(pages))
		if page < len(pages) {
			text += fmt.Sprintf("; call again with page=%d for more", page+1)
		}
		text += "]\n"
	}
	return text, nil
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return "unknown date"
	}
	return t.Format(time.RFC3339)
}

// formatThread renders an overview of the thread, then its messages.
func formatThread(messages []*lore.Message, page int) (string, error) {
	number := make(map[string]int, len(messages))
	for i, m := range messages {
		if m.ID != "" {
			number[m.ID] = i + 1
		}
	}

	var overview strings.Builder
	fmt.Fprintf(&overview, "# Thread: %s\n\n%d messages, oldest first:\n\n", messages[0].Subject, len(messages))
	for i, m := range messages {
		fmt.Fprintf(&overview, "%d. %s | %s | %s", i+1, formatDate(m.Date), m.From, m.Subject)
		if parent := number[m.InReplyTo]; parent != 0 {
			fmt.Fprintf(&overview, " (reply to %d)", parent)
		}
		overview.WriteString("\n")
	}

	blocks := []string{overview.String()}
	for i, m := range messages {
		body := m.Body
		if len(body) > threadMessageBytes {
			body = strings.ToValidUTF8(body[:threadMessageBytes], "")
			if end := strings.LastIndexByte(body, '\n'); end > 0 {
				body = body[:end]
			}
			body += fmt.Sprintf("\n[truncated: %d of %d bytes shown; use get_message for the full text]", len(body), len(m.Body))
		}
		blocks = append(blocks, fmt.Sprintf("\n## [%d/%d] %s\n\n- From: %s\n- Date: %s\n- Message-ID: %s\n\n%s\n",
			i+1, len(messages), m.Subject, m.From, formatDate(m.Date), m.ID, body))
	}
	return selectPage(paginate(blocks, pageBytes), page)
}

// formatMessage renders a whole message, split into pages at line ends.
func formatMessage(m *lore.Message, page int) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", m.Subject)
	for _, field := range []struct{ name, value string }{
		{"From", m.From},
		{"Date", formatDate(m.Date)},
		{"To", m.To},
		{"Cc", m.Cc},
		{"Message-ID", m.ID},
		{"In-Reply-To", m.InReplyTo},
		{"URL", lore.MessageURL(m.ID)},
	} {
		if field.value != "" {
			fmt.Fprintf(&b, "- %s: %s\n", field.name, field.value)
		}
	}
	blocks := append([]string{b.String() + "\n"}, strings.SplitAfter(m.Body+"\n", "\n")...)
	return selectPage(paginate(blocks, pageBytes), page)
}
