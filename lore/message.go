package lore

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // decode charsets other than UTF-8
	"github.com/emersion/go-message/mail"
)

type Message struct {
	ID        string
	InReplyTo string
	Subject   string
	From      string
	To        string
	Cc        string
	Date      time.Time // zero if the header is missing or malformed
	Body      string
}

var (
	idPattern = regexp.MustCompile(`<([^<>\s]+)>`)
	// mboxrd quotes body lines that start with "From " with one more ">".
	quotedFrom = regexp.MustCompile(`(?m)^>(>*From )`)
	mboxFrom   = []byte("From mboxrd@z ")
)

// splitMbox yields the raw messages of an mboxrd stream.
func splitMbox(r io.Reader, yield func([]byte, error) bool) {
	br := bufio.NewReader(r)
	var current []byte
	started := false
	for {
		line, err := br.ReadBytes('\n')
		if err != nil && err != io.EOF {
			yield(nil, fmt.Errorf("read mbox: %w", err))
			return
		}
		if bytes.HasPrefix(line, mboxFrom) {
			if started && !yield(unquote(current), nil) {
				return
			}
			current, started = nil, true
		} else if started {
			current = append(current, line...)
		}
		if err == io.EOF {
			if started {
				yield(unquote(current), nil)
			}
			return
		}
	}
}

func unquote(raw []byte) []byte {
	return quotedFrom.ReplaceAll(raw, []byte("$1"))
}

// parseMessage never fails: list archives contain malformed mail, and a message
// left out of a thread would go unnoticed. What cannot be decoded stays raw.
func parseMessage(raw []byte) *Message {
	entity, err := message.Read(bytes.NewReader(raw))
	if entity == nil {
		return &Message{Subject: "(malformed message)", Body: string(raw) + fmt.Sprintf("\n[parse error: %v]\n", err)}
	}

	header := mail.Header{Header: entity.Header}
	m := &Message{
		ID:        firstID(header.Get("Message-Id")),
		InReplyTo: firstID(header.Get("In-Reply-To")),
		Subject:   headerText(header, "Subject"),
		From:      headerText(header, "From"),
		To:        headerText(header, "To"),
		Cc:        headerText(header, "Cc"),
	}
	if date, err := header.Date(); err == nil {
		m.Date = date
	}
	if m.InReplyTo == "" {
		if refs := idPattern.FindAllStringSubmatch(header.Get("References"), -1); len(refs) > 0 {
			m.InReplyTo = refs[len(refs)-1][1]
		}
	}
	m.Body = bodyText(entity)
	return m
}

// bodyText joins the text parts, including attached patches, and names the
// parts it leaves out. HTML is used only when there is no plain text.
func bodyText(entity *message.Entity) string {
	var text, html, notes []string
	err := entity.Walk(func(_ []int, part *message.Entity, err error) error {
		if part == nil {
			return err
		}
		mediaType, params, _ := part.Header.ContentType()
		if strings.HasPrefix(mediaType, "multipart/") {
			return nil
		}
		_, disposition, _ := part.Header.ContentDisposition()
		name := disposition["filename"]
		if name == "" {
			name = params["name"]
		}
		if mediaType != "" && !strings.HasPrefix(mediaType, "text/") {
			notes = append(notes, fmt.Sprintf("[attachment omitted: %s %s]", mediaType, name))
			return nil
		}

		content, readErr := io.ReadAll(part.Body)
		s := strings.ToValidUTF8(strings.ReplaceAll(string(content), "\r\n", "\n"), "\uFFFD")
		if readErr != nil {
			s += fmt.Sprintf("\n[decode error: %v]", readErr)
		}
		if mediaType == "text/html" {
			html = append(html, s)
			return nil
		}
		if name != "" {
			s = fmt.Sprintf("[attachment: %s]\n%s", name, s)
		}
		text = append(text, s)
		return nil
	})
	if err != nil && !errors.Is(err, io.EOF) {
		notes = append(notes, fmt.Sprintf("[parse error, body may be incomplete: %v]", err))
	}
	if len(text) == 0 {
		text = html
	} else if len(html) > 0 {
		notes = append(notes, "[HTML version omitted]")
	}
	return strings.Trim(strings.Join(append(text, notes...), "\n\n"), "\n")
}

func headerText(h mail.Header, key string) string {
	text, err := h.Text(key)
	if err != nil {
		text = h.Get(key)
	}
	return strings.Join(strings.Fields(strings.ToValidUTF8(text, "\uFFFD")), " ")
}

func firstID(value string) string {
	if found := idPattern.FindStringSubmatch(value); found != nil {
		return found[1]
	}
	return ""
}
