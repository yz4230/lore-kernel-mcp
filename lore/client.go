// Package lore reads mailing list archives from lore.kernel.org.
package lore

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	baseURL   = "https://lore.kernel.org"
	userAgent = "lore-kernel-mcp/0.1"

	// AllLists is the inbox that covers every list on lore.kernel.org.
	AllLists       = "all"
	DefaultPerPage = 25
	MaxPerPage     = 100

	// maxMboxBytes bounds the decompressed size of one response.
	maxMboxBytes = 64 << 20
)

var (
	// ErrNotFound means that lore.kernel.org has no such list or message.
	ErrNotFound = errors.New("not found on lore.kernel.org")

	errTooLarge = fmt.Errorf("mbox is larger than %d MiB", maxMboxBytes>>20)

	listPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
)

type Client struct {
	http *http.Client
}

func NewClient() *Client {
	return &Client{http: &http.Client{Timeout: 60 * time.Second}}
}

type SearchResult struct {
	Messages []*Message
	HasMore  bool
}

// Search returns one page of the messages that match a public-inbox query, in
// the order lore.kernel.org returns them. The mbox has no total or offset, so
// the messages of earlier pages are read and dropped.
func (c *Client) Search(ctx context.Context, list, query string, page, perPage int) (*SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("query must not be empty")
	}
	if page < 1 {
		return nil, errors.New("page must be 1 or greater")
	}
	if perPage < 1 || perPage > MaxPerPage {
		return nil, fmt.Errorf("messages per page must be between 1 and %d", MaxPerPage)
	}
	list, err := normalizeList(list)
	if err != nil {
		return nil, err
	}

	// The server accepts mbox searches only as POST.
	endpoint := fmt.Sprintf("%s/%s/?%s", baseURL, list, url.Values{"x": {"m"}, "q": {query}}.Encode())
	result := &SearchResult{}
	index, first := 0, (page-1)*perPage
	for raw, err := range c.mbox(ctx, http.MethodPost, endpoint) {
		if errors.Is(err, errTooLarge) {
			return nil, fmt.Errorf("search %s: %w before page %d ends; narrow the query, e.g. with d:", list, err, page)
		}
		if err != nil {
			return nil, fmt.Errorf("search %s: %w", list, err)
		}
		if len(result.Messages) == perPage {
			result.HasMore = true
			break
		}
		if index >= first {
			result.Messages = append(result.Messages, parseMessage(raw))
		}
		index++
	}
	return result, nil
}

// Thread returns every message of the thread that contains id, oldest first.
func (c *Client) Thread(ctx context.Context, list, id string) ([]*Message, error) {
	endpoint, err := threadURL(list, id)
	if err != nil {
		return nil, err
	}
	var messages []*Message
	for raw, err := range c.mbox(ctx, http.MethodGet, endpoint) {
		if err != nil {
			return nil, fmt.Errorf("fetch thread of %s: %w", id, err)
		}
		messages = append(messages, parseMessage(raw))
	}
	slices.SortStableFunc(messages, func(a, b *Message) int { return a.Date.Compare(b.Date) })
	return messages, nil
}

// Message returns a single message. It reads the thread mbox, because the
// /raw endpoint answers 403 to programs.
func (c *Client) Message(ctx context.Context, list, id string) (*Message, error) {
	endpoint, err := threadURL(list, id)
	if err != nil {
		return nil, err
	}
	for raw, err := range c.mbox(ctx, http.MethodGet, endpoint) {
		if err != nil {
			return nil, fmt.Errorf("fetch message %s: %w", id, err)
		}
		if m := parseMessage(raw); m.ID == normalizeID(id) {
			return m, nil
		}
	}
	return nil, fmt.Errorf("fetch message %s: %w", id, ErrNotFound)
}

// mbox requests a gzipped mbox and yields its messages while downloading, so a
// caller that stops early does not transfer the rest. A search without matches
// yields nothing.
func (c *Client) mbox(ctx context.Context, method, endpoint string) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
		if err != nil {
			yield(nil, fmt.Errorf("create request: %w", err))
			return
		}
		req.Header.Set("User-Agent", userAgent)

		resp, err := c.http.Do(req)
		if err != nil {
			yield(nil, err)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			text := strings.TrimSpace(string(body))
			switch {
			case resp.StatusCode == http.StatusNotFound && strings.HasPrefix(text, "No results found"):
			case resp.StatusCode == http.StatusNotFound:
				yield(nil, ErrNotFound)
			default:
				yield(nil, fmt.Errorf("lore.kernel.org returned %s: %s", resp.Status, text))
			}
			return
		}

		// The bot check answers 200 with an HTML page.
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/gzip") {
			yield(nil, fmt.Errorf("lore.kernel.org returned %q instead of a gzipped mbox", ct))
			return
		}
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			yield(nil, fmt.Errorf("decompress mbox: %w", err))
			return
		}
		defer zr.Close()
		splitMbox(&cappedReader{r: zr, left: maxMboxBytes}, yield)
	}
}

// cappedReader fails with errTooLarge instead of ending early, so a cut mbox is
// never mistaken for a complete one.
type cappedReader struct {
	r    io.Reader
	left int
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errTooLarge
	}
	n, err := c.r.Read(p[:min(len(p), c.left)])
	c.left -= n
	return n, err
}

func normalizeList(list string) (string, error) {
	list = strings.Trim(strings.TrimSpace(list), "/")
	if list == "" {
		return AllLists, nil
	}
	if !listPattern.MatchString(list) {
		return "", fmt.Errorf("invalid list name %q: use the name in the lore.kernel.org URL, e.g. netdev", list)
	}
	return list, nil
}

func normalizeID(id string) string {
	return strings.Trim(strings.TrimSpace(id), "<>")
}

// MessageURL returns the web page of a message.
func MessageURL(id string) string {
	return fmt.Sprintf("%s/%s/%s/", baseURL, AllLists, url.PathEscape(id))
}

func threadURL(list, id string) (string, error) {
	list, err := normalizeList(list)
	if err != nil {
		return "", err
	}
	id = normalizeID(id)
	if !strings.Contains(id, "@") || strings.ContainsAny(id, " \t\r\n") || strings.Contains(id, "://") {
		return "", fmt.Errorf("invalid Message-ID %q: use message_id from search results", id)
	}
	return fmt.Sprintf("%s/%s/%s/t.mbox.gz", baseURL, list, url.PathEscape(id)), nil
}
