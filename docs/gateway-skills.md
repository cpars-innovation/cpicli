# Skills from the cpictl gateway

cpictl ships the generic skills (`cpi-discover`, `cpi-plan`, `cpi-build`, `cpi-test`, `cpi-review`, `cpi-improve`,
`cpi-operate`, `grilling`). The cpictl gateway adds the skills of a customer (their landscape, their repository
layout, their architecture rules) without copying them into every content repository. `cpictl mcp` serves both as
one list, through the MCP Skills extension and the `help` tool.

This page is the contract between the two: what the gateway serves, what cpictl checks, and how it behaves. The
gateway enforces the same rules when it loads skills, so it never serves something cpictl would refuse.

## For users

With `gateway:` in the profile (or `--gateway`) and a gateway login (`cpictl auth login`, or
`CPICTL_GATEWAY_TOKEN`), `cpictl mcp` also serves the skills the gateway offers you:

- MCP Skills extension (`2026-07-28`): `skill://gateway/<name>/SKILL.md`, next to `skill://<name>/SKILL.md` for
  cpictl's own. `skills/list` names both; caching hints are `ttlMs` 300000 and `cacheScope` `private` once gateway
  skills are possible (they depend on who you are), as for each gateway skill and file.
- Older clients: the `help` tool (`help {"topic": "<name>"}`, `"<name>/<file>"`) and the resources
  `cpictl://skills/<name>[/<file>]`, as for the built-in skills.
- A skill of cpictl wins on a name clash: the gateway can add skills, not replace the ones cpictl ships. The gateway
  skill is left out with a warning. In `help`, tools and commands come before skills, so a gateway skill never takes
  over a command's topic; the index marks gateway skills "(from the cpictl gateway)".
- The skills are fetched in the background: the server starts at once with the skills cached before, and never
  waits for the gateway. A skill that came after the start is in the next `skills/list`.
- Cached per user in `<user cache dir>/cpictl/skills` (folders for you only; one that belongs to another user, or a
  link, is refused), files by their digest. After `--skills-max-age` (default 15m) cpictl asks again with
  `If-None-Match`. The gateway down: the cached skills are served with a warning, and the gateway is not asked again
  for a minute. Not logged in: only the cached skills.
- `--gateway-skills=false` serves cpictl's skills only.
- cpictl never runs a skill's files. A skill may contain scripts your agent runs; they come from the gateway's signed
  bundle, and the gateway logs which version reached whom.

## The endpoints

Both at the gateway's **origin** (not under `/t/<tier>`): skills are per customer, not per tier. Both with
`Authorization: Bearer <gateway token>`. cpictl sends the token to the gateway's origin only (scheme, host and port
of `gateway`; `https`, plain `http` only for localhost) and does not follow redirects.

### `GET /v1/skills`

The skills this token's user may see (the gateway scopes by the token's org, optionally its app roles).

```json
{
  "skills": [
    {
      "name": "sap-integration-architect",
      "frontmatter": {"name": "sap-integration-architect", "description": "Design an API-first ..."},
      "files": [
        {"path": "SKILL.md", "digest": "sha256:9f2c…64 hex…", "size": 8988},
        {"path": "references/mcp-setup.md", "digest": "sha256:1ab0…", "size": 5094}
      ]
    }
  ]
}
```

| Answer | Meaning for cpictl |
|--------|--------------------|
| `200` with `ETag` | the list; cpictl sends the ETag back as `If-None-Match` |
| `304` | unchanged: the cached skills stay |
| `404` | this gateway serves no skills: none, without a warning (an older gateway) |
| `401`, `403` | this user may not see skills (any more): the cached skills are dropped, not served, until a list succeeds |
| `5xx`, timeout | an error: the cached skills with a warning, back-off one minute |

The list body is at most 4 MiB. `frontmatter` in the list is informational: cpictl reads the front matter from the
served `SKILL.md` itself.

### `GET /v1/skills/<name>/<path>`

The file's raw bytes (each path segment URL-escaped), with `Content-Type: application/octet-stream`,
`X-Content-Type-Options: nosniff`, `Cache-Control: private`. A skill the caller cannot see is `404`, the same as one
that does not exist. cpictl checks size and digest before it stores the file, and again on every read from the cache.

cpictl requests a file only when it does not hold that digest yet (the cache is content-addressed), so a file
request is never conditional: an unchanged file costs no request at all. The gateway may still send an `ETag`.

## Rules

A skill that breaks one is left out with a warning (a list entry), or fails the refresh (a downloaded file):

