package agent

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/XAER/orbitale/internal/metrics"
)

// Pusher sends batches to the server and keeps a bounded backlog while the
// server is unreachable, so a restart of the server loses no data.
type Pusher struct {
	URL     string // server base URL, e.g. http://orbitale:8080
	Token   string
	MaxKeep int // max batches kept while offline
	Client  *http.Client
	Log     *slog.Logger

	backlog []metrics.Batch
}

// maxPerRequest bounds a single upload when flushing a large backlog.
const maxPerRequest = 60

// Push queues b and tries to send everything queued, oldest first.
func (p *Pusher) Push(ctx context.Context, b metrics.Batch) error {
	p.backlog = append(p.backlog, b)
	if over := len(p.backlog) - p.MaxKeep; p.MaxKeep > 0 && over > 0 {
		p.backlog = p.backlog[over:] // drop the oldest
		p.Log.Warn("backlog full, dropping oldest batches", "dropped", over)
	}
	for len(p.backlog) > 0 {
		n := min(len(p.backlog), maxPerRequest)
		if err := p.send(ctx, p.backlog[:n]); err != nil {
			return fmt.Errorf("push (%d batches queued): %w", len(p.backlog), err)
		}
		p.backlog = p.backlog[n:]
	}
	return nil
}

// Queued returns how many batches wait to be sent.
func (p *Pusher) Queued() int { return len(p.backlog) }

func (p *Pusher) send(ctx context.Context, batches []metrics.Batch) error {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := json.NewEncoder(gz).Encode(batches); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.URL, "/")+"/api/v1/ingest", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("server answered %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}
