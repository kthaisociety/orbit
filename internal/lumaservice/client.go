// Package lumaservice is growth-portal's client for luma-service, the only way this app gets Luma data
// (docs/pcr/0003).
package lumaservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Client struct {
	baseURL     string
	secret      string
	writeSecret string
	http        *http.Client
}

func New(baseURL, secret string) *Client {
	return &Client{
		baseURL: baseURL,
		secret:  secret,
		// Generous: luma-service pages through Luma for large tiers.
		http: &http.Client{Timeout: 60 * time.Second},
	}
}

// Member is a Community tier member as this app needs it. Names and emails are deliberately not
// decoded: the app only works with aggregates (docs/pcr/0006).
type Member struct {
	// UserID is what tag writes address. It stays in the backend: no API response carries it.
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
	Answers   []Answer  `json:"answers"`
	Tags      []Tag     `json:"tags"`
}

type Tag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Answer struct {
	QuestionID string   `json:"question_id"`
	Label      string   `json:"label"`
	Type       string   `json:"type"`
	Values     []string `json:"values"`
}

func (c *Client) CommunityMembers(ctx context.Context) ([]Member, error) {
	var body struct {
		Members []Member `json:"members"`
	}
	if err := c.get(ctx, "/v1/community/members", &body); err != nil {
		return nil, err
	}
	return body.Members, nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// WithWriteSecret: only this client can write tags (luma-service docs/adr/0003).
func (c *Client) WithWriteSecret(secret string) *Client {
	w := *c
	w.writeSecret = secret
	return &w
}

// StatusError's body stays in the log, never in an API response: it can name Luma user IDs.
type StatusError struct {
	Path   string
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("luma-service: %s: status %d: %s", e.Path, e.Status, e.Body)
}

var ErrRateLimited = errors.New("luma-service: Luma rate limited")

var ErrWritesDisabled = errors.New("luma-service: tag writes disabled")

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-Service-Secret", c.secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Service-Write-Secret", c.writeSecret)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("luma-service: %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		se := &StatusError{Path: path, Status: resp.StatusCode, Body: string(b)}
		switch resp.StatusCode {
		case http.StatusServiceUnavailable:
			return fmt.Errorf("%w: %w", ErrRateLimited, se)
		case http.StatusForbidden:
			return fmt.Errorf("%w: %w", ErrWritesDisabled, se)
		}
		return se
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("luma-service: %s: decoding response: %w", path, err)
	}
	return nil
}

type ContactTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *Client) ContactTags(ctx context.Context) ([]ContactTag, error) {
	var body struct {
		Tags []ContactTag `json:"tags"`
	}
	if err := c.get(ctx, "/v1/contact-tags", &body); err != nil {
		return nil, err
	}
	return body.Tags, nil
}

const MaxTagBatch = 100

type TagChange struct {
	Changed int `json:"changed"`
	Skipped int `json:"skipped"`
}

func (c *Client) ApplyTag(ctx context.Context, tagID string, userIDs []string) (TagChange, error) {
	return c.changeTag(ctx, "/v1/contact-tags/apply", tagID, userIDs)
}

func (c *Client) UnapplyTag(ctx context.Context, tagID string, userIDs []string) (TagChange, error) {
	return c.changeTag(ctx, "/v1/contact-tags/unapply", tagID, userIDs)
}

func (c *Client) changeTag(ctx context.Context, path, tagID string, userIDs []string) (TagChange, error) {
	if len(userIDs) == 0 || len(userIDs) > MaxTagBatch {
		return TagChange{}, fmt.Errorf("luma-service: %s: %d users, want 1 to %d", path, len(userIDs), MaxTagBatch)
	}
	var out TagChange
	err := c.do(ctx, http.MethodPost, path, map[string]any{"tag_id": tagID, "user_ids": userIDs}, &out)
	return out, err
}
