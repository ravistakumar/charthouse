package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ravistakumar/charthouse/internal/httpapi"
	"github.com/ravistakumar/charthouse/internal/service"
	"github.com/ravistakumar/charthouse/internal/version"
)

func cmdServe(c *cli, args []string) error {
	fs := c.flags("serve", "[--addr ADDR]")
	addr := fs.String("addr", "127.0.0.1:7878", "listen `address`; anything but loopback needs a token")
	tokenFile := fs.String("token-file", "", "read the bearer token from `file` (or set CHARTHOUSE_TOKEN); never pass it on the command line")
	var hosts multiFlag
	fs.Var(&hosts, "allow-host", "also accept this Host header `name` (repeatable; for a reverse proxy)")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("unexpected argument %q", pos[0])
	}
	token := os.Getenv("CHARTHOUSE_TOKEN")
	if *tokenFile != "" {
		b, err := os.ReadFile(*tokenFile)
		if err != nil {
			return usagef("token file: %v", err)
		}
		token = strings.TrimSpace(string(b))
		if token == "" {
			return usagef("token file %s is empty", *tokenFile)
		}
	}
	if err := httpapi.CheckBind(*addr, token); err != nil {
		if errors.Is(err, httpapi.ErrTokenRequired) {
			return usagef("%v", err)
		}
		return usagef("--addr: %v", err)
	}
	s, err := c.service(service.Options{})
	if err != nil {
		return err
	}
	h := httpapi.New(s, httpapi.Options{Token: token, AllowedHosts: hosts, Client: c.client, Version: version.Version})
	logf := func(format string, a ...any) { fmt.Fprintf(c.stderr, "charthouse: "+format+"\n", a...) }
	logf("repository %s", s.Root())
	err = httpapi.Serve(c.ctx, *addr, h, logf)
	s.Wait()
	return err
}
