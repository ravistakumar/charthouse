package main

import (
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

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
	err = srv.Run(c.ctx, &mcp.StdioTransport{})
	s.Wait()
	if c.ctx.Err() != nil {
		return nil
	}
	return err
}
