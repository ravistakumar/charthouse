// Package indexfile reads and writes the JSONL index.
//
// The file is a cache: one JSON object per line, each with a "type" field
// first (header, component, fact, edge, warning), in the canonical order
// model.Index.Normalize defines. Writing the same index twice gives the
// same bytes. Readers ignore unknown fields; a newer format or any parse
// error is ErrFormat, and the caller rebuilds.
package indexfile

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/ravistakumar/charthouse/internal/model"
)

// ErrFormat means the file cannot be used and must be rebuilt.
var ErrFormat = errors.New("index file unreadable or from a newer version")

// Write normalises ix and writes it to w.
func Write(w io.Writer, ix *model.Index) error {
	ix.Normalize()
	bw := bufio.NewWriter(w)
	line := func(typ string, v any) error {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return err
		}
		b := bytes.TrimSpace(buf.Bytes())
		bw.WriteString(`{"type":"` + typ + `"`)
		if len(b) > 2 {
			bw.WriteByte(',')
			bw.Write(b[1:])
		} else {
			bw.WriteByte('}')
		}
		return bw.WriteByte('\n')
	}
	if err := line("header", ix.Header); err != nil {
		return err
	}
	for _, c := range ix.Components {
		if err := line("component", c); err != nil {
			return err
		}
	}
	for _, f := range ix.Facts {
		if err := line("fact", f); err != nil {
			return err
		}
	}
	for _, e := range ix.Edges {
		if err := line("edge", e); err != nil {
			return err
		}
	}
	for _, wn := range ix.Warnings {
		if err := line("warning", wn); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// Read parses an index file.
func Read(r io.Reader) (*model.Index, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<16), 16<<20)
	ix := &model.Index{}
	first := true
	n := 0
	for sc.Scan() {
		n++
		b := sc.Bytes()
		if len(bytes.TrimSpace(b)) == 0 {
			continue
		}
		var peek struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(b, &peek); err != nil {
			return nil, fmt.Errorf("line %d: %v: %w", n, err, ErrFormat)
		}
		if first != (peek.Type == "header") {
			return nil, fmt.Errorf("line %d: header must come first: %w", n, ErrFormat)
		}
		first = false
		var err error
		switch peek.Type {
		case "header":
			err = json.Unmarshal(b, &ix.Header)
			if err == nil && ix.Header.Format != model.FormatVersion {
				return nil, fmt.Errorf("format %d: %w", ix.Header.Format, ErrFormat)
			}
		case "component":
			var c model.Component
			err = json.Unmarshal(b, &c)
			ix.Components = append(ix.Components, c)
		case "fact":
			var f model.Fact
			err = json.Unmarshal(b, &f)
			ix.Facts = append(ix.Facts, f)
		case "edge":
			var e model.Edge
			err = json.Unmarshal(b, &e)
			ix.Edges = append(ix.Edges, e)
		case "warning":
			var w model.Warning
			err = json.Unmarshal(b, &w)
			ix.Warnings = append(ix.Warnings, w)
		default:
			// Unknown record types from a compatible writer are skipped.
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %v: %w", n, err, ErrFormat)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if first {
		return nil, fmt.Errorf("empty file: %w", ErrFormat)
	}
	return ix, nil
}