| What | Rule |
|------|------|
| `name` | `^[a-z0-9]+(-[a-z0-9]+)*$`, at most 64 characters, unique in the list, equal to the `name` in its `SKILL.md` |
| `files` | 1 to 512 entries, each path once (also ignoring case: `A.md` and `a.md` are refused), `SKILL.md` among them; at most 16 MiB per skill, 64 MiB for all skills |
| `path` | relative, `/`-separated, at most 512 bytes; no empty, `.` or `..` segment, no leading `/`, no `\`, no `:`, no control characters, in Unicode normal form C (NFC: a decomposed `a` + U+0308 is refused, `ä` is fine); no format characters, spaces other than U+0020 (U+200B, U+00A0, U+2028, …), variation selectors (so no emoji with U+FE0F) or other default-ignorable characters (U+034F, Hangul fillers, …); two paths that are equal after folding each character through upper to lower case and NFC are duplicates (`s`/`ſ`, `σ`/`ς`) |
| `digest`, `size` | `sha256:` and 64 lowercase hex of the raw bytes; the byte count |
| front matter syntax | The first line is exactly `---`; the front matter ends at the next line that is exactly `---` (trailing spaces, tabs or a CR allowed); no line in between starts with `---` or `...` (a line like `---foo: 1` ends it for some parsers and not for others). LF or CRLF. No BOM. A YAML mapping with string keys, without anchors, aliases, merge keys, explicit tags (`!!str`, `!custom`) or duplicate keys, nor a CR that does not end a line, nor a second YAML document. The non-specific tag `!` (`version: ! 1`) reads like no tag and cannot be refused |
| front matter keys | **only** (exact, case-sensitive) `name`, `description`, `license`, `compatibility`, `metadata`, `version`, `disable-model-invocation`, `user-invocable`, `argument-hint`, `inputs`. Anything else refuses the skill: `allowed-tools` (a gateway skill never pre-approves tools), `hooks`, `model`, other spellings. Each value at most 8 KiB (as JSON). Passed on to clients as data in `frontmatter` |
| `name`, `description` | `name` equal to the listed name; `description` 1 to 1024 characters (Unicode code points) of UTF-8 without control characters |
| nested `SKILL.md` | every file named `SKILL.md` (any case) in the skill, e.g. `reviewers/SKILL.md`, follows the same syntax and key rules and has a valid `name` (it need not equal the listed name), since a client may load it as a skill |
| a downloaded file | exactly `size` bytes with that digest; otherwise the refresh fails and the last good list stays |

## For the gateway (handoff)

What the gateway builds, as agreed (gateway design approved by the product owner on 2026-12-11):

1. **A signed skills bundle**, loaded like the policy: from a file or URL, signed with the same offline Ed25519 keys,
   with `issuedAt` and an anti-rollback check (a bundle older than the loaded one is refused). No upload API, no
   per-customer storage; customer skills never go into the gateway repository.
2. **Scoping in the bundle**: each skill names its org (the customer), optionally narrowed to app roles. The list
   shows only what the token may see; a file of a skill the caller cannot see is `404`.
3. **Loading checks**: the rules above (the same parser rules and key list), when the bundle is loaded, so the gateway never serves a skill cpictl would
   refuse. Digests are computed over the bytes as served (CRLF stays CRLF).
4. **The two endpoints** above at the origin, with ETag/304 on the list and the file headers above.
5. **Audit**: every list and file request with the user, org, skill name and digest.
6. **Tests** for: scoping (another org's skill is not listed, its files are `404`); every rule above at load time; a
   bundle with a bad signature or an older `issuedAt` refused; `304` on an unchanged list; no redirect; the file
   headers.

### The first customer skills

From the owner's archive (`cpi-common`), for the customer's org. The owner hands them to the gateway session once
the bundle format exists (not through cpictl):

| Skill | Notes |
|-------|-------|
| `sap-cpi` | With `references/`, `scripts/*.py`, `tests/` and `agents/openai.yaml`. Its `reviewers/SKILL.md` (`name: sap-cpi-review`) is a nested skill: either publish it as its own skill `sap-cpi-review` (it reads `../references/`, so give it those files too), or leave it as content of `sap-cpi` |
| `sap-integration-architect` | With `references/mcp-setup.md`. Names the customer's ARC-1 endpoint and landscape |
| `sap-integration-po` | Runs its workshop with `grilling`, which cpictl ships from the next release |
| a gateway note for `cpi-test` | The archive's `cpi-test` adds: "Through the cpictl gateway the harness is refused for now (gateway profiles, the team pipelines): ProcessDirect flows can't be tested there yet." That is a gateway fact, not cpictl's; a small gateway skill or the gateway's MCP instructions are the place for it, not a copy of `cpi-test` (which would lose to cpictl's on the name) |

The files are CRLF in the archive; either keep them (the digest covers the bytes as served) or normalise them when
the bundle is built.
