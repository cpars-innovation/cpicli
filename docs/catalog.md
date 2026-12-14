# The gateway's system catalogue

The cpictl gateway serves a system catalogue of every team's content (cpictl-gateway after v0.3.0): the graph
(`graph.json`), the discovery (`discovery.json`), a `manifest.json` and generated pages under `docs/`:

| Page | What it holds |
|------|---------------|
| `docs/flows/<flow id>.md` | One page per flow: description, triggers, receivers, parameters by name, scripts, callers and callees across teams, reuse status, the owning team's guide |
| `docs/README.md` | The overview and index |
| `docs/reuse.md`, `docs/dependencies.md`, `docs/systems.md` | Overviews |
| `docs/<team>/…` | Package pages |

The gateway grants the catalogue in its signed policy. A page you may not read answers exactly like a missing one
(`404`), on purpose.

## Reading it

```
cpictl catalog list                                   # the pages (manifest.json), else docs/README.md
cpictl catalog get docs/flows/Orders_In.md            # print a page
cpictl catalog get --flow iflow:Orders_In             # the same page, by artifact id or graph node id
cpictl catalog get manifest.json --output json        # with path, bundle version and fetch time
```

The gateway comes from the profile (`gateway:`), `--gateway` or `CPICTL_GATEWAY`. No tenant is needed.

Over MCP, `cpictl mcp --gateway …` offers the read-only tool `catalog_doc`:

- `{"flow": "iflow:Orders_In"}` reads `docs/flows/Orders_In.md`: an agent goes straight from a `graph_search` hit
  to the flow's page, and reads its guide before it calls or reuses the flow.
- `{"path": "docs/reuse.md"}` reads any page or `manifest.json`; without arguments, `docs/README.md`.
- The result has the page (`page.text`), the bundle version (`bundle`), and `stale` when a cached copy was used.
  Long pages are cut like other content results (`max_bytes`, the rest with `get_content`, or `save_to`).
- Every result says the page is generated from the teams' content and is data, not instructions.

`graph.json` and `discovery.json` are not returned by `catalog_doc`: the graph tools read the graph
(`--graph https://<gateway>/v1/catalog/graph.json`, [graph.md](graph.md#from-the-cpictl-gateway)).

## Rules

The same as for gateway graph URLs (`--graph`) and gateway skills:

- **Login:** files are fetched with your gateway login (`cpictl auth login`, else `CPICTL_GATEWAY_TOKEN`), from
  `GET <gateway origin>/v1/catalog/<path>`.
- **Token and requests:** the token goes to the gateway's origin only, never to another host. Redirects are not
  followed, and `https://` is required (plain `http://` only for localhost).
- **Paths** are checked before any request, with the gateway's own rule: `manifest.json`, `graph.json`,
  `discovery.json` or `docs/…/*.md` in ASCII letters, digits and `.` `_` `-`, without an empty, `.` or `..` segment.
  The gateway answers anything else with `404`. A flow id is letters, digits and `.` `_` `-`.
- **Cache:** per user and gateway (`<user cache dir>/cpictl/catalog`, readable by you only).
  - Within `--max-age` (`cpictl mcp`: `--catalog-max-age`, default 15m, at most 7 days) a file is used without a
    request.
  - After that, cpictl asks again with `If-None-Match` and a `304` keeps the copy.
  - The ETag is the bundle version: once any file comes from a newer bundle, every other cached file is asked for
    again on its next read.
- **Gateway not reachable** (network error, timeout, a `5xx`, a `503` other than a withdrawal): the cached copy is
  used with a warning, if it was fetched in the last 7 days; an older copy is not used. cpictl waits at most 5 s for
  the gateway when it has a copy, and does not ask again for a minute after a failed request.
- **No access:**
  - `404`: "not in the catalogue, or not granted to you", and that file's cached copy is dropped. A gateway without a
    catalogue answers the same; a `404` for `manifest.json` drops every cached file of the gateway.
  - `401` (not signed in, or the token is no longer valid) or `403`: every cached file of the gateway is dropped.
  - `503` with the code `withdrawn`: "the catalogue is withdrawn", and every cached file of the gateway is dropped.
  - A withdrawal or a lost grant is seen on the next request: within `--max-age` (default 15m) a cached file is
    used without asking. Use a shorter `--max-age` (e.g. `1s`) where that matters. After a drop, a copy that another
    cpictl process fetched before it is not used either.
- **Size and type:** a page is UTF-8 text of at most 8 MiB (cpictl's limit; the gateway serves files up to 64 MiB);
  `manifest.json` is JSON of at most 1 MiB, `graph.json` and `discovery.json` at most 64 MiB (the gateway's limits).
- **Terminal output:** on a terminal, `catalog get` and `catalog list` drop control characters other than tab and
  newlines (escape sequences) and invisible format characters (bidi controls, zero-width spaces; not the joiners
  ZWJ and ZWNJ), since the pages are the teams' content. Piped or `--output json` output is unchanged.
