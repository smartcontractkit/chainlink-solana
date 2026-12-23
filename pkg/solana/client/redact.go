package client

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/gagliardetto/solana-go/rpc"
	"github.com/gagliardetto/solana-go/rpc/jsonrpc"
)

// redactedError carries an error whose message has had RPC endpoint secrets removed.
// The original error remains reachable through Unwrap for errors.Is/As.
type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// urlRedactor strips credentials (userinfo password, path API keys, query tokens) of an RPC
// endpoint from error messages, leaving only scheme://host.
type urlRedactor struct {
	replacer *strings.Replacer
}

func newURLRedactor(endpoint string) *urlRedactor {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		// Unparseable: we cannot know what is secret, so mask the whole string.
		if endpoint == "" {
			return &urlRedactor{}
		}
		return &urlRedactor{replacer: strings.NewReplacer(endpoint, "<redacted-url>")}
	}
	safe := u.Scheme + "://" + u.Host

	seen := map[string]struct{}{}
	var olds []string
	add := func(s string) {
		if s == "" || s == "/" || s == safe {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		olds = append(olds, s)
	}
	// Full-URL forms first (longest replaced first below), then individual secret parts.
	add(endpoint)
	add(u.String())
	add(u.Redacted())
	add(u.Scheme + "://" + u.Host + u.EscapedPath())
	add(u.Scheme + "://" + u.Host + u.Path)
	add(u.EscapedPath())
	add(u.Path)
	add(u.RawQuery)
	if u.User != nil {
		add(u.User.String())
		if pw, ok := u.User.Password(); ok {
			add(pw)
			add(url.QueryEscape(pw))
		}
	}
	for _, vs := range u.Query() {
		for _, v := range vs {
			if len(v) >= 4 { // avoid masking trivial values like "1"
				add(v)
			}
		}
	}
	sort.Slice(olds, func(i, j int) bool { return len(olds[i]) > len(olds[j]) })
	pairs := make([]string, 0, 2*len(olds))
	for _, o := range olds {
		repl := ""
		if strings.HasPrefix(o, u.Scheme+"://") {
			repl = safe
		}
		pairs = append(pairs, o, repl)
	}
	return &urlRedactor{replacer: strings.NewReplacer(pairs...)}
}

func (r *urlRedactor) redact(err error) error {
	if err == nil || r.replacer == nil {
		return err
	}
	msg := err.Error()
	out := r.replacer.Replace(msg)
	if out == msg {
		return err
	}
	return &redactedError{msg: out, err: err}
}

// redactingRPCClient wraps a solana-go JSON-RPC client and sanitizes every returned error.
type redactingRPCClient struct {
	inner rpc.JSONRPCClient
	r     *urlRedactor
}

var _ rpc.JSONRPCClient = (*redactingRPCClient)(nil)

func (c *redactingRPCClient) CallForInto(ctx context.Context, out any, method string, params []any) error {
	return c.r.redact(c.inner.CallForInto(ctx, out, method, params))
}

func (c *redactingRPCClient) CallWithCallback(ctx context.Context, method string, params []any, cb func(*http.Request, *http.Response) error) error {
	return c.r.redact(c.inner.CallWithCallback(ctx, method, params, cb))
}

func (c *redactingRPCClient) CallBatch(ctx context.Context, reqs jsonrpc.RPCRequests) (jsonrpc.RPCResponses, error) {
	res, err := c.inner.CallBatch(ctx, reqs)
	return res, c.r.redact(err)
}
