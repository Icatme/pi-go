# superagent/mcpserver

`superagent/mcpserver` exposes bounded, host-authorized `SuperAgent` public
views and optional trigger submission through the official
`github.com/modelcontextprotocol/go-sdk/mcp` server.

- Read-only by default (`superagent_status` and `superagent_reports`). Private
  Worker transcripts, raw tool outputs and credentials are never exposed.
- Set `Config.AllowSubmit = true` and a fixed non-reserved `Config.Source` to
  add `superagent_submit`. Callers cannot spoof `Source`.
- Supply `Config.Authorize` to check live per-request authority before every
  tool call.
- Mount the returned `*mcp.Server` on `&mcp.StdioTransport{}` or
  `mcp.NewStreamableHTTPHandler(...)`.
