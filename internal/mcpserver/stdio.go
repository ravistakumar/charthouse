package mcpserver

import (
	"bytes"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Stdio returns a newline-delimited JSON-RPC transport over r and w that
// answers every request it has read before it reports the end of r.
//
// The SDK's stdio transport ends the session as soon as stdin ends, which
// drops answers still being computed: piping a whole session in at once
// (printf … | charthouse mcp) printed nothing. Agents keep stdin open, so
// they never saw this; scripts and demos did. Stdio counts requests read
// against responses written and holds back the end of input until they
// match, or until wait has passed.
func Stdio(r io.ReadCloser, w io.WriteCloser, wait time.Duration) mcp.Transport {
	p := &pending{}
	return &mcp.IOTransport{
		Reader: &drainReader{r: r, p: p, wait: wait},
		Writer: &countWriter{w: w, p: p},
	}
}

// pending counts JSON-RPC requests that have been read and not yet answered.
// Input and output are split into lines independently, since reads and
// writes need not end at line boundaries.
type pending struct {
	mu        sync.Mutex
	in, out   []byte
	requests  int
	responses int
}

// message holds the fields that tell requests, responses and notifications
// apart.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
}

func (m message) hasID() bool { return len(m.ID) > 0 && string(m.ID) != "null" }

func (p *pending) read(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.in = lines(append(p.in, b...), func(m message) {
		if m.Method != "" && m.hasID() {
			p.requests++
		}
	})
}

func (p *pending) wrote(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.out = lines(append(p.out, b...), func(m message) {
		if m.Method == "" && m.hasID() {
			p.responses++
		}
	})
}

func (p *pending) open() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests - p.responses
}

// lines calls f for each message on every complete line of buf (a line may
// hold one message or a batch array) and returns the incomplete remainder.
// Lines that do not parse are left to the SDK to reject.
func lines(buf []byte, f func(message)) []byte {
	for {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return buf
		}
		line := bytes.TrimSpace(buf[:i])
		buf = buf[i+1:]
		if len(line) > 0 && line[0] == '[' {
			var batch []message
			if json.Unmarshal(line, &batch) == nil {
				for _, m := range batch {
					f(m)
				}
			}
			continue
		}
		var m message
		if json.Unmarshal(line, &m) == nil {
			f(m)
		}
	}
}

type drainReader struct {
	r    io.ReadCloser
	p    *pending
	wait time.Duration
}

func (d *drainReader) Read(b []byte) (int, error) {
	n, err := d.r.Read(b)
	d.p.read(b[:n])
	if err == io.EOF {
		deadline := time.Now().Add(d.wait)
		for d.p.open() > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
	}
	return n, err
}

func (d *drainReader) Close() error { return d.r.Close() }

type countWriter struct {
	w io.WriteCloser
	p *pending
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.p.wrote(b[:n])
	return n, err
}

func (c *countWriter) Close() error { return c.w.Close() }
