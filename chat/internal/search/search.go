// Package search holds the "search provider" levels 2-4 of the ladder
// (docs/web-search.md): Tavily/Brave, SearXNG, DuckDuckGo. Each implements
// Searcher; Chain tries them in order and falls to the next on failure.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

type Searcher interface {
	Name() string
	Search(ctx context.Context, q string, n int) ([]Result, error)
}

// Chain runs searchers in order; the first that returns results wins.
type Chain []Searcher

var ErrNoResults = errors.New("no provider returned results")

// Search returns the results and the name of the provider that served them.
func (c Chain) Search(ctx context.Context, q string, n int) ([]Result, string, error) {
	var errs []string
	for _, s := range c {
		ctx2, cancel := context.WithTimeout(ctx, 10*time.Second)
		res, err := s.Search(ctx2, q, n)
		cancel()
		if err == nil && len(res) > 0 {
			return res, s.Name(), nil
		}
		if err == nil {
			err = errors.New("empty")
		}
		errs = append(errs, s.Name()+": "+err.Error())
	}
	if len(errs) == 0 {
		return nil, "", ErrNoResults
	}
	return nil, "", fmt.Errorf("%w (%s)", ErrNoResults, strings.Join(errs, "; "))
}

// Names lists provider names in order.
func (c Chain) Names() []string {
	out := make([]string, len(c))
	for i, s := range c {
		out[i] = s.Name()
	}
	return out
}

// getJSON performs a request and decodes a size-capped JSON response.
func doJSON(client *http.Client, req *http.Request, v any) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(v)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
