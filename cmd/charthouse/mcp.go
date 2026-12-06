package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/ravistakumar/charthouse/internal/mcpserver"
	"github.com/ravistakumar/charthouse/internal/service"
	"github.com/ravistakumar/charthouse/internal/version"
)

func cmdMCP(c *cli, args []string) error {
	fs := c.flags("mcp", "")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("unexpected argument %q", pos[0])
	}
	s, err := c.service(service.Options{})
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stderr, "charthouse: serving MCP over stdio for %s\n", s.Root())
	srv := mcpserver.New(s, mcpserver.Options{Client: c.client, Version: version.Version})
	// Answer everything already read when stdin ends, so a session piped in
	// at once is answered; 30 s bounds a request that never completes.
	err = srv.Run(c.ctx, mcpserver.Stdio(os.Stdin, nopCloser{os.Stdout}, 30*time.Second))
	s.Wait()
	if c.ctx.Err() != nil {
		return nil
	}
	return err
}

// nopCloser keeps the session from closing stdout, which the process owns.
type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
