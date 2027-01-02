# Changelog

All notable changes to cpictl. Coming from FlashPipe? See
[docs/migrating-from-flashpipe.md](docs/migrating-from-flashpipe.md).

## Unreleased

- Go API: `ops.FlowStatisticsOf` (traffic of one flow with median, 95th percentile, times per bucket and the slowest
  messages, compared with the window before) and `ops.StepTimes` (each step's own time in usual and in slow messages).
- Go API: `mask.Pseudonyms` replaces e-mail addresses, phone numbers, IBANs, names of other systems and, when asked, names of artifacts and
  own words and fields with stand-ins such as `[EMAIL_1]` that stay the same within a conversation, and puts the values back. Secrets stay
  `••••` without a way back. The CLI and the MCP server mask as before.
- `test xslt` also tests stylesheets inside flows: `<dir>/<FlowId>/xslt/<file>/<case>.yaml` runs `mapping/<file>` of that flow in the
  content tree (`--content`, default `packages`).
- Go API: `lint.SourceFiles` lists the scripts and mappings of a content tree with the hash the duplicate rules compare, and
  `lint.AcrossPackages` finds the same file in several packages, for callers that read a tenant package by package.
- `test xslt` runs without a tenant configuration, as its description says; only `--online` needs one.
- Go API: `snapshot.CompareSides` compares an unpacked artifact of the tenant with its folder in the repository and says which side changed since
  the last snapshot; `content.BlobID` is the name Git gives a file, to tell equal files from a list.
- Go API: `snapshot.TakeArtifact` snapshots one artifact, with the same files and state as `snapshot.Take`. `secretscan.InFile` checks a file
  of an artifact for secrets and names the lines, `secretscan.NewInFile` only what an earlier text did not have. `content.KeepValues` gives
  the parameters of an artifact that moves to another system: the keys of the source, the values the target has.
- Go API: `catalog.ParseSchema` reads what the Web UI's editor knows of one version of a step or adapter (settings with type, default,
  allowed values, pattern and the conditions that show them), `ComponentSchema.Check` checks values against it and
  `ops.CheckFlowSettings` the settings of a flow. A tenant gives these only to a signed-in browser, so the caller brings them; cpictl
  ships none (#67).
- Go API: `ops.ChangeStepSettings` changes settings of steps and adapters, tables (rows as JSON) and conditions of router ways in a flow.
  It refuses secrets, values that come from a parameter, and, with the component's settings, values the editor does not accept.
- The outline of a flow model names the ID of a way with a condition. A comparison of two models no longer reports a table, such as
  headers of a content modifier, that is only written in another way.
- `lint`: `component-newer-than-tenant` is a warning now, and says that the tenant's *list* has an older version. On a real tenant
  versions newer than its list run (Groovy 2.0.0, ProcessDirect Receiver 1.1.2). A catalogue can name such versions (`known`).
- Checking settings no longer asks for the condition of a router's way or of a repeated step among the properties.
- Values of external parameters are read with all escapes of a properties file: `ä`, `€` and `#` came out as `\u00E4`, `\u20AC` and `\#`.
- Go API: a `script` step of `iflow.Build` can be a Groovy step of version 2, with a file named `v2/<name>.groovy`. Such a script was
  built as a step of version 1, which SAP's check accepted and the run refused.
- Go API: an `xslt` step of `iflow.Build` can take its stylesheet from a header (`header`), such as an entry of the Partner Directory.
  `iflow.TestSteps` lets a stylesheet read entries of the Partner Directory it names, and refuses ones that include an address or call
  Java classes that do more than calculate. `iflow.Line` gives the limit of a loop also as SAP's editor writes it.
- New lint rule `broken-resource` (error): an XSLT, schema, WSDL, EDMX or JSON file of a flow is not well-formed, or a stylesheet or
  schema has another root element.
- Go API: `ops.ChangeImpact` also names flows with a copy of a changed XSLT or message mapping, and the flows that use a changed script of
  a script collection.
- Go API: `iflow.TestSteps` and `iflow.NewTestPart` also allow a Request Reply over HTTP or ProcessDirect, which SAP's simulation does not call.
  `TestPart.Calls` lists these calls, so that a test can give the receiver's answer. Send and other adapters stay left out.
- Message paths: a message is linked to the latest earlier one of its own correlation ID before one of another run, and a
  hop with link `header` names the header.
- Go API: `ops.OverviewMessages` gives the message traffic of the whole tenant in a time window with a limited number of
  requests: the tenant's own counts in total and over time, numbers per flow, the failures by flow and reason, and on request the window before. It can be narrowed to one flow.
  `ops.FindMessages` finds messages by message, correlation or application message ID and by custom headers in one
  search, combined with "and" and "or", and says which field matched.
- Go API: `iflow.Line` reads a flow along the way of its messages: processes, steps in order, branches up to where they meet, adapters and
  the processes a step calls, once or in a loop, for views that show a flow as a line.
- Go API: `ops.Graph.CalledFlows` tells which flows the receiver channels of a flow lead to, by their address.
- Go API: `iflow.Uses` lists what a flow needs by name outside itself: credentials, keystore aliases, JDBC sources, data
  stores, variables, number ranges, queues, script collections, message mappings and Partner Directory parameters, with the steps
  and scripts that use it.
- Go API: `ops.NewIFlow` builds the files of a new flow from a description of its steps (`iflow.Build`): known building blocks, or steps and
  adapters borrowed from a flow that exists, with their files and parameters. What it does not know is refused.
- Go API: `ops.CopyIFlowFiles` copies a flow in memory, `ops.AdaptIFlow` changes parameters, settings and scripts of such a copy, and
  `ops.FlowParameters` reads the parameters of a flow with the settings that use them.
- Go API: `ops.FlowPatterns` groups flows that are built alike and names the most typical one; `ops.TemplateFromIFlow` takes addresses,
  credentials and parameter values out of a flow's files, so that it can serve as a template.
- Flows started by a timer are recognised when the timer stands in the event definition, as SAP's editor writes it. They counted as flows
  without a trigger.
- `logs` and test reports name the step with the error text as the failed one, not a step around it or in the exception subprocess that SAP
  marks as failed without a text.
- Exception subprocesses are also recognised when the model only says so by the template of SAP's editor, without the BPMN attribute.
- Graph and discovery: Partner Directory references are also found when they come from an externalised parameter, stand in a script as
  `pd:...`, or have a partner ID decided at runtime (then as `:ID`, like Groovy calls with a variable).
- Fixed: a value of `String.properties` with a backslash before `n` or `r` (`C:\new`) was read back with a line break, so a deployment wrote
  a wrong value to the Partner Directory. Files written by earlier versions are right and are now read correctly.
- Go API: `pdrepo.FormatStrings` and `pdrepo.ParseStrings` work on `String.properties` as text.
- Go API: `ops.ListPDEntryNames`, `GetPDEntry` (and `PDEntry.Text`), `SavePDEntry` and `DeletePDEntry` work on single Partner Directory parameters. Saving and deleting
  refuse when the value is not the one the change was made from, and never write a masked value. `ops.PDTextProblems` checks a text
  for its content type.
- The packages under `pkg/` build for the browser (`GOOS=js GOARCH=wasm`), for tools that run cpictl's core in a
  browser extension; CI checks it.
- `backup create --content-only`: packages, artifacts and parameters, without reading the tenant's credentials metadata,
  keystore, Partner Directory, deployment state or runtime data names. `backup diff` compares only packages and artifacts
  when one side is such a backup.
- `backup diff` ignores the download time SAP writes into `metainfo.prop` and `parameters.prop`: two backups of an
  unchanged artifact no longer differ (`contentSha256` in `index.json`; a backup of an earlier release is still compared
  by the zip's checksum).
- `backup verify`, `restore` and `backup diff` notice damage anywhere in the archive. Before, a changed byte in the
  padding or at the end of the archive could go unnoticed, because its gzip checksum was never read.
- MCP loops: between 00:00 and 01:00 UTC the loop ID was masked as a phone number, so `loop_end` returned a summary file
  that does not exist. IDs now look like `20261231T004153Z-r1a2b3c4d`; existing files keep their names.
- New lint rule `missing-script` (error): a script step names a file the flow does not contain. SAP refuses to deploy it.
- `message trace` shows headers and properties of a step whose message body is empty; before it failed with
  "response code = 204". The headers of SAP's timer are told apart from the flow's own.
- `diff` treats the pool of a process SAP gave a new ID as the same one. Go API: `iflow.DiffOptions.IgnoreEditorFill`
  leaves out what SAP's editor adds when it saves.
- Masking: a name such as `credential:Returns_API` is no longer taken for an IBAN when its length and check sum match by chance.
- Graph: a script used by several flows says that these are separate copies (`copies`), a flow with a draft says so (`draft`).
  Go API: `NeighborOptions.Without` leaves out edge types.
- Go API: `iflow.Outline` writes a flow as short text for an AI model, without drawing, empty settings and secrets.
- Go API for the Web UI's session: `ops.GetFlowStatus` (state, version, addresses, log level, start error of one artifact),
  `ops.NewWebTenant` (undeploys as the Web UI's monitor does) and `ops.Options.AllowDraft`.
- `lint --list-rules -o json` and the MCP rule list say for every rule why it matters (`why`).
- Go API: `BackupOptions.ParametersInFiles` for downloads that already hold the configured parameter values;
  `ops.TechnicalName` tells the runtime's own trace headers and properties from the flow's; `mocktenant.MessageStep`
  and `mocktenant.StepTrace` seed traced messages, `mocktenant.MessageLog` has a `LogLevel`;
  `DiscoverOptions.OnArtifact` hands over the files `DiscoverTenant` downloads.
- Go API: `iflow.TestSteps` and `iflow.NewTestPart` tell which part (of at most 10 steps, SAP's limit) of a flow a test may run without a system or a store of
  the tenant being reached: an allowed list of step types, called processes, exception subprocesses and what the scripts do.
- `iflow layout` draws large flows better: the main way is one straight line, the names of a router's ways have room, processes keep
  their order and places and are as wide as they need, receivers stay near their step, on the side where their line crosses fewer others. A second run changes nothing any more; before, some
  large flows moved again. Go API: `iflow.CheckReadability` lists names on steps or other names and crossing lines.
- Go API: `iflow.MoveShapes` moves or resizes single shapes of a drawing and draws their lines anew; everything else stays
  as it is. `iflow.CompareDrawings` counts what two drawings of a flow draw differently.
- The dependency graph links a flow that calls another one with the full address of the runtime
  (`https://<runtime>/http/orders/in` for an HTTPS sender, `/cxf/…` for a SOAP sender). Before, only ProcessDirect and JMS
  were linked, so such callers were missing.
- Go API: `iflow.Drawing` lists the shapes and lines of a diagram; `iflow.CompareDrawings` also counts removed ones.
- Go API: `ops.ChangeImpact` says which other flows a change can touch: callers, called flows and copies of a changed
  script.

## 0.54.0

Verified independently before the tag (VERIFIED: 6cb7cee).

- SAP disabled the download of integration content on all tenants (SAP Note 3869706): every artifact download answers
  403. cpictl now recognises that answer and reads the artifact from the export of its package
  (`IntegrationPackages('<id>')/$value`) instead, with a warning, so `download`, `sync`, `snapshot`, `compare`,
  `drift`, `discover` and `backup` work again. Artifacts of one package share an export. The export is used only when it
  holds the version and last change the tenant reports (never an older state of a draft), and never for restricted or
  configure-only content of its publisher. SAP may close the export too: keep Git as the source of truth; temporary
  access to the download is a support case (component LOD-HCI-PI-OPS). When the export cannot be used, one error names
  the Note and the reason.
  **One draft blocks its whole package**: SAP refuses to export a package that contains a draft, so none of its flows
  can be read until the draft is saved as a version. The error names the drafts; a backup reports those flows and ends
  incomplete (exit 7).
- `backup create --previous <archive>`: an artifact whose content SAP refuses (a draft in its package) is taken from an
  earlier backup of the same tenant when its version, last change and parameters did not change since; `reusedFrom` in
  index.json says from when. Only drafts and artifacts changed since stay missing. `snapshot --incremental` does the
  same for a Git repository.
- Access scope: a package export is refused under a scope, as before, because it holds every artifact of the package. A
  scoped user therefore still gets the error above. `pdaddress.Reader` (the guard's own reading of ProcessDirect
  addresses) uses the export when its fetch reports the block (`DownloadBlocked() bool`, as `httpclnt.HTTPError`).

## 0.53.0

Verified independently before the tag (VERIFIED, see cpicli#114).

- Access scope: the artifact map (artifact to package of the allowed packages) is rebuilt in the background while
  the last good map, at most 5 minutes old (or Refresh, if longer; as after a failed rebuild), answers. A scope of ~200 packages takes about a
  minute to list; every 30 s a request waited for it, longer than cpictl's 30 s client timeout, so test harness
  calls through the gateway with a personal user were refused. Only a guard without a usable map waits.

## 0.52.0

Verified independently before the tag (VERIFIED, see cpicli#112).

- Test harness through an access scope: the ProcessDirect addresses come from a cache keyed by deployment (runtime
  version and DeployedOn) instead of a map of every visible artifact rebuilt every few minutes. A lookup reads the
  tenant's runtime list (one call) and only the archives of deployed flows in the scope that were deployed again
  since their last read. A developer's scope over a whole development tenant took longer than the 2-minute build
  limit, so every harness call was refused; now only the first lookup reads, the next ones answer at once.
  `scope.AddressCache` can be shared by the guards of one tenant (`Guard.Addresses`, the cpictl gateway); a guard
  without one keeps its own. A flow changed and deployed during a lookup is read again (cpicli#65), as before.

## 0.51.1

Verified independently before the tag (four rounds, the last VERIFIED; see cpicli#110).

- Test harness through an access scope (the cpictl gateway): the map of ProcessDirect addresses is read in parallel
  (8 archives at once, as the artifact map) and detached from the request. A client that gave up during the build
  (cpictl's 30 s timeout; a scope with 36 flows took longer read one by one) cut it short, and the flows not read
  yet were missing from a map that was then kept: every harness call was refused ("... is not one"). A build cut
  short by its own timeout is no longer kept.
- Independent verification of the change above: the address map is stamped with the start of its build, not its
  end (S2). A flow read early in a long build, then changed and deployed while the build ran, was not read again, so
  its old address could reach whichever flow listened on it next (the weakness existed before; the detached build
  that runs up to 2 minutes widened it). Of concurrent builds only a newer one replaces the kept map, and a panic
  while reading an archive leaves that flow without an address instead of ending the process.
- Second verification: the re-read check compares the flow's last change with the stamp of the map that named it,
  not of the map kept now (S2). A build not kept (its timeout, or a newer build kept first) returned an old address
  that skipped the check.
- Third verification: the re-read after a flow changed uses only a map whose build started after the re-read
  began (S3). A concurrent build that read the flow before its change, kept between the reset and the re-read,
  could answer it with the address the flow had left.
- Windows: a repository `cpictl.yaml` path starting with `/` (`/etc`) is refused as a path outside the repository
  with the right message; a `.cpi` link to a folder inside the working folder is no longer taken for one leading
  outside when the folder is spelled with short names (`RUNNER~1`); the MCP write confinement removes `..` by the
  text of the path, as Windows does (`new\..` needs no folder `new`). The Windows CI job is green again.

## 0.51.0

Verified by the cpictl gateway's independent verifier before the tag.

- `cpictl compare` (and MCP `compare`) skips a tenant package or artifact whose ID is not a plain ID (letters,
  digits, `_` `.` `-`, not starting with a dot; on Windows also not ending with one and not a name Windows reserves
  such as `CON` or `NUL.txt`) and reports it in `errors`: such an ID could have placed the download outside the
  comparison's scratch folder. A `..` entry in a git archive is refused.
- `cpictl mcp`: folders are created only inside `--root` (or cpictl's own scratch folders); a path that would leave
  it is refused before any folder is made. A `..` after a linked folder is resolved from the link's target, as the
  system resolves it. The script-case plan file (`build/cpictl`) and content downloads are confined too. A link to
  nothing in the path is refused. File copies (`copy_iflow` and the other copies) replace the target in one step
  and are confined like every other write. A scratch folder stops being writable once it is removed. A path that
  names a folder (`a/b/`, `.` or `..`) is an error instead of a file written inside it.
- Credentials files: a key given as a YAML alias (`*k :`) or with a YAML tag (`!!binary …`) is refused; it could hide
  that it sets a description.
- `pkg/atomicfile` (the MCP write confinement) is on the list of paths whose changes need the independent security
  verification before a release (SECURITY.md).
- File copies (`copy_iflow`, sync, transport, artifact downloads) no longer copy the source file's mode: a new
  copy gets the usual mode (0644 less the umask), and an existing target keeps its own. CPI artifacts carry no
  executable files, and git file modes no longer change through a copy.

## 0.50.0

Verified by the cpictl gateway's independent verifier before the tag.

- `cpictl mcp` confines every rewrite of a local file to its `--root`: a linked `.iflw` (or a linked folder) in the
  root that points outside it is reported as an error by `layout_iflow`, `lint_fix` and the other writing tools, and
  the file outside stays untouched. Before, a link let these tools rewrite a model outside the root. cpictl's own
  scratch folders (the tenant side of `compare`, downloads) are allowed. `.cpi/lint.yaml` script collection IDs
  (`packageCollection`, `sharedPackage`, `sharedCollection`) must be one plain ID (letters, digits, `.` `_` `-`).
- Safe file writes: a link to nothing is an error (not written through), a new file gets the usual permissions less
  the umask, and `cpictl configure pull`, manifest version updates, `lint --fix` (new scripts) and the snapshot
  restore of parameters also replace files in one step.

## 0.49.0

Verified by the cpictl gateway's independent verifier before the tag.

- Catalogue cache: the first reads of a cache folder wait for its write check (a fresh `cpictl mcp` answering
  several requests at once in a read-only folder).
- Local model files are replaced in one step (a temporary file, synced and renamed over it): a call reading the same
  file at the same time no longer sees it cut short. This covers `layout_iflow` and `cpictl iflow layout`, `lint --fix`,
  content normalisation, `copy_iflow` and the MCP file writes. A linked file is written where the link points (the
  link stays), hard links and on Windows a file open elsewhere are written in place, the mode and (as root) the owner
  are kept. A temporary file left by a killed process is not packed into an upload. An empty model, or one without a
  root element, is an error instead of an internal error (nil dereference).
- Tests: `go test -count=2 ./internal/cmd` passes (the `--read-retries` default no longer follows an earlier run).

## 0.48.0

Verified by the cpictl gateway's independent verifier before the tag.

- Catalogue cache: an unreadable drop marker, or one dated in the future, counts as a drop now and is written
  again; a copy from the same clock tick as a drop is not used; old temporary files are removed when the cache is
  opened. Something else in the drop marker's place is replaced; a copy dated in the future (the clock was ahead)
  is fetched again; a copy that cannot be written no longer fails the request; while a drop cannot be recorded
  (read-only or full cache folder), no cached copy is used and the marker is tried again after a minute; a cache
  folder that cannot be written is not used for copies at all. Terminal output of `cpictl catalog` also drops
  zero-width and other invisible format characters (not ZWJ, ZWNJ).

## 0.47.0

Verified by the cpictl gateway's independent verifier before the tag.

- `cpictl catalog get|list` and the MCP tool `catalog_doc` read the cpictl gateway's system catalogue (#106): the
  page of every flow (`docs/flows/<id>.md`: description, triggers, receivers, parameters, scripts, callers and
  callees across teams, reuse status, the team's guide) and the overviews. `catalog_doc {"flow": "iflow:<id>"}`
  goes straight from a `graph_search` hit to the flow's page. Fetched with your gateway login from the gateway
  only, cached per user (`--max-age`, `--catalog-max-age`, default 15m, then a conditional request; a new bundle
  refreshes every page), the cached copy (up to 7 days old) used when the gateway is down, none after a `401`, a
  `403` or a withdrawal; a page you may not read answers like a missing one. See
  [docs/catalog.md](docs/catalog.md).
- Gateway skills: a damaged cached file is removed when it is read and fetched again; file paths with invisible
  characters (U+200B, U+00A0, U+2028, variation selectors, other default-ignorable ones) are refused; duplicate
  paths are found across all case pairs (`s`/`ſ`, `σ`/`ς`).

## 0.46.0

Verified by the cpictl gateway's independent verifier before the tag.

- `cpictl mcp` also serves the skills of the cpictl gateway, next to its own: the gateway adds a customer's skills
  without a copy in every repository. They are fetched with your gateway login from the gateway's own origin only
  (no redirects), every file checked against its digest, cached per user, refreshed in the background
  (`--skills-max-age`, default 15m) and served from the cache when the gateway is down. MCP `2026-07-28` clients
  see them under `skill://gateway/<name>/`, older clients through `help` and `cpictl://skills/`. A skill of cpictl
  wins on a name clash; a gateway skill's front matter is read strictly and may only use an agreed list of keys (no
  `allowed-tools`: it never pre-approves tools). `--gateway-skills=false` turns them off. The gateway side (a
  signed skills bundle) is described in [docs/gateway-skills.md](docs/gateway-skills.md).
- Skill `grilling` (MIT, by Matt Pocock): stress-test a requirement, plan or decision in rounds of numbered
  questions, each with a recommended answer, until nothing is left assumed. Served like the other skills (`cpictl
  skills install`, the MCP Skills extension, `help`). Note that `cpictl skills install` replaces a `grilling`
  folder you already have.

## 0.45.1

Verified by the cpictl gateway's independent verifier before the tag.

- `--graph` URLs: a gateway that does not answer no longer makes every MCP graph tool wait a minute. With a cached
  copy cpictl waits at most 5 s for the gateway to answer (a large graph then has up to 60 s to download), and
  after a failed request it does not ask the gateway again for a minute (copy or error at once). A graph URL with a
  query string is refused. A cached copy that does not match its checksum (changed, or written by another process
  in between) is fetched again; a cache folder that is a symbolic link or belongs to another user is refused, one
  writable by others is made private. An IPv6 gateway without a port matches its URLs. A cancelled MCP call does
  not start the minute's pause (#104).
- Graph: a comment between import lines (`// JSON helpers`) is no longer taken as the script's header, and
  annotations with nested parentheses (`@Foo(bar = @Baz(1))`) are recognised as annotations (#103).

## 0.45.0

Verified by the cpictl gateway's independent verifier before the tag.

- `--graph` (`cpictl graph`, `cpictl mcp`, and `graph:` in your profile) also takes an `https://` URL on the cpictl
  gateway: a shared graph built centrally and served behind the login developers already use (once the gateway has an
  endpoint that serves one; this is the cpictl side). It is fetched with
  the gateway token only from the gateway's own origin (any other host is refused before a request; redirects are
  not followed), cached per user with its ETag, used without a request within `--graph-max-age` (default 15m) and
  revalidated after it; `cpictl mcp` refreshes it without a restart. If the gateway cannot be reached, the cached
  copy is used with a warning; without one the graph is left out and the local graph works. See
  [docs/graph.md](docs/graph.md#from-the-cpictl-gateway) (#104).
- Graph: a script's file header comment is also found after the `package` and `import` lines (Groovy scripts usually
  put it there), so `header` is set and `graph search` matches its words. A line like `@Field final X = ...` is a
  declaration: a comment above it is the file's, not the next function's. JavaScript skips `"use strict"` and
  imports over several lines (#103).

## 0.44.0

Verified by the cpictl gateway's independent verifier before the tag.

### Breaking: a repository `cpictl.yaml` may only set an allowlist of keys

A `cpictl.yaml` committed in a content repository (the project file) is written by anyone who can commit to it.
Up to 0.43 it could set any flag of any command, which let a commit override what you chose: switch your `read-only`
or `redact` off, answer `--confirm` for `delete`, widen `cpictl mcp` with `root: /`, or overwrite a file outside the
repository through a committed symbolic link (`output-file: out.json` with `out.json -> ~/.ssh/config`). From 0.44.0
a project file may set only:

- the connection without secrets: `tmn-host`, `oauth-host`, `oauth-path`, `oauth-clientid`, `tmn-userid`,
  `runtime-oauth-host`, `runtime-oauth-clientid`, `runtime-userid`, `runtime-location-id`;
- `read-retries` and `versioning`;
- the command sections `compare:`, `components:`, `configure:`, `deploy:`, `drift:`, `lint:`, `orchestrator:`,
  `pd-deploy:`, `pd-snapshot:`, `restore:`, `snapshot:`, `sync:`, `undeploy:`, `update:` (the keys each section
  reads are listed in [docs/configuration.md, Project file](docs/configuration.md#project-file)).

Values are a single string, number or bool or a list of them. Every text value in a section except the commit
message and author (`gitCommitMsg`, `gitCommitUser`, `gitCommitEmail`) is treated as a path: relative, without `..`,
no variables (`$HOME`, `${USER}`; a regex's closing `$` is fine), and not leading out of the repository through a
symbolic link. A repository file may not switch on `prune: true`, `full-sync: true`, `allowDowngrade: true`,
`overwriteLocal: true` or `dryRun: false` (give them on the command line), and its hosts must use `https://`.
**Hosts and credentials:** once a secret is configured (profile, home file, keychain, environment or flag), a
`tmn-host`, `oauth-host` or `runtime-oauth-host` in the repository file must equal the host you set yourself; one
you set nowhere else is refused. If you keep the secret in the environment, set the host there too
(`CPICTL_TMN_HOST`, `CPICTL_OAUTH_HOST`) or in your profile. Any other key stops every command in the repository with exit code 2:

```
<repo>/cpictl.yaml contains output-file, which a repository file may not set: put it in your profile,
$HOME/cpictl.yaml or on the command line (--output-file). ...
```

**What to do after upgrading:** if your repositories use only the documented layout (`orchestrator:`, `configure:`,
`deploy:`, `sync:`, `snapshot:`, `pd-deploy:` sections and the hosts, as in `docs/examples/project-cpictl.yaml`),
nothing. Otherwise, in each content repository:

1. Run `cpictl doctor` in the repository. It names the first key that is no longer allowed (or runs).
2. Move that key by who should get it:
   - **a destructive default** (`prune`, `full-sync`, `allowDowngrade`, `overwriteLocal`,
     `dryRun: false`): onto the command line of the pipeline or person that means it (`--prune`);
   - **a team default of a command with a section**: into that section of the same file, e.g. a top-level
     `parallel: 5` used for snapshots becomes
     ```yaml
     snapshot:
       parallel: 5
     ```
   - **your own setting, for every repository** (`events`, `summary`, `read-only`, `redact`, `debug`, `mode`,
     `tools`, ...): into your profile (`~/.cpictl/<name>.yaml`) or `$HOME/cpictl.yaml`, same key and value;
   - **one pipeline's setting**: onto the command line (`--output-file x.json`) or into the pipeline's environment
     (`CPICTL_OUTPUT_FILE=x.json`; the flag name in upper case, `-` as `_`);
   - **the MCP server of this repository** (`root`, `mode`, `tools`, `read-only`, `branch-policy`, `loop-*`, ...):
     into the server's arguments in `.mcp.json`, e.g. `"args": ["mcp", "--mode", "discover", "--read-only"]`.
3. Repeat until `cpictl doctor` runs, then commit the repository file.

Also new: if `.cpi` (where cpictl writes discovery, graph, pending deployments, snapshot state and more), or
anything in it at any depth, is a symbolic link leading out of the working directory, or a link to nothing, every
command stops with exit code 2. Replace the link with a folder or file of its own. cpictl also writes these files
through the folder that holds `.cpi` (Go's `os.Root`), so a link leading out fails the write itself (#101).

### Changes

- Security: the OAuth token server took its scheme and port from `tmn-host`, so `tmn-host: http://localhost:80`
  sent the client secret over plain http to port 80 of the real token server. The token server now has its own
  scheme and port: https and 443 unless `oauth-host` names others (only a local token server for tests follows a
  local tenant) (#101).
- Security: `oauth-path` was pasted into the token URL as given, so `oauth-path: "@evil.example.com/oauth/token"`
  sent the client secret to another host. The token URL is now built from its parts and its host checked before
  anything is sent; `oauth-path` must be a plain path such as `/oauth/token`, from any source (#101).
- Security: a profile secret kept in the OS keychain was sent to the host a repository `cpictl.yaml` named when the
  profile file itself held no other credential (for example the user ID from the environment). Keychain secrets now
  count as the profile's credentials, and a repository host that differs from the profile's stops cpictl (#101).
- `cpictl mcp --graph <file>` and `cpictl graph ... --graph <file>` (repeatable; for the MCP server also `graph:` in the
  config file): read-only extra graphs, also outside `--root`, joined to the local graph. Search, neighbours and paths
  run on the union (the local graph wins for its nodes; each node names its graph in `graph`), so a path from a team's
  flow into a shared catalogue is found. A tool argument still cannot read outside `--root` (#99).
- `discover --dir` is repeatable (`--dir team-a=../team-a/packages --dir team-b=../team-b/packages`): one discovery
  and graph over several repositories, with the label as `source` on packages, flows and collection scripts. Flows are
  linked across them. `graph search --source` and the MCP `graph_search` `source` argument filter by it; `graph
  neighbors` and `graph path` show the source of each node. A package or flow ID in two sources is an error unless
  `--allow-duplicates` (the graph then names them `<source>/<id>`) (#97).
- Graph search finds what content says it is for: script nodes carry the file header comment (`header`; also for
  JavaScript), package nodes `name`, `shortText` and `description`, iflow nodes the flow's `description` (#100).
- `discover --dir` follows symbolic links to package and artifact folders (a loop is walked once), and fails when a
  folder with content holds no artifact instead of writing an empty discovery (#98). The MCP `discover_tenant`
  `local_dir` follows a link, to a folder or a file, only when its target stays below `--root` (#101).
- The confined MCP `discover_tenant` walk also lists directories through the root (#101).
- Built with Go 1.27.5 (CI and release workflows on 1.27; go.mod requires Go 1.27). Dependencies updated:
  golang.org/x/crypto 0.61, x/net 0.65, x/oauth2 0.38, go-git 5.19.4, spf13/pflag 1.1.0 and others; no new modules.
  With pflag 1.1.0 the help shows boolean flags as `--name[=true|false]`; they are used as before. The code is
  modernised with `go fix` (Go 1.27): `sync.WaitGroup.Go`, `errors.AsType`, `strings.SplitSeq`, `maps.Copy`,
  `slices.Backward`, range over integers; no change in behaviour.
- Credential descriptions: the shared-variable check also walks array fields of the credentials file (none today, #96).

## 0.43.0

Verified by the cpictl gateway's independent verifier before the tag.

- Credential descriptions: a description variable is compared with the secrets' variables ignoring case, as Windows
  reads them (`cpi_desc_x` for a secret next to `CPI_DESC_X` for a description is refused, #96).
- Gateway scope: `POST <Type>DesigntimeArtifactSaveAsVersion` is allowed with `upload` on the artifact named by `Id`, so a
  release whose only change is the version label no longer fails under a scope (#95). Only as cpictl sends it: POST,
  no body, exactly `Id` and `SaveAsVersion`; a missing or repeated `Id`, another parameter or a body is refused.
- `orchestrator --plan` shows a version label change also when the content is unchanged (`designtimeBefore` in the
  plan item; the text plan and the summary show `1.0.4 -> 1.0.5`).

## 0.42.0

Verified by the cpictl gateway's independent verifier before the tag.

- Credential descriptions: `credentials apply` reads a description as text or from the vault
  (`description: {env: CPI_DESC_â¦}`). A description is read only from a `CPI_DESC_*` variable, never from a file or
  another variable, and a description with a YAML anchor or alias is refused; a variable that a secret of the file also
  reads is refused too (#94). A description must be text: an empty `description:`, a number or a bool is refused.
  Left out, an update keeps the description the tenant has,
  for `apply` and `credentials set-*` alike: a vault sync no longer wipes a description written in the Web UI
  (before, every update set it to empty). Azure Key Vault keeps it as a `description` tag of the secret
  ([docs/vault.md](docs/vault.md#descriptions)).
- Release: `pkg/ops/text.go`, `pkg/ops/backup.go`, `pkg/ops/backuprestore.go`, `pkg/cpi/security.go` and
  `internal/cmd/security.go` need the independent verification before a tag.

## 0.41.0

Verified by the cpictl gateway's independent verifier before the tag.

- MCP `2026-07-28`: the server now also speaks the stateless revision (no `initialize`, the protocol version and
  client capabilities in each request's `_meta`, `server/discover`, `resultType`, caching hints, `-32022` for an
  unknown version) next to `2025-11-25` and older with `initialize`, on the same stdio stream. With it comes the
  Skills extension (`io.modelcontextprotocol/skills`): `skills/list`, `skills/get` and `skill://<name>/<file>`
  resources serve the embedded cpi skills with digests to agents without the plugin. A `2026-07-28` client gets
  every tool in the default on-demand mode, since it cannot be told that the tool list changed. See
  [docs/mcp.md](docs/mcp.md#protocol-versions). A cancellation ends only a call of its own era, and a `_meta` that is
  not an object is refused (#93).

- `configure pull --declared-only` also finds a propdef stored with a leading `/` (#92).
- Release: `internal/cmd/deploy.go` and `internal/cmd/pending.go` (which tenant a deployment goes to) need the
  independent verification before a tag (#92).

## 0.40.1

Verified by the cpictl gateway's independent verifier before the tag.

- `configure pull --declared-only` reads the flow's `parameters.propdef` only at its path in the archive: an entry
  outside it (`../src/â¦`) is not taken for it, and an archive with two entries for it is refused (#91).
- `deploy --pending --plan` on a pending file without a tenant says it plans, not that it deploys (#91).
- SECURITY.md: a fix for an S1 or S2 finding of the independent verification is verified again before the tag,
  whatever files it touches.

## 0.40.0

Gateway support for every command, and cleaner configure files. The security-relevant changes (connection and
profile handling, tokens of gateway profiles) were checked by the cpictl gateway's independent verifier before the
tag.

- **`configure pull` leaves out SAP's own parameters (#87).** `SAP_ProfileId` (the runtime profile), which SAP's
  Configurations API returns for almost every flow, landed in the configure files, and `cpictl lint` then failed on
  each (`configure-unknown-parameter`). SAP's own parameters (`SAP_ProfileId`) are left out unless the flow declares
  them; another `SAP_*` name may be the flow's own and is kept. New `--declared-only` (config
  `configure.pull.declaredOnly`) also leaves out values the tenant keeps for parameters the flow no longer declares,
  by reading each flow's `parameters.propdef`; a flow without one is written as the tenant has it, with a warning. The JSON result lists the files and
  what was left out (`leftOut`, with the reason).

- **Every command works through the cpictl gateway (#86).** `orchestrator` refused gateway mode ("CPI host (tmn-host) is
  required"), so a release pipeline with a team client and no SAP key could not deploy artifacts. Fixed in one place for
  every command: the tenant is named by `cpi.TenantID` of the gateway URL (`gw.example.com/t/dev`) or the host, so
  snapshot states, pending deployments (`--defer-deploy`, `deploy --pending`), backups, `doctor`, `discover`,
  `components learn` and the MCP server name the gateway's SAP tenant, and a file of another SAP tenant is still
  refused. `compare tenant:<profile>` takes a gateway profile (with its own sign-in), `profile list` shows a
  profile's gateway, and `doctor` checks the gateway token instead of SAP credentials. A test runs every command
  through a gateway, and another refuses new code that reads the tenant host directly. A pending file written
  through a gateway by an older cpictl (no tenant) is deployed once with a warning and then names that SAP tenant,
  so a later run against another tenant is refused (#88). `backup diff` against the tenant names it through a
  gateway too.

## 0.39.1

Verified by the cpictl gateway's independent verifier before the tag.

- **`pd deploy` stays inside your grant.** Under a scope, or through the cpictl gateway (with the scope its `/whoami`
  reports for the SAP tenant), `pd deploy` without `--pids` deploys only the local partners you may change and
  warns about the skipped ones, so a full sync of a whole local tree no longer collects a refusal per foreign
  partner. A `--pids` entry outside the grant is refused (exit 9) before any request. A dry run needs `read` only.
  When the gateway's `/whoami` cannot be read, the deploy runs as before and the gateway decides each request.
- Scope: a Partner Directory list's `$select` must include `Pid` (the rows are decided by it; without it the answer
  was empty), and the list's paging options no longer name `$orderby`, which these lists refuse (#83).

## 0.39.0

Partner Directory access under a scope, for the cpictl gateway's partner grants (#82). Verified together with the
gateway's change by its independent verifier before the tag (four rounds).

- **Scope: partner grants with their own actions.** A scope grant can name Partner Directory partners
  (`grants: [{partners: ["ONE_*"], actions: [read, pd-write]}]`) besides or instead of packages, and `deny` can
  name partners (`deny: [{partners: ["SAP_*"]}]`). Until now partners took the top-level actions only, so a scope
  with packages and partners could not give them different actions. This is the form the cpictl gateway needs to
  grant Partner Directory access per policy rule. Scopes without partner grants behave as before.
- **Scope: nothing below a partner.** Every request below `Partners('X')/â¦` is refused under a scope: it was decided
  by the partner in the URL, while a key there (`Partners('X')/StringParameters(Pid='Y',â¦)`) or a create's body could
  name another partner, and its answers were not filtered. cpictl reads and writes parameters by their own URLs,
  so no command is affected.
- **Partner Directory lists behind a scope's filter page correctly.** `pd snapshot`, `pd list` and full sync
  stepped `$skip` by the entries left after the filter: a page holding only other partners ended the list
  (`pd snapshot --pids ONE_R` wrote nothing when 1,200 other parameters sorted first) and short pages were read
  again (`pd list` repeated rows). The guard now adds `__next` while the tenant has more entries (only to a list
  that selects nothing, or a Partner Directory list filtered by a partner of the scope), a list without count and
  `__next` ends, and `pd snapshot --pids` and full sync ask the tenant for each partner's parameters
  (`$filter=Pid eq â¦`).
- **Scope: Partner Directory lists take only `$filter=Pid eq '<partner>'`** for a partner the scope reads. Another
  filter (`startswith(Pid,â¦)`, `Value eq â¦`, a partner outside the scope) is refused: it asked the tenant about
  hidden partners and values. `pd get` and `pd snapshot --pids` on a partner outside the scope are refused (exit 9)
  instead of returning nothing. Other query keys on these lists are refused too, also `$orderby` (where hidden rows sort would tell about their
  values) and a `$select` of anything but the entities' own properties.
- **Scope: `$batch` parts only in binary transfer encoding.** A part in quoted-printable or another encoding is
  refused: the guard decoded it and could decide another request than the tenant reads. cpictl sends binary parts.
- **`pd deploy` keeps masked values.** A value that is only `â¢â¢â¢â¢` (a secure entry as a snapshot through a masking
  MCP server or the cpictl gateway writes it) is kept on the tenant: neither written nor, with `--full-sync`,
  deleted, so a snapshot deploys back as it is. A value with `â¢â¢â¢â¢` inside it is still refused.
- `pd snapshot --pids` and `pd get` warn when a partner has no parameters or no access, instead of finishing silently.

## 0.38.6

Verified by the cpictl gateway's independent verifier before the tag.

- Masking: in JSON that does not parse, a bare value under a sensitive name that an escaped quote cuts
  (`"password": ab\"cd`) is masked to the next delimiter, not only up to the quote (#80).

## 0.38.5

Verified by the cpictl gateway's independent verifier before the tag.

- Masking: a `â¦Required` field stays readable only with `true` or `false`, a `â¦ExpiresIn` field only with a whole
  number of up to ten digits. Broken text (`"passwordRequired": thisIsMySecret`), card numbers and PINs under them
  are masked; in JSON that does not parse, a bare value under a sensitive name is masked whatever its first
  character (#79).

## 0.38.4

Verified by the cpictl gateway's independent verifier before the tag.

- Masking: `â¦Required` and `â¦ExpiresIn` fields stay readable only with a number or a boolean
  (`passwordRequired: true`, `tokenExpiresIn: 3600`); a string under them is masked again, as up to 0.38.2 (#78).

## 0.38.3

Two gaps the cpictl gateway found while reviewing its server-side masking (#77). Verified by the gateway's
independent verifier before the tag (three rounds; no masking lost, linear time). The linear-time tests in
pkg/mask compare n against 4n instead of an absolute time, so a loaded machine does not fail them (#78).

- **Scope guard:** system query options are accepted only in the spelling cpictl writes them (`$filter`, `$expand`,
  â¦). An option in another case (`$EXPAND`), with blanks around it, or with an encoded or look-alike dollar is
  refused under a scope.
- **Masking:** JSON that does not parse as one document kept its `"password": "â¦"` values readable. A leading byte
  order mark, NDJSON (one document per line), trailing data after a document and truncated JSON are now masked by
  key: each document of a sequence as JSON, anything else line by line, including a value cut off at the end.
  Numbers, lists and objects under sensitive names are masked whole, as in JSON; reference names (`credentialName`,
  `tokenExpiresIn`, `passwordRequired`) stay readable. `"name": "value"` pairs under sensitive names inside other
  text (a log line with a body) are masked too. Masking counts report only what was masked.

**What to do:** nothing.

## 0.38.2

- **Release archives carry the third-party licenses.** cpictl's binary contains about 40 open-source libraries
  (BSD, MIT, Apache-2.0, one MPL-2.0). Their licenses ask binary distributions to include their notices, which the
  archives up to 0.38.1 did not. Every archive now has `licenses/`: [THIRD_PARTY_NOTICES.md](licenses/THIRD_PARTY_NOTICES.md)
  lists each library with version and license, `licenses/third-party/` holds the license texts and the NOTICE
  files of Apache-2.0 libraries. `scripts/third-party-notices.sh` regenerates both from what the binary links.
  No change to cpictl itself.

**What to do:** nothing; redistributors of cpictl binaries should ship the archive's `licenses/` folder with them.

## 0.38.1

Masking in 0.38.0 masked a few values that are no secrets (#76). Nothing leaked; this makes the output usable again.
Verified by the cpictl gateway's independent verifier before the tag (three rounds, no leaks, linear time).

- `secretEnv` (the variable a credential's secret comes from) and other metadata of a credential stay readable
  inside credential lists, even when their name holds a sensitive word.
- Lists of consecutive 4-digit numbers (`ports 5000 5001 5002 â¦`) are no card numbers.
- Digits inside hex IDs (GUIDs, MD5 to SHA-512 hashes in hex) are neither card nor phone numbers. Card and
  phone numbers glued to text (`4111â¦JOHN SMITH` in an IDoc, `call+49â¦`) are still masked.
- A `secretEnv` value is shown only in cpictl's format (`CPI_SECRET_â¦`), and the caller's own sensitive
  names (`--mask-config` names, `--mask-pattern`) also apply to credential metadata.
- The release gate now also requires an independent verification for changes to the masking code (`pkg/mask`,
  `pkg/secretscan`, `internal/cmd/redact.go`).

**What to do:** nothing; update from 0.38.0 when convenient.

## 0.38.0

**AI data protection.** Whatever an AI agent reads through cpictl goes to its model provider. From this release
cpictl keeps tenant data out of it by default where it can: message payloads and error texts are withheld, personal
data and secrets are masked as `â¢â¢â¢â¢`, and the operator decides how much an agent may see
([docs/ai-agents.md](docs/ai-agents.md)). Also: clean backups of tenants with SAP standard content, and a stricter
access scope. Verified by the cpictl gateway's independent verifier in four rounds on the mock tenant (#75)
before the tag.

**What to do:**

- **`cpictl mcp` users: payloads and error texts are now withheld by default.** Payload tools return
  `[payload withheld: N bytes; â¦]`; `errorText`, step errors and error group samples `[error text withheld: â¦]`;
  custom header values read `â¢â¢â¢â¢`. If your agent needs them, start the server with `--send-payloads` (they still
  pass the value masker). `save_to`, `get_content` and `response_of` need it too. Masked values read `â¢â¢â¢â¢` instead
  of `***`, and a withheld payload no longer carries a `sha256`.
- **Agents with a shell (Claude Code, Codex, â¦):** set `redact: true` in the profile (or `CPICTL_REDACT=true`,
  `--redact`) so that `cpictl`'s own output is masked the same way. It is on by default in gateway mode;
  `--no-redact` turns it off.
- **CPI Studio and the cpictl gateway:** start `cpictl mcp` with `--masking-control full` and keep `set_masking`
  away from the agent, so that you decide what it sees; mask your own data with `pkg/mask` (or `cpictl mask`), so
  that all three mask the same way.
- **Content repositories:** mark Partner Directory entries that hold secrets in
  `.cpi/secrets/partner-directory.json`. Consider making the new lint rule `hard-coded-secret` an error in
  `.cpi/lint.yaml`.
- **Backup pipelines:** a backup of a tenant with SAP standard content now exits 0. Remove any workaround that
  filtered the "could not be downloaded" warnings of READ_ONLY packages: exit 7 means a real gap again.

**New:**

- **`pkg/mask`, one masker for cpictl, the gateway and CPI Studio (#70).** Standard library only. It masks IBAN
  (mod-97 checked), e-mail, phone numbers with a country code, payment cards (Luhn checked, card-shaped), JWTs,
  `Bearer`/`Basic` credentials, private keys, credentials and signatures in URLs, values under sensitive names, and
  your own path (`//Customer/Name`) and regex rules. JSON stays valid and numbers keep their digits; `InPlace` and
  `Writer` keep the line layout; `Stats` counts per detector and never holds a value.
- **`cpictl mcp` masks every result (#71).** On top of the withheld payloads: every string passes the value
  masker; identifiers the agent passes back (`â¦Id`, `â¦Guid`, hashes) stay intact; write tools refuse arguments that
  carry `â¢â¢â¢â¢`; the debug log counts masked values per detector.
- **Masking under control.** `get_masking` shows the policy, `set_masking` changes it while the server runs, as far
  as `--masking-control` allows: `tighten` (default, only more masking: safe to leave to the agent), `full` (for a
  client that keeps the tool from its agent), `fixed`. Rules come from `--mask-config` (YAML or JSON).
- **`cpictl --redact` (#72):** the same for the CLI: text output masked line by line on stdout and stderr, the JSON
  result like `cpictl mcp`'s. `auth`, `whoami`, `profile` and `version` are not redacted. Under an agent with
  redaction off, cpictl says so once.
- **`cpictl mask [file...]` and `cpictl mask config`:** mask files or stdin with the same rules (`--detector`,
  `--name`, `--rule`, `--lines`) and check a rules file.
- **Secure Partner Directory entries (#73):** marked entries never return their value from `get_pd_parameters` or
  `pd get` (`"secure": true`, name and size visible). A damaged marks file withholds every value. `pd deploy`
  refuses local values carrying `â¢â¢â¢â¢`.
- **Hard-coded secrets in scripts (#74):** `secretscan.LineSecret` judges literals only, so runtime credential code
  (`cred.getPassword()`, `"Bearer " + token`) is no finding. The lint rule `hard-coded-secret` reports the line and
  the kind, never the value; MCP results and redacted CLI output show such lines as `â¢â¢â¢â¢`.

**Fixed and hardened:**

- **`backup create` and standard content (#69).** Artifacts of READ_ONLY packages (copied from Discover) are backed
  up with version and parameters only, marked `"skipped": "standard content"` in index.json. SAP refuses to export
  "configure only" content (HTTP 400), so every such backup ended with exit 7, and a restore copies standard content
  from Discover anyway. The manifest counts them (`standardContentArtifacts`, `standardContentPackages`).
- **A failed artifact download keeps the flow's parameters (#69).**
- **Access scope (#66, #49):** a write body may have at most 256 keys (checked while it is read) and no U+FFFD or
  escaped surrogates. The tenant-wide `RuntimeLocationListCommand` read is documented and pinned by a test.
- `iflow.SensitiveName` also covers `passphrase`, `pwd`, `api_key` and `private_key`.
- **From the verification of the release candidate (#75):** gateway mode always redacts (`--no-redact` is ignored
  there); name/value pairs in any spelling (`key`/`value`, `id`/`value`, `Name`/`Value`) are masked; identifier
  fields still pass the e-mail, IBAN, token and key detectors; private key blocks in scripts are masked whole;
  IBAN and card numbers followed by more text are masked; new connection-string detector (`SharedAccessKey=`,
  `AccountKey=`, â¦), short `Basic` credentials, `bearer:`, e-mail addresses with umlauts, URL passwords with `/`
  or `@`, cut-off private keys; `set_masking` is atomic; unknown keys in `--mask-config` are errors; uploads of
  files carrying `â¢â¢â¢â¢` are refused; nested write bodies under a scope are refused before they are read;
  `RuntimeLocationListCommand` is GET only; Partner Directory marks match in any case; MCP error texts are
  masked; `runtimes watch` is masked under `--redact`.
- **From the second verification (#75):** card numbers after `-` and inside longer digit runs (`qty 12 4111â¦`)
  are masked; quoted, braced and bracketed connection-string passwords are masked; MCP masks name/value pairs
  like `cpictl mask` (any name key, every value key, any value type) and values of any type under a sensitive
  key; in gateway mode a `--mask-config` can only add masking, `--send-payloads` is ignored and `set_masking`
  only tightens; a repository's `cpictl.yaml` can no longer loosen masking; IBANs need their country's exact
  length (hashes and GUIDs keep their value) and match identifier fields only whole; a `d` wrapper holding an
  array or a deep object is refused before it is parsed; configuration updates carrying `â¢â¢â¢â¢` are refused;
  short `Basic` credentials and URL passwords with `@` and `/` are masked whole.
- **From the third verification (#75):** inside a credential container (`credentials`, `userCredentials`) every
  value but metadata (name, kind, user, client ID, token URL, â¦) is masked, also under keys no rule knows;
  escaped quotes and braces in connection strings (`""`, `''`, `}}`) and unterminated values are masked to their
  end; configure files with `â¢â¢â¢â¢` are refused when loaded, before the batch path; a repository `cpictl.yaml` can
  no longer set `mask-config`; card numbers need a card network's prefix, every network included (Visa,
  Mastercard, Maestro, Mir, RuPay, UnionPay, American Express, Diners, JCB, Discover; lists of years are no cards);
  an IBAN word in an identifier field is masked; a `d` value that is not an object is refused before it is read.

## 0.37.0

**Fixed (seen on real tenants):**

- `keystore generate-key-pair`, `keystore generate-ssh-key` and `credentials apply` for SSH keys no longer send
  the `update` query option, which real tenants refuse (400 "invalid query option(s) [update]" for key pairs,
  500 "jschKeyPair is null" for SSH keys). Replacing an existing entry (`--update`, a renewed SSH key) now deletes
  it and creates it again; if the create fails, the error says the old entry was deleted.
- Keystore aliases are matched without regard to case, as tenants store and list them in lower case. A second
  `credentials apply`, `backup restore` or key rotation with a mixed-case alias no longer imports the entry as
  new (which the tenant refused with 400).
- **Embedding `pkg/cpi`:** `Security.GenerateKeyPair` and `Security.GenerateSSHKey` no longer take an `update`
  argument. The mock tenant refuses `update` on those requests and stores aliases in lower case, like a real tenant.

## 0.36.0

The security release from the cpictl gateway's review (cpicli#58 to #65): endpoint routing is checked against a
fuzzed model of the runtime, releases that touch security code need an independent verification, release assets
are signed, and the ProcessDirect test harness is off under an access scope by default. Verified by the cpictl
gateway's verifier on the mock tenant before the tag.

**What to do:**

- **Under an access scope (`--scope-file` or `--scope-*`), ProcessDirect tests through the test harness are now
  refused** ("the test harness (ProcessDirect tests) is off under this scope"). If you rely on them, add
  `--scope-harness`, or test those flows through their HTTPS/SOAP/OData/IDoc senders. Without a scope nothing
  changes.
- **Under a scope, only the test tooling's own flows are exempt** (`CPICTL_Test_Harness`, `_Stub`, `_XSLT`).
  A harness installed under another ID (`--harness <ID>`) is refused; use the default ID. Install or update the
  tooling without a scope (`cpictl test tools install`), and check that `CPICTL_Test_Harness`, `_Stub` and
  `_XSLT` on your tenants are the ones you installed (in `CPICTLTesting`, or the package you chose).
- **Update now if you run cpictl or the gateway with access scopes:** 0.35.x lets a team with `test` call a copy of
  the harness under another ID, and a team with `upload` create the tooling or nested artifacts the guard never
  saw. Under a scope, write bodies must now be one flat JSON object (cpictl's own are).
- **Embedding `pkg/mocktenant`:** import `github.com/cpars-innovation/cpicli/pkg/mocktenant/sshkeys` if your mock
  must accept SSH key uploads; without it they are answered with 501. Drop any build tag you used to keep
  `golang.org/x/crypto/ssh` out.
- **Embedding `pkg/scope` (servers):** share one `EndpointCache` through `Guard.Endpoints` among the guards of one
  tenant and API key, call `Invalidate` after a deploy, log `Refusal.Audit` server-side only, and set
  `Guard.ProcessDirectAddresses` (`pdaddress.Reader`) only if you want the harness on.
- **Verify downloads:** `gh attestation verify <archive> --repo cpars-innovation/cpicli`, and
  `cosign verify-blob` for `SHA256SUMS` with `SHA256SUMS.sigstore.json` (README, Install).

- **Fixes from the verification of the 0.36.0 candidate (#65):**
  - **OData versions are compared strictly.** A URL segment named like another flow's versioned service is now
    refused unless its version provably differs: both are plain integers, as in `;v=1` against `;v=2`. Before, the
    guard read variants like `;v=+2`, `;v=2.0`, `;v='2'`, full-width digits, `;v=` or no version at all as "cannot
    match", so a broader entry point of the caller could decide them. The fuzz test's model makes the same, stricter
    assumption.
  - **`EndpointCache.Invalidate` during a running read.** The read's older list is no longer stored; its callers
    read again (a generation counter).
  - **ProcessDirect addresses are read as XML.** An address inside an XML comment no longer counts. A sender with a
    repeated or ambiguous address property makes the flow's archive unusable for the guard.
  - **Configured ProcessDirect addresses are not used under a scope.** For a `{{parameter}}` address, nothing tells
    which value the running flow uses until it is deployed again, so the test harness no longer relies on it.
    `pdaddress.Reader` and `ops.ProcessDirectAddresses` leave such addresses out; `pdaddress.Fixed` does the
    filtering.
  - **The harness address map follows the content.** When a flow changed after the map was built, the map is read
    again before the flow's address decides.
  - **From the re-check:**
    - **Only the flow's own model is read.** `pdaddress.FromArchive` reads only the single model in
      `src/main/resources/scenarioflows/integrationflow/`. Before, it read every `.iflw` in the archive, so a decoy
      model could claim another team's address. An archive without exactly one model, with repeated entry names, or
      over 256 MiB (64 MiB per model) is refused.
    - **Properties only at their place.** A property counts only at its place in the model
      (`definitions/collaboration/messageFlow/extensionElements/property`, by namespace URI) and with text-only key
      and value.
    - **Encoded parameters prove nothing.** URL parameters that are percent-encoded as written (`;v%3D1`, `;v=%32`,
      `;%76=2`) neither prove a different OData version nor match exactly.
    - **Repeated invalidation is refused.** A lookup whose read is discarded by `Invalidate` three times is refused.
  - **From the second re-check:**
    - **The ProcessDirect test harness is off under a scope by default.** Each review round found another way the
      address reader could differ from SAP's archive loader. Until the reader is checked on a tenant, cpictl
      refuses harness calls under a scope ("the test harness (ProcessDirect tests) is off under this scope"), as
      the cpictl gateway does. `--scope-harness` turns it on. Tests of flows started by HTTPS, SOAP, OData or IDoc
      are unaffected.
    - **A stricter archive reader for `--scope-harness`.** `pdaddress` now refuses:
      - a property with more than one key or value;
      - a second root element or a second collaboration;
      - archive entries that are not plain paths (`./`, `..`, `//`, `\`, a leading `/`);
      - any `.iflw` other than the one model, including other cases and folders named `*.iflw`;
      - an entry whose local header names a different file than the central directory.
  - **From the third re-check:** only the test tooling's own flows (`CPICTL_Test_Harness`, `CPICTL_Test_Stub`,
    `CPICTL_Test_XSLT`) are exempt from the scope. Before, every flow whose ID started with `CPICTL_Test_` was, so
    a copy of the harness under another ID (`--harness CPICTL_Test_Harness_v2`) could be called by any scope with
    `test` and reached any ProcessDirect address, without the harness check; a `CPICTL_Test_*` flow in another
    team's package was readable too. Such flows are now decided by their package, and their endpoints are refused
    (generated script test flows, `CPICTL_Test_Script_*`, excepted). Also in 0.35.8 and 0.35.9.
  - **From the fourth re-check:** a scope may no longer create, change, deploy, configure or delete a flow with
    a tooling ID (or another `CPICTL_Test_*` ID except `CPICTL_Test_Script_*`). On a tenant without the tooling,
    a team with `upload` could create its own `CPICTL_Test_Stub` in its package, and every other team's tests
    would trust it. Installing the tooling (`cpictl test tools install`) now needs a run without a scope.
  - **From the fifth re-check:** under a scope, a write body must be one flat JSON object (or `{"d":{...}}`
    around one). A nested object or array, such as an OData deep insert of artifacts into a new package, is
    refused, and so is a `PUT` whose body `Id` names another package or artifact than the URL. The `{"d":...}`
    wrapper counts only as the sole key, once; keys must not repeat, hold a NUL or be invalid UTF-8.
  - **Package create under a scope works:** cpictl's own `{"d":{...}}` package body was refused, because the guard
    read only top-level keys.
  - **Mock tenant:** a deployment records the addresses the flow listens on. ProcessDirect calls (and the
    harness) follow the deployed content, not later designtime or configuration changes.
  - **Conformance probes:** an OData service without `;v=`, and with an empty `;v=`.
  - **Docs:** `docs/access-scope.md` describes the routing as it is now, and says to share an `EndpointCache` only
    among guards that use the same API key.

- **Runtime conformance suite (#59).** `internal/conformance` probes the behaviour the access scope and the mock
  tenant assume:
  - path case;
  - encoded segments;
  - `;` path parameters;
  - OData version variants;
  - whether a configuration change moves `ModifiedAt`;
  - how long a new deployment takes to be listed.

  It runs against the mock tenant in every `go test`, and against a development tenant with
  `go test -tags e2e -run TestConformance` (docs/e2e.md). That run writes a report which, committed as
  `internal/conformance/testdata/tenant.json`, the mock must then match. Fixes to the mock found by the suite:
  - an endpoint is reached with `;â¦` path parameters it does not have, as on a servlet container;
  - an uploaded flow, like a seeded one, moves `ModifiedAt` on a parameter write.

- **Security process (#60):** `SECURITY.md` says how to report a vulnerability (privately, through GitHub) and
  how fixes are released. The release workflow now refuses a release whose changes since the last tag touch the
  access scope, the HTTP client, sign-in, the MCP server or credential handling, unless it is started with
  `security_verified` after an independent verification. Security fixes get GitHub Security Advisories with
  affected and fixed versions; twelve advisories for the fixes of 0.34.1 to 0.35.8 are prepared for publication.

- **Signed releases (#61).** Every archive and `SHA256SUMS` gets a GitHub build provenance attestation
  (`gh attestation verify <file> --repo cpars-innovation/cpicli`), and `SHA256SUMS` a keyless cosign signature
  (`SHA256SUMS.sigstore.json`, a new release asset). The release notes and the README show how to verify both.

- **`cpictl auth status` shows where the token comes from (#64):** the sign-in of a profile (the token file, and
  whether the refresh token is in the OS keychain, with its entry, or in the file), or `CPICTL_GATEWAY_TOKEN`.
  JSON: `tokenStore`. Never the token itself.
- **`cpictl mcp` keeps payloads per user on shared hosts (#64):** when `--root`, or the content store in it, belongs
  to another user, the store is in the current user's cache directory, one per root.

- **Guard API for servers (#63):**
  - `Refusal.Audit` says what decided where the refusal text stays generic (which other flow owns a URL, two flows
    on one URL, a parameter variant, an unreadable entry point, a failed endpoint read). It is not part of
    `Error()`, and cpictl does not log it.
  - `EndpointCache` / `Guard.Endpoints` lets the guards of one tenant share a single endpoint list (one read per
    30 seconds for all of them), with `Invalidate`.
  - New package `pkg/pdaddress` (standard library only): `Reader(fetch)` builds `Guard.ProcessDirectAddresses`
    without the API client, so the cpictl gateway can decide test-harness calls. `pkg/ops` uses the same parser.

- **Smaller library packages (#62).** `pkg/mocktenant` no longer links `golang.org/x/crypto/ssh`. The mock reads
  uploaded SSH keys only when the program imports `pkg/mocktenant/sshkeys` (`cpictl mock-tenant` does);
  otherwise an SSH key upload is answered with 501. Embedders such as the cpictl gateway can drop their build tag.
  `pkg/scope` and `pkg/httpclnt` list their allowed dependencies in a test (`internal/depcheck`), so a new one
  fails until it is reviewed.

- **Runtime routing is fuzzed (#58).** A new test generates random endpoint lists and URLs, and checks every URL
  the access scope allows against a model of how the runtime might route it. The model covers parameter variants
  and entry points decoded as a whole. It runs 3,000 cases in every `go test`, and CI fuzzes it for a minute on
  every push. Run on the guards of 0.35.5 to 0.35.8, it finds each of their bypasses. On 0.35.9 it found two
  more, in setups CPI does not produce; both are fixed:
  - two entry points whose parameters a runtime might read as the same (`;v= 2` and `;v=02`) no longer let the
    exact one win: the URL is refused;
  - an entry point that can't be read (a `*` after parameters, `%2F`, dot segments) is read as a runtime might
    (decoded as a whole) instead of by its readable prefix, so it refuses what it might cover, and no more.

## 0.35.9

Hardening from the cpictl gateway's verification of 0.35.8 (cpicli#57; no S1 found, nothing here is exploitable
in a setup CPI produces):

- A URL segment that has the name of another flow's entry point but other parameters (`SRV;V=2`, `;v=02`,
  `;v=2;x=1` against `SRV;v=2`) is refused, instead of being decided by a broader entry point of the caller's
  flow. The exact parameters still decide (`;v=1` next to `;v=2`).
- Entry points with dot or empty segments, a query, or no scheme are treated like other unreadable ones:
  ambiguous where they might apply, instead of skipped.
- Host names are matched in any case.
- `docs/access-scope.md`: every endpoint change (not only a new flow) is seen up to 30 seconds late, and each
  guard reads the endpoint list itself.

**What to do:** nothing urgent; update to 0.35.9 with your next release.

## 0.35.8

From the cpictl gateway's verification of 0.35.7 (cpicli#56):

- **OData services that differ only in `;v=` are told apart again (S1).** 0.35.7 dropped path parameters from the
  tenant's entry points as well as from the URL. So `â¦/SRV;v=1` (one team) and `â¦/SRV;v=2` (another) became one
  entry, and the flow listed last owned both. Now an entry point keeps its parameters, and a URL segment matches
  it only with the same ones. Where the entry point has none, the URL's are ignored as before (`billing;x` is
  `billing`). Two flows listing the same URL, and entry points the guard cannot read, make the URLs they cover
  ambiguous: refused.
- A failed read of the endpoint list is not repeated for every message: the guard waits 5 seconds before the next
  try and refuses in between.
- `docs/access-scope.md`: paths are compared case-sensitively, which is unverified against a real runtime.

**What to do:** update to 0.35.8 where an access scope is used (skip 0.35.7).

## 0.35.7

From the cpictl gateway's verification of 0.35.6 (cpicli#55). Both S1 findings get past the endpoint routing of
0.35.3, and both are covered by tests that fail on 0.35.6.

- **Escaped and parameterised URLs are matched as the runtime routes them (S1).** The guard compared the URL as
  written, while the runtime decodes it. So `/http/shared/bill%69ng` passed as below an allowed `/http/shared/*`
  and was delivered to another team's `/http/shared/billing`. The same applied to `/cxf/â¦` and to `;x` path
  parameters. Now each path segment is decoded, and path parameters are dropped, on both the URL and the entry
  points before matching. A segment that decodes to a separator is refused.
- **Only the tenant's current endpoint list decides (S1).** Entry points seen in earlier answers stayed valid for
  the life of the process. A team could record an address of its own flow, move the flow away, and reach another
  team's flow that took over the range. Ownership now comes only from the guard's own `ServiceEndpoints` read,
  which is replaced on every refresh.
- **Smaller fixes:**
  - one endpoint refresh at a time;
  - a panic in a rebuild no longer leaves the guard waiting for ever;
  - an unlocked read in the artifact lookup is fixed;
  - the "cannot be checked" refusal no longer includes the tenant's error text.
- **Documented limits** (`docs/access-scope.md`): inside your own wildcard range, another team's address can be
  told apart from an unused one (existence, not the owner), and a flow deployed in the last 30 seconds may not be
  in the list yet.

**What to do:** update to 0.35.7 where an access scope is used (the cpictl gateway, Studio's backend). The gateway
can drop its stopgap that refuses `%` in runtime paths.

## 0.35.6

From the cpictl gateway's verification of 0.35.5 (cpicli#54):

- **A refused test message no longer tells whose endpoint it hit.** Since 0.35.3, a URL below another team's entry
  point was refused with "test of artifact <their flow> is not granted", while an unknown URL said "not an entry
  point". A caller could probe URLs and learn which addresses exist and the flow IDs behind them. Now an endpoint
  of a flow the scope may not read is refused with the same text as an unknown one, as is a URL that two flows
  cover equally. A flow the scope may read but not test is still named.
- **`pkg/scope` no longer links the API client.** It imported `pkg/cpi` for the OData time parser alone, which
  brought `github.com/go-errors/errors` and more into programs that embed the guard. The parser is in the new leaf
  package `pkg/odatatime`; `cpi.ParseODataTime` stays and calls it. A test keeps `pkg/cpi` out of `pkg/scope`'s
  dependencies.

**What to do:** update to 0.35.6 where an access scope is used (the cpictl gateway, Studio's backend).

## 0.35.5

- **Test messages in gateway mode reach the gateway's runtime proxy.** cpictl sent them to
  `<gateway>/t/<tenant>/http/...`, the gateway's API path. The cpictl gateway serves runtime endpoints at
  `<gateway>/t/<tenant>/rt/<endpoint path>`. With 0.35.3 refusing runtime credentials in gateway mode, test messages
  through a gateway did not work at all; now they go to `/rt/`.

**What to do:** update to 0.35.5 if you send test messages through a gateway (`send`, `send_test_message`,
`run_tests`). The gateway needs its runtime key configured (`sapTenants.<name>.runtime*`).

## 0.35.4

Availability of the access scope's artifact map (cpicli#53, found by the cpictl gateway's verification). The
security issue in #53 (an entry point covering another team's endpoint below it) was fixed in 0.35.3.

- **A failed or cancelled rebuild no longer locks users out.** A failed call stored an empty or partial map for 30
  seconds, and a rebuild ran on the request's context, so one cancelled request failed it for everyone. Now:
  - the rebuild runs detached, with its own 2-minute limit;
  - a failed rebuild keeps the last good map, for at most 5 minutes after it was built, and is retried after
    5 seconds; after that, artifacts are refused until a rebuild succeeds;
  - any failed call fails the whole rebuild (a partial map would drop artifacts).
- **One rebuild at a time.** Concurrent requests wait for the running rebuild instead of each starting their own.
- **Faster rebuilds.** The artifacts of the allowed packages are listed 8 packages at a time instead of one call
  after the other.
- A project `cpictl.yaml` that sets `runtime-oauth-host` while the runtime secret comes from `$HOME/cpictl.yaml`
  or a profile was already refused; a test now covers it.

**What to do:** update to 0.35.4 where an access scope is used (the cpictl gateway, Studio's backend).

## 0.35.3

Fixes from the second independent security review of 0.35.1 (run alongside the first, again on the mock tenant
only). All six findings were reproduced, fixed, and covered by tests that fail on 0.35.2.

- **ProcessDirect tests reach only a running flow (high).** The guard reads a flow's ProcessDirect address from its
  designtime content. A flow that was not deployed, or ran an older version, does not listen on that address, and
  another team's running flow could. The test harness now forwards only while the allowed flow is started, runs
  the active designtime version, and was not changed after its deployment. Anything the tenant leaves open
  (also a missing change time) is refused, with "deploy it first".
- **An entry point no longer opens another team's endpoint below it (high).** A flow's entry point `/http/api/*`
  (or `/http/api`) covered `/http/api/hr` of another team's flow. A URL now goes to the flow with the most specific
  entry point that covers it, among every flow of the tenant: the guard reads `ServiceEndpoints` itself (cached for
  30 seconds). Equally specific entry points of two flows, or a list it cannot read: refused. A `scope.Guard`
  without `Fetch` now refuses test messages (it cannot read the list).
- **A runtime secret no longer follows `CPICTL_RUNTIME_OAUTH_HOST` (medium).** The 0.34.1 check compared only the
  hosts a profile sets. A profile without `runtime-oauth-host` sends its runtime secret to `oauth-host`; setting
  `CPICTL_RUNTIME_OAUTH_HOST` alone sent it to that host. Each secret is now checked against the host it would
  really go to, with its fallbacks.
- **Gateway mode refuses runtime credentials (medium).** With `--gateway`, `--runtime-oauth-clientid` or
  `--runtime-userid` (also from a profile or the environment) sent test messages straight to the runtime, past the
  gateway and the user's scope there. Now a usage error; test messages go through the gateway.
- **Private keys are redacted in logs (low).** The `--debug` redaction now removes PEM private key blocks
  (`-----BEGIN â¦ PRIVATE KEY-----` â¦ `-----END â¦-----`) from logged bodies.
- **Trace messages of a run step are found under a scope (low).** The guard did not accept the compound keys
  (`MessageProcessingLogRunSteps(RunId='â¦',ChildCount=â¦)`) of a run step's trace messages, so `get_message_trace`
  failed under a scope although the message was allowed.

**What to do:**

- Update to 0.35.3 wherever an access scope, `--gateway` or `cpictl mcp` is used.
- Deploy a flow before testing it through ProcessDirect under a scope. A tenant that does not report `ModifiedAt`
  for designtime artifacts cannot test through ProcessDirect under a scope.
- Remove runtime credentials from gateway profiles and environments (`CPICTL_RUNTIME_*`).
- Set `CPICTL_RUNTIME_OAUTH_HOST` only together with the runtime credentials, or put it in the profile.

## 0.35.2

Fixes from an independent security review of 0.35.1 (an agent that had not seen the code, working on the mock
tenant only). All five findings were reproduced, fixed, and covered by tests that fail on 0.35.1.

- **Redirects are no longer followed (high).** Go's HTTP client followed redirects inside one request. A response
  from an allowed flow endpoint could redirect a scoped client to a path the access scope refuses, and get its data.
  A refreshing bearer transport (gateway sign-in, OAuth) also sent its token to the redirect's host. Every client of
  the executer now returns a 3xx answer as it is: the default client, a copy of a caller's own client, and the OAuth
  and token clients.
- **Test case files stay inside `--root` (high).** `run_tests` read `body_file` / `idoc_file` relative to the case
  file without a boundary, so a case with `../../secret` (or a symbolic link) sent a file from outside the root to
  the tenant. Under `cpictl mcp` every file a case references must be inside the root, links resolved: test
  cases, script cases (`input.body_file`, `body_equals_file`) and XSLT cases. The CLI is unchanged.
- **A known artifact's package expires (medium).** The scope guard kept a known artifact's package for the life of
  the process, so access stayed after the artifact moved to another team's package. The map is now trusted for 30
  seconds for known IDs too (`Refresh`), and a known ProcessDirect address for 5 minutes.
- **The content store stays in the root (medium).** It read an entry through a symbolic link without checking
  it. Now:
  - an entry is read only as a regular file whose content matches its SHA-256 reference;
  - a store folder that resolves outside `--root` is refused;
  - without a root, the store is in the user's cache directory, not a shared temp folder.

**What to do:** update to 0.35.2 wherever an access scope or `cpictl mcp` is used (the cpictl gateway, Studio's
backend, MCP servers). A program that passes its own `http.Client` and relied on following redirects gets the 3xx
answer now.

## 0.35.1

- **Security (access scope, #52):** reading a payload (`MessageProcessingLogAttachments(â¦)/$value`,
  `MessageStoreEntries(â¦)/$value`, `TraceMessages(â¦)/$value`) registered the IDs found in the payload as children of
  the reading team's flow. A team that shapes its own payload as `{"Id":"<foreign attachment ID>"}` could then
  download another team's attachment, persisted message or trace payload by that ID. IDs are now recorded only from
  SAP's lists (attachments, message store entries, runs, steps), never from a payload. Found by the cpictl gateway
  team.
- **Payloads are streamed under a scope:** the guard no longer reads a payload's answer (`Checked.ReadsAnswer` is
  false for `$value`), so the gateway streams it instead of buffering it (it refused answers over 64 MiB that it
  had to check).

**What to do:** update to 0.35.1 wherever an access scope is used: the cpictl gateway, `cpictl mcp --scope-file`, and
Studio's backend if it uses `pkg/scope`.

## 0.35.0

From two agent-test handoffs ("next token reductions" and "how results get to the agent"). MCP only: the CLI's
`--json` output and the Go API are unchanged.

**Measured** on the demo mock tenant (tokens â characters / 3.6, the text a model reads):

| Call | 0.34.1 | Now |
|---|---|---|
| Instructions, Claude Code | 2,783 | 742 |
| `message_summary` 7 days | 1,081 | 583 |
| `list_message_logs` top 50 | 3,134 | 1,889 |
| `list_runtime_artifacts` | 373 | 244 |
| `list_artifacts` (Orders) | 262 | 182 |
| a 2.4 MB test response | cut at 1 MiB, the rest lost | first 16 KB, the rest by reference |

- **No more data loss on payloads over 1 MiB.** Payloads are read whole and stored in a content store
  (`<root>/.cpi/cache/content`, kept out of Git, entries removed after 7 days or beyond 500 MB). A result shows the
  first 16 KB (`max_bytes`) with `ref` and `cut`, which says how to get the rest. The new tool
  **`get_content {ref, offset, max_bytes, save_to}`** reads it by offset or writes it whole into a file, also after a
  restart of the server. `get_message_content response_of` now reads the store too. Tested with 2.4 MB and 20 MB
  responses (sha256 of the saved file matches the sent body). With `--redact-payloads` nothing is stored.
- **Results are the data alone.** On success the text is the result; `ok`, `exitCode` and `durationMs` are gone
  (MCP's `isError` says it). Errors are `{errorCategory, error, exitCode}`, plus `result` when there is a partial
  one. `--verbose-results` returns the former envelope.
- **No `structuredContent`** by default: models read the text, and MCP ties `structuredContent` to an output schema,
  which no tool has. It doubled every result on the wire. `--structured-content` sends it again (in the verbose
  envelope).
- **One view step** replaces four JSON round trips. It keeps the order of fields and applies:
  - the lean shape of a tool (`detail: "full"` for every field);
  - payload references;
  - empty values (`null`, `""`, `[]`, `{}`) left out;
  - lists of 5 or more objects as `{"columns": [...], "rows": [[...]]}`.

  `--full-results` turns lean and compact off for every call.
- **`message_summary` lean:** no sampled occurrences and time buckets, and **one error group for a failure a flow
  passes on**. The same error text in a caller and the flow it calls is one group, reported where it failed (step
  and message of the callee) with `flows: [caller, callee]`. In the demo, Billing_In (RETRY at `EndEvent_1`) and
  Billing_Post (FAILED at `ServiceTask_0`) are one group now.
- **Short instructions for Claude Code:** the general part and an index of the toolsets; it reads a task's part with
  `help {"topic": "instructions", "toolsets": [...]}`. 742 instead of 2,783 tokens on every turn.
- **Shorter parameter descriptions** in `tools/list` for the largest schemas (`send_test_message`,
  `set_stub_response`, `list_message_logs`, `get_trace_tree`), and none for a parameter whose description only
  repeats its name. `help {"topic": "<tool>"}` returns the full schema.
- **Token budgets in CI:** `TestTokenBudgets` runs golden calls against the demo tenant and fails when one grows
  more than 10% over its budget (`internal/cmd/testdata/token-budgets.json`).
- **Fix:** `--toolset` no longer fails with "tool pattern get_content matches no tool".

**What to do:**
- **Code that reads `cpictl mcp` results** (Studio, gateway, scripts):
  - read the result from the text content, not `structuredContent`; or pass `--structured-content
    --verbose-results` for the former reply;
  - for the former shapes (no columns, empty values kept, no lean), also pass `--full-results`, or `detail:
    "full"` per call on the lean tools;
  - a payload above the inline limit has `ref` instead of the whole text: read it with `get_content`.
- **Agents and skills:** use `get_content {ref}` (with `save_to` for a file you search) when a result says `cut`.
  Read a task's instructions with `help {"topic": "instructions", "toolsets": [...]}` when the server sent only the
  index.
- **Repositories:** `.cpi/cache/` holds payloads and has its own `.gitignore`; nothing to commit.
- **Contributors:** a change that makes a golden call bigger fails `TestTokenBudgets`. Make it smaller, or update the
  budgets with `go test ./internal/cmd -run TestTokenBudgets -update` and say why in the release notes.

## 0.34.1

Fixes from the agent test of 0.34.0 (feedback by a Claude Code agent on the mock tenant).

- **Security: a tenant from the environment no longer borrows the active profile's credentials.** With
  `CPICTL_TMN_HOST` (or `--tmn-host`, `--gateway`) set and no `--profile`, cpictl loaded the active profile
  anyway and kept its OAuth host and client: a test against the mock tenant sent a token request towards the
  real tenant's host. Now:
  - a tenant from the environment or a flag skips the active profile (`--profile` or `CPICTL_PROFILE` still
    load one);
  - an explicit profile (or `$HOME/cpictl.yaml`, `--config`) with a different host from the environment or a
    flag is refused before any request, when the file's secrets would be used: give the credentials too, or use
    another profile.
- **`send_test_message` keeps the whole response** of its last 20 messages. `get_message_content` takes
  `response_of: <messageGuid>` (with `save_to` or `max_bytes`) and returns it without sending the message again.
  Before, the only way to the whole payload was a second send.
- **A cut payload says so first:** `cut` ("16384 of 34785 bytes shown; ...") comes before the text and names how
  to get the rest.
- **Lean results:**
  - message log rows have `packageId` again, and a shorter `detail` note;
  - `get_trace_tree` writes the error text once (`firstFailure`) and puts each hop's link kind on its node
    instead of a separate `hops` list (â30%);
  - `get_message_log` with steps refers to the failed step instead of repeating it, and the step errors to the
    message's `errorText` (â24%);
  - `detail: "full"` returns the former shape for all of them.
- **`help`:** a tool's input schema only when the client does not list the tool yet; the index shows the first
  sentence of each skill's description; the tool count includes `help`.
- **`enable_toolset`** also takes `toolset` (one name) and returns only the added tool names.
- **`retry_jms_messages`** adds a `note`: the tenant's "n message(s) processed" means handed back to the consumer
  flow, not delivered.
- **copy_iflow's summary** keeps the warning that the same directory or queue makes both flows poll it.
- **Mock tenant:** runtime artifacts have the type of their designtime artifact (`VALUE_MAPPING`, ...), not always
  `INTEGRATION_FLOW`.
- **Docs:** the tool listing of `--dynamic-toolsets` and on-demand mode is not an access limit; `--mode`,
  `--tools`, `--read-only` and access scopes are.

**What to do:**
- **Scripts and CI jobs** that set `CPICTL_TMN_HOST` with only part of the credentials and relied on the
  active profile for the rest: set all credentials in the environment, or pass `--profile`.
- **Agents:** for a cut test response use `get_message_content {"response_of": ...}` instead of sending again.
- **Code that reads `get_trace_tree` `hops` or `get_message_log` `failedStep` from MCP:** pass `detail: "full"`.

## 0.34.0

**Fewer tokens for agents (MCP).** Measured against the mock tenant (`--mode full`, â3.6 bytes per token):

| What | Before | After |
|---|---|---|
| `help` without topic | â17,000 tok | â2,300 tok |
| `list_message_logs`, 50 rows | â5,200 tok | â2,600 tok |
| Tool list + instructions per turn, default (clients other than Claude Code) | â28,400 tok | â3,400 tok |
| Tool list + instructions per turn, every tool (`--all-tools`, Claude Code) | â28,400 tok | â26,000 tok |
| Start with `--dynamic-toolsets` | â3,700 tok | â1,200 tok |
| A 40 KB payload | â11,000 tok | â4,500 tok inline, or â60 tok with `save_to` |

- **`help` is an index:** without a topic it returns the tools per toolset, the workflows, the skills and the
  topics. The former full overview is split into topics: `server`, `tools`, `toolsets`, `workflows`, `skills`,
  `agents`, `cli`.
- **Short tool descriptions:** `tools/list` sends a summary for the 26 tools with the longest descriptions.
  `help {"topic": "<tool>"}` returns the full description.
- **Lean message lists:** `list_message_logs` and `find_messages_by_header` leave out package, predecessor,
  start time, log level, web link and an artifact name equal to the ID. The result says so (`detail`), and
  `detail: "full"` returns every field. The loop ledger still sees the full rows.
- **Payloads:**
  - message payloads are returned inline up to 16 KB by default (was 64 KB); a cut result says `truncated` with
    the full `size`, and `max_bytes` raises the limit;
  - `save_to` writes the payload to a file under the root and returns path, size and SHA-256 instead. It is
    refused with `--redact-payloads`.
- **Dynamic toolsets:** the instructions start with the general part and the toolsets enabled at the start.
  `enable_toolset` returns the instructions of the toolsets it enables.
- **Tools on demand by default:** `cpictl mcp` lists 11 core tools (help, doctor, the toolset tools, packages,
  artifacts, runtime status, message summary and logs, one log, trace tree): â3,400 tokens per turn instead of
  â26,000. The agent enables the other toolsets with `enable_toolset`, which lists their tools
  (`tools/list_changed`) and returns their instructions. Tools that change the tenant come only that way, together
  with the build and test instructions.
  - **Claude Code** gets every tool, as before: it loads tool schemas on demand itself, and a short list only added
    a round trip (5 turns instead of 3 to send a test message on the mock tenant).
  - **`--all-tools`** (`CPICTL_ALL_TOOLS`) lists every tool from the start, for clients that do not reload the tool
    list. `--toolset`, `--tools` and `--dynamic-toolsets` keep working as before.

- **Fix:** two tool calls at the same time that create the same parent folder (e.g. two `copy_iflow` into
  `content/Sales/...`) could fail with "cannot be resolved: no such file or directory".

**What to do:**
- **Agents and skills:** call `help` for the index and `help {"topic": "<tool>"}` before the first use of an
  unfamiliar tool. Use `save_to` for payloads you only search or compare. Use `detail: "full"` only when you need
  a field the lean rows leave out.
- **MCP client configurations:** nothing to change for Claude Code. For other clients the default is now core
  tools plus `enable_toolset`. If an agent reports that `enable_toolset` added tools it cannot call, add
  `--all-tools` to the server arguments.
- **Studio and the gateway:** if you start `cpictl mcp` for your own agent loop and read `tools/list` once, pass
  `--all-tools` (or `--toolset` for the task), or handle `notifications/tools/list_changed`. With the Anthropic API,
  `--all-tools` plus deferred tool loading on your side is the cheapest.
- **Code that reads `help` without topic** (Studio, gateway): read the topics (`server`, `tools`, `toolsets`,
  `workflows`, `skills`, `cli`). The index has a different shape.
- **Code that reads `list_message_logs` rows from MCP:** pass `detail: "full"` for the former rows. The Go API
  and the CLI are unchanged.

## 0.33.1

- **Names:** *cpicli* is the project, the repository and the Go module (`github.com/cpars-innovation/cpicli`);
  the command is `cpictl`. Both stay as they are; renaming the module would break every Go importer (cpictl
  gateway, CPI Studio). The README now says so in its first lines.
- **Docs:** the README shows the commands added since 0.29:
  - `profile add` / `show` / `remove` and the OS keychain;
  - `auth login` / `logout` / `status` for gateway mode;
  - `backup restore`, `changed-since` and `runtimes`;
  - the vault sync with `credentials apply`, and the `pgp`, `access-policies` and `audit-log` commands.

  `docs/compare.md` has a `changed-since` section. `docs/go-api.md` covers designtime changes, security material
  and backup/restore.

## 0.33.0

- **`cpictl profile add`**: creates a profile from the BTP service keys (`--service-key`, plan `api`;
  `--runtime-key`, plan `integration-flow`), or asks for the values (secret without echo), or for a cpictl gateway
  (`--gateway`, `--login-*`).
  - **Checked before anything is stored:** a token from each key and the package list.
  - **Client secrets in the OS keychain:** macOS Keychain, Windows Credential Manager or Linux Secret Service.
    The profile file lists them under `keychain-secrets` and holds none.
  - **File fallback:** without a keychain, or with `CPICTL_TOKEN_STORE=file`, the secrets go into the 0600 file
    as before.
  - **Tested on a real tenant:** created from service keys, with the API and the runtime key, then a test message
    sent through it.
- **`cpictl profile show`** (secrets only as where they are kept) and **`cpictl profile remove --confirm`** (file,
  keychain secrets, gateway sign-in).
- **Existing profiles keep working unchanged.** To move a profile's secrets into the keychain:
  `cpictl profile add <name> --service-key â¦ --force`.
- **Dependency:** `golang.org/x/term` (hidden input) is now a direct dependency; it was already in the build
  through `golang.org/x/crypto`.

**What to do with this release:** nothing is required. To set up a new tenant, use `cpictl profile add`.
**CPI Studio and the gateway** are not affected.

## 0.32.1

- **Fixed (#50):** `auth logout` with `CPICTL_TOKEN_STORE=file` left the refresh token in the OS keychain, when an
  earlier login had put it there. The logout now removes it whatever the store setting.
- **Access scope: test tooling lookups are bounded (#51).** A list of many other teams' test runs cost two
  sequential SAP calls per row on every request (about 400 for `$top=200`). Now each message's correlation ID and
  each correlation group are looked up once, 8 at a time, cached ("no flow of the scope" for 10 seconds), at most
  100 of each per answer (rows beyond are hidden in that answer, fail closed).
- **Access scope: a test message may not set its correlation ID.** `SAP_MplCorrelationId` /
  `SAP_MessageProcessingLogID` on a request to a flow are refused under a scope (the cpictl gateway drops them as
  of cpictl-gateway#18): with a chosen correlation ID, a message would join another team's test run (#48). cpictl
  never sends them. The remaining limit, a team setting one inside its own flow, is in `docs/access-scope.md`.
  **For Studio:** if Studio's backend sends test messages through `pkg/scope`, don't forward a user's
  `SAP_MplCorrelationId`.
## 0.32.0

- **Security material from a vault: one command for every type** ([vault.md](docs/vault.md)).
  `cpictl credentials apply` now also imports **key pairs** (PKCS#12 / PFX), **SSH keys** (OpenSSH or PEM) and
  **PGP secret keys**, next to user credentials, OAuth2 client credentials and secure parameters. A pipeline
  reads the vault, exports the values, and runs the command; cpictl itself talks to no vault, so any vault works.
  - Values may be base64 (vault-friendly, maskable in CI logs) or files. A PFX without a password (as Azure Key
    Vault exports a certificate) works without `password`.
  - Key pairs, SSH keys and PGP keys the tenant already has are left alone (same certificate fingerprint,
    same public key, same key ID), so a nightly sync does not rewrite the keystore; a renewed key pair or a new
    SSH key replaces the old one. Credentials are written each time.
  - Never logged, not even with `--debug`, never in results. All secrets are resolved before anything is
    written; `--dry-run` talks to no tenant. All of it was run against a real Cloud Foundry tenant, including
    repeat runs, a renewed key pair and a scan of the `--debug` output for every secret.
  - `docs/vault.md`: what can and cannot come from a vault, the pipeline rules, and examples for Azure Key Vault
    (GitHub Actions, Azure DevOps), AWS Secrets Manager, HashiCorp Vault (GitLab) and Google Secret Manager.
  - `backup create` lists key pairs and PGP secret keys in `credentials.yml` too
    (`CPI_SECRET_KEYPAIR_<ALIAS>` + `_PASSWORD`, `CPI_SECRET_PGP_<KEYID>` + `_PASSPHRASE`), and `backup restore`
    imports them when the variables are set; otherwise a manual step names the variables.
- **Fixed: `keystore generate-ssh-key --ssh-file`** sent the key as text; the tenant reads it only as base64
  ("cannot load key"). Importing an SSH key works now.
- **Fixed: secure parameters are not Neo-only.** They work on Cloud Foundry too; the docs and help said
  otherwise.
- **Go:** `ops.KeyPairSpec`, `ops.SSHKeySpec`, `ops.PGPSecretKeySpec` in `ops.CredentialsFile`;
  `cpi.Security.ImportKeyPair`, `PreviewKeyPair`, `AddPgpSecretKeys`; `cpi.KeystoreEntry.FingerprintSha256`.

**What to do with this release:**
- **Pipelines / platform team:**
  - Put the vault sync from `docs/vault.md` into the pipeline of each tier.
  - Run `credentials apply --dry-run` nightly after `backup create`, so a secret that exists only in SAP shows
    up early.
  - Keep key pairs you import (instead of generating them on the tenant) in the vault, so a restore can bring
    them back.
- **CPI Studio:**
  - Nothing breaks: pin v0.32.0.
  - When Studio creates credentials or keys, call `ops.ApplyCredentials` with
    `ops.SecretSource{Stdin: strings.NewReader(value)}` per value. Do not log, store or echo the value, and never
    let an agent see it.
  - Agents add entries to `credentials.yml` (`{env: CPI_SECRET_...}`) and ask a person to put the value into the
    vault.
- **cpictl gateway:**
  - Nothing to change.
  - The vault sync is a pipeline job with the tier's SAP key, not a gateway call; users of the gateway need no
    `credentials:write` / `keystore:write` for it.
- **Agents (MCP, skills):** the server instructions and the cpi-build skill now say how to request security
  material: add the entry to `credentials.yml` and ask the user to put the value into the vault. Values never
  pass through MCP.

## 0.31.0

- **MCP offers only the tools an access scope can allow** (#40): with `--scope-file` or in gateway mode (your scope
  from the gateway's `/whoami`, read at start), a tool whose action the scope grants on no package (no `deploy`
  anywhere: no `deploy`) or a tenant area it does not grant is not offered; `help` names the reason. Tools the
  scope allows on some packages stay, and each call is still decided per package.
- **Gateway sign-in: the refresh token is in the OS keychain** (#42): macOS Keychain, Windows Credential Manager,
  Linux Secret Service. The access token (about an hour) stays in the `0600` file. Without a keychain (CI,
  headless Linux) the file holds it all, as before; `CPICTL_TOKEN_STORE=file` forces that. A token stored by
  0.30 moves to the keychain on first use; `auth logout` clears both. New dependency: `github.com/zalando/go-keyring`.
- **`cpictl changed-since`** / MCP `changed_since` / Go `ops.DesigntimeChangedSince` (#29): has designtime content
  changed since a time, and what (newest first, with who changed it)? SAP has no single call for it, so the
  artifacts of all packages are listed in parallel (3 s for a small real tenant). The result's `fingerprint`, passed
  back with `--fingerprint`, also shows deletions, which no change time can.
- **Access scope: test tooling messages decided by the flow they tested** (#48). With `test` on any package, the
  messages of the shared test harness and receiver stub (and their attachments and recordings) were readable, also
  those of other teams' tests. Now a tooling message is readable only when the flow it tested is in the scope with
  `test`, found through the correlation ID the harness, the flow and the stub share (verified on a tenant).
  The messages of XSLT and script test runs, which test no flow, are refused under a scope (the runs themselves
  work). **Who is affected:** only scopes with
  `test` (also through a cpictl gateway); a test run sees its own messages as before.
- **Access scope: stub rules and stylesheets under test belong to their owner** (#48). The test tooling's
  Partner Directory partners (`CPICTL_Stub`, `CPICTL_Test`) are shared by teams. Under a scope, a parameter there
  is readable and writable only when its ID starts with a flow the scope grants `test` on, or a partner it may
  read, and a dot: name stub rules `<flowId>.<name>` (`Orders_Route.erp`). Stylesheets under test are already
  named `<partner>.<parameter>`. Others are hidden and refused, with a message that says how to name them.
  **Who is affected:** scopes with `test` whose stub rules are not named that way. Without a scope nothing
  changes; the docs and the cpi-test skill now use the naming everywhere.
- **`secret-scan` / `secretscan.Text` finds HTTP authorization values in text** (#47): `Authorization: Bearer â¦`,
  `"authorization": "Bearer â¦"`, `authorization=Basic â¦` and `<Authorization>â¦</Authorization>`, in binary Partner
  Directory parameters and files. Basic only when it decodes to `user:password`; same fingerprint as
  `secretscan.Value` for the same value.

## 0.30.1

- **`cpictl auth status`** shows which SAP key the gateway uses for you per tenant (`credential`,
  when the gateway sends it): SAP's own audit names that key, not you.

## 0.30.0

- **`cpictl auth` for gateway mode** ([configuration.md](docs/configuration.md#gateway-mode)):
  - `cpictl auth login`: sign in to the cpictl gateway with Entra ID in the browser (or
    `--device-code` on a headless host). The token is kept per profile and refreshed silently, so a
    long-running `cpictl mcp` keeps working past the first token's hour.
  - `cpictl auth logout`: clears the stored token of the profile.
  - `cpictl auth status` (short: `cpictl whoami`): who the gateway takes you for, roles, token
    expiry, and your scope per SAP tenant (#43).
  - `CPICTL_GATEWAY_TOKEN` still works without signing in. A project `cpictl.yaml` may not set
    `login`. Profiles that talk to SAP directly are not affected.
  - Sign-in fits the Entra registration (#46): the redirect URI is `http://localhost:<port>`, which
    matches a registered `http://localhost` (before, `127.0.0.1/callback` would have been refused with
    AADSTS50011). An expired or revoked sign-in says "run cpictl auth login" instead of Entra's
    `invalid_grant`. Token requests use cpictl's HTTP client with its timeout, so a hung token
    endpoint cannot hang `cpictl mcp`. The Entra app registration is documented.
- **Gateway refusals are reported as such** (#40): a request the cpictl gateway refuses reads
  "refused by the cpictl gateway: â¦" (it no longer says "the tenant says") and exits with code 9
  (scope), not 3 (authentication). `tenant-settings` / MCP `get_tenant_settings` fail when no part
  could be read instead of answering ok with three warnings. **Go:** `ops.GetTenantSettings` now
  returns `(*TenantSettingsResult, error)`; `httpclnt.IsGatewayRefusal(err)` tells a gateway
  refusal from a tenant error.
- **Docs:** secrets from a vault in the pipeline (Azure Key Vault, AWS Secrets Manager), masking,
  and a nightly coverage check with `credentials apply --dry-run`
  ([backup.md](docs/backup.md#secrets-from-a-vault-pipeline)).

- **`cpictl backup restore`** ([backup.md](docs/backup.md#restore)): puts a backup back into a
  tenant, the same one or a new one.
  - **Restored:** packages, artifacts (as backed up), externalised parameters, the Partner
    Directory, credentials whose secret is set in its environment variable, certificates, access
    policies, number ranges (never lowered), and the deployments that were running.
  - **Manual steps,** listed as a checklist: secrets not given, key pairs and SSH keys, standard
    packages from Discover, integration cells.
  - **Dry run:** `--dry-run` writes nothing; `--plan-file` saves the plan, or the report of a real
    restore, as Markdown (JSON for a `.json` name).
  - **Safe and repeatable:** writing needs `--confirm`; a damaged archive is refused; nothing is
    deleted; a second run changes nothing. `--only` and `--packages` restore part of a backup.
  - Tested on a real tenant: a deleted flow, a changed Partner Directory value and a deleted number
    range came back, and the flow was deployed again.

## 0.29.0

**Who is affected:** only users of an access scope (`--scope-file`, `--scope-*`, MCP servers started
with a scope). Without a scope nothing changes. With one: downloading message contents and sending
test messages now need the action on that flow's package (a runtime flow whose designtime artifact
no longer exists is refused for them), and requests below a message or runtime artifact other than
the lists cpictl reads are refused. cpictl's own commands and MCP tools work as before.

- **Access scope: `grants` and `deny`** ([access-scope.md](docs/access-scope.md#grants-and-deny)). A scope can give
  different actions on different packages (deploy on `SD_*`, only read on `FI_Shared`) and deny packages or artifacts
  whatever is granted. Message contents and test messages are now decided on the message's flow, not only on whether
  the action is granted at all. This is the form the cpictl gateway builds per user from its policy.
- **Access scope: requests a server could read differently from the guard are refused**, also inside a `$batch`:
  dot segments (also encoded, or as `..;`), encoded slashes, backslashes and `%`, empty path segments, `;` in API
  paths, repeated query parameters (also differing in case), method override headers (`X-HTTP-Method`), compressed
  request bodies, JSON bodies that repeat a key, designtime types other than the four cpictl uses, and artifact
  versions that are not plain IDs. cpictl itself never sends these; under a scope they could address another
  package than the one checked.
- **Fixed: under a scope, message contents were reachable through a message's own path** (for example
  `MessageProcessingLogs('â¦')/Attachments('â¦')/$value`), checked only as `read`. Below a message and a runtime
  artifact only the lists cpictl reads are allowed now, and every path naming `$value` or `TraceMessages` needs
  `download`.
- `pkg/scope`: `Guard.Check` decides a request like `Before` and reports what it touches (`Access`) and whether the
  answer must pass through `After` (`ReadsAnswer`), for proxies that audit requests and stream content.
- **Gateway mode** ([configuration.md](docs/configuration.md#gateway-mode)): `gateway: https://gw.example.com/t/dev`
  in a profile (or `--gateway`) sends every API call to a cpictl gateway with the user's token from
  `CPICTL_GATEWAY_TOKEN` instead of to the tenant with a service key; the gateway decides per user which packages
  are visible. SAP credentials in the same configuration are refused, and so is `gateway` in a project
  `cpictl.yaml`. `cpictl login` and test messages through the gateway follow.
- `pkg/httpclnt`: `Options.BearerToken` and `Options.BasePath`; `pkg/cpi`: `ServiceDetails.Gateway`,
  `ParseGateway`.

## 0.28.0

- **Security material audit.** Passwords, tokens and keys belong in the secure store and the
  keystore; new checks find them elsewhere ([lint.md](docs/lint.md#security-material)):
  - New lint rules (group `security`) follow values read from the SecureStoreService
    (credentials, secure parameters, OAuth2 tokens), the KeystoreService and token endpoint
    responses through scripts and content modifiers:
    - `secret-target-name` (error): stored only in the headers and properties named in
      `.cpi/lint.yaml` `security` (default headers `Authorization`, `Proxy-Authorization`,
      `X-API-Key`, `APIKey`; properties `secret*`).
    - `secret-logged` (error): never in the message processing log, a logger, `println` or an
      exception text.
    - `secret-header-sent` (error): a secret header is not passed on by a JMS, ProcessDirect,
      AMQP or Kafka receiver or by a wildcard in a receiver's request headers.
    - `secret-header-inbound` (warning): Allowed Header(s) of the flow do not accept a secret
      header from senders.
    - `secret-in-body` (warning): security material in the message body.
    - `undeclared-auth-header` (warning): a header that reads like an authentication header
      (`X-Partner-Token`, `Ocp-Apim-Subscription-Key`) is not declared yet.
  - Projects declare their own authentication headers and secret properties in `.cpi/lint.yaml`
    `security`; the names add to the defaults.
  - The skills follow it: cpi-discover finds the project's authentication headers and writes
    them into `.cpi/lint.yaml` and conventions.md, cpi-build keeps credentials in them only,
    the review checklist and the cpi-reviewer agent treat `secret-*` findings as blockers.
  - `hardcoded-secret` also checks configure files (`repository.configure`) and recognises
    private keys, JSON web tokens, provider access keys and `Basic`/`Bearer` values whatever the
    parameter's name.
  - New command `cpictl secret-scan` and MCP tool `scan_secrets`: the tenant's Partner Directory
    (string and binary parameters, files inside ZIPs) and the configuration parameters of every
    integration flow; `--pd-dir` scans a pd snapshot folder. Findings carry the kind, the reason
    and a fingerprint, never the value. Exits with code 5 when it finds something.
- **Fixed: `pd deploy --full-sync --dry-run` did not say what it would delete.** It now lists the
  parameters (`deleted` in the result) and deletes nothing, as before.

## 0.27.0

- **Removed: the seven MCP tool names deprecated in 0.25.0** (announced in 0.26.0):
  `get_message_steps`, `get_message_attachment`, `get_message_store_entry`, `get_trace_message`,
  `get_runtime_status`, `upload_artifact`, `get_variable`.
  - A call to an old name fails with `errorCategory: usage` naming the replacement (table under
    0.25.0).
  - A `--tools` / `--disable-tools` filter that names one of them is refused at start, naming the
    replacement.
  - The CLI's old command names (`pd-deploy`, `log-level`, ...) stay.
- **Fixed: MCP tool descriptions still pointed agents at the deprecated names** ("next:
  get_message_steps", "before upload_artifact"); they name the replacements now.
  `upload_artifacts` carries the full description of the former `upload_artifact` (draft skip,
  directory layout, next steps).

## 0.26.0

- **Announcement: the seven MCP tool names deprecated in 0.25.0 are removed in 0.27.0**
  (`get_message_steps`, `get_message_attachment`, `get_message_store_entry`, `get_trace_message`,
  `get_runtime_status`, `upload_artifact`, `get_variable`).
  - Switch to the replacements listed under 0.25.0 before upgrading to 0.27.0.
  - In 0.27.0 a call to an old name fails with `errorCategory: usage` naming the replacement.
  - The old CLI names (`pd-deploy`, `log-level`, ...) stay.
- **CI runs the test suite on Windows too;** a failure there fails the run.

- **Fixed (macOS and Windows): MCP tools refused new files below the server root** ("outside the
  server root") when the root's path goes through a symbolic link (macOS `/var` -> `/private/var`)
  or an 8.3 short name (Windows). Examples: `discover_tenant`'s `.cpi/`, a new `download_artifact`
  directory. Error texts with Windows paths are made root-relative too.
- **Hardened:** a dangling symbolic link below the MCP server root is refused (writing through it
  would create its target, which may be outside the root).
- **Fixed:** with a zero status interval, deploy and undeploy could reuse the previous runtime
  list on a coarse clock (Windows) and time out early. They now read it fresh every time.
- **Windows:** the repository checks out with LF line endings (`.gitattributes` `eol=lf`), so
  golden files, front matter and schemas compare the same on every OS.

## 0.25.0

- **CLI: grouped names for four commands (from the review in #37).**

  | Now | Before (still works) |
  |---|---|
  | `pd snapshot` | `pd-snapshot` |
  | `pd deploy` | `pd-deploy` |
  | `logs level` | `log-level` |
  | `logs files` | `log-files` |

  - The old names keep working exactly as before and are no longer listed. Nothing is printed
    for them, so stderr stays JSON lines with `--output json`.
  - Flags, config keys (`pd-deploy.*` in `cpictl.yaml`), environment variables and output are
    unchanged. The envelope's `command` is the name you used.
  - No pipeline needs to change. The docs use the new names.

- **Smaller MCP tool list (from the review in #37).**
  - **Seven tools are now covered by others** of the same kind (read or tenant change) and no
    longer listed. They still work when called, and the result's `notice` names the
    replacement:

    | Deprecated | Use instead |
    |---|---|
    | `get_message_steps` | `get_message_log` with `include_steps` (error and failing step in one call) |
    | `get_message_attachment`, `get_message_store_entry` | `get_message_content` with `attachment_id` or `store_entry_id` |
    | `get_trace_message` | `get_message_trace` with `trace_id` |
    | `get_runtime_status` | `list_runtime_artifacts` with `artifact_ids` |
    | `upload_artifact` | `upload_artifacts` (one or several) |
    | `get_variable` | `list_variables` with `name` |
  - **Payload redaction** (`--redact-payloads`) covers the replacements.
  - **With `--toolset`, the instructions are only those of the toolsets** (about half the size).
  - **The example configurations for Codex, Cursor, OpenCode and Gemini CLI use `--toolset`**:
    `build,test` for development, `inspect,monitor` read-only. That's about 12â17k tokens instead
    of about 28k on every prompt. Claude Code loads tool definitions on demand itself.
  - Skills, the reviewer agent and the docs use the new forms.
- **Windows:**
  - In the MCP server, a rooted path without a drive (`\x`) and a drive-relative one (`D:x`) are
    refused instead of being mapped below the root.
  - The test suite is portable (home directory, symbolic links, file modes). CI runs it on
    Windows too, as a report for now.

## 0.24.0

- **Script cases on the tenant: `cpictl test scripts cases --online` (#13).** The same case files
  as the local run, on the tenant's runtime ([docs/testing.md](docs/testing.md#script-cases-on-the-tenant)).
  - Per script and function a test flow is generated in the test tooling package, deployed,
    called once per case and deleted (`--keep` keeps it).
  - Groovy v1 and v2 and JavaScript, verified on a real tenant. Cases that need local-only values
    (`call.args`, `pd`, `secure`, ...) are skipped with the reason.
  - Refused on production tiers. MCP: `run_script_cases_online`. Go: `scripttest.RunCasesOnline`,
    `testtools.ScriptFlow`.
- **Corrected:** our docs said a version 2 script's `getHeader(name, Class)` fails on the runtime. It
  doesn't: today's runtime accepts it (verified on a tenant). It is still not part of the v2 API,
  and the stand-ins still refuse it.

- **JSON schemas of all results (#32):** `schemas/` has a JSON Schema (2020-12) for the
  `--output json` envelope and for the `result` of every command, generated from the Go types the
  commands return. `schemas/index.json` lists them, and releases attach
  `cpictl_<version>_schemas.tar.gz`.
  - Tests check real outputs against the schemas.
  - A breaking change to a result (a removed field, a changed type, a field no longer always
    present) needs a new `schemaVersion`.

- **Skills list their inputs in the front matter (`inputs:`, #35)** in the format CPI Studio uses to
  ask for them in one form ([docs/plugin.md](docs/plugin.md#skill-inputs)). Each skill's text
  names the same inputs, and the agent asks only for the missing ones.

- **Error groups of `logs summary` / `message_summary` show when they happened (#27):**
  - `occurrences` lists the time and message GUID per failure, and `buckets` counts them per time
    bucket (`--buckets`, default 24).
  - `step` names the failing model step from the tenant's error information.
  - The step is part of the fingerprint now, so the same text at two steps makes two groups.
    Fingerprints of errors with a known step change.

## 0.23.0

- **Partner Directory binaries can be inspected: `pd get --inspect` (#30).**
  - Shows the type the bytes really are, with a mismatch flag when it is not the declared type.
  - Decompresses gz and zlib, and lists zip entries (`--zip-entry` reads and inspects one).
  - Parses certificates: subject, issuer, validity and days left, key, SANs and fingerprints.
  - Bounded against zip bombs, standard library only.
  - Go: `ops.InspectPDBinary` and `ops.GetPDParametersWith`. MCP: `get_pd_parameters` with
    `inspect` and `zip_entry`.
- **Lint findings carry the line of their element** (`line`, 1-based, in `file`; #31).
- **Component catalogue as a Go API (#28):**
  - `ops.ImportComponents(old, data, tenant)` is what `components import` does: it keeps the
    learned entries and their date.
  - `Catalog.Find(uri)` returns the entry for a `cmdVariantUri` with cpictl's variant matching.
- **Mock tenant: Partner Directory parameters carry `CreatedBy`, `CreatedTime`, `LastModifiedBy`
  and `LastModifiedTime` like the real tenant,** and `$select` returns only the selected fields
  (#34).
- **`cpi-discover` skill:** the naming table of `.cpi/conventions.md` starts with the anchored
  regex of each rule, and the skill writes the flow ID rule into `.cpi/lint.yaml` (#36).

### Fixed

- **Custom CAs added to `http.DefaultTransport` after start are used (#25).** cpictl cloned the
  default transport once, when the package was loaded; now it clones it per client. To set your own
  CAs or proxy explicitly, pass `httpclnt.Options.HTTPClient`.

## 0.22.0

- **Backups for disaster recovery: `cpictl backup create | verify | diff` ([docs/backup.md](docs/backup.md)).**
  One archive per run holds:
  - every package and artifact (zip), the externalised parameters and the Partner Directory;
  - what is deployed (`--cells` for integration cells), number ranges and access policies;
  - credentials as metadata, with `credentials.yml` naming one environment variable per secret
    (secrets are not readable from the tenant);
  - keystore metadata and certificates (key pairs are marked "regenerate");
  - the names of variables, data stores and JMS queues.

  `manifest.json` has a checksum per file, `index.json` the data for quick comparisons.
  - `--schedule-folders` writes into `daily/`, `weekly/` and `monthly/` for storage lifecycle rules.
  - `backup verify` checks checksums and artifact zips. `backup diff` compares two backups, or a
    backup with the tenant (metadata only).
  - Exit code 7 when something could not be read.
  - docs/backup.md has GitHub Actions to S3 and Azure DevOps to Blob Storage examples, lifecycle
    rules and immutability.

- **Deployments are watched from one runtime list, with one timeout ([docs/deployments.md](docs/deployments.md)).**
  deploy, configure, orchestrator and `deploy --pending` read the runtime list once per interval for
  all deployments in progress (before: one request per artifact and check).
  - configure, orchestrator and `deploy --pending` no longer go package by package. Script collections
    and mappings are deployed first, then all flows. Up to `parallelDeployments` are triggered at a
    time, and all are watched together.
  - **New: `--deploy-timeout` / `deploy.timeout` / `configure.deployTimeout` / `orchestrator.deployTimeout`
    / `CPICTL_DEPLOY_TIMEOUT`** (default 10m): how long to wait for all deployments of the run together.
    `--max-check-limit` / `maxCheckLimit` and `--deploy-retries` / `deployRetries` are deprecated. When set
    without a timeout, the timeout is checks Ã interval (the same total as before).
  - Logs show state changes and a closing summary (`finished in 2m13s: 40 deployed, 1 failed`)
    instead of every check.
  - `undeploy` and `delete` read the status from the list too.
- **`cpictl runtimes watch`**: every deployment, status change and undeployment on the tenant as JSON
  lines, from one request per interval, from any source (Web UI included). Errors carry the tenant's
  text, and `--cells` also covers integration cells. With `--webhook` each event is POSTed (signed with
  `CPICTL_WEBHOOK_SECRET`). Go: `ops.WatchRuntime`, `ops.DiffRuntime`.

## 0.21.0

- **Access scope ([docs/access-scope.md](docs/access-scope.md)).** `--scope-file scope.json`, or the
  `--scope-packages`, `--scope-artifacts`, `--scope-partners`, `--scope-tenant` and `--scope-actions` flags, on any
  command and on `cpictl mcp`. It restricts the process to some packages, artifacts and Partner Directory partners,
  explicit tenant-wide areas and a set of actions (read, download, upload, deploy, configure, test, log-level,
  delete, pd-write). Everything else is hidden or refused (default deny).
  - It is enforced in the HTTP client for every request, whatever command or tool sends it: writes are refused before
    they are sent, every `$batch` operation is checked, and lists are filtered.
  - Refusals have exit code 9 and `errorCategory: "scope"`, and appear as `scope.refused` events; MCP `help` shows the
    scope and its SHA-256.
  - Go: `pkg/scope`, the same matcher for CPI Studio.
  - Without a scope nothing changes.
  - Before release, a security review of the guard found six ways around it (harness calls to any ProcessDirect
    flow, a `$batch` form the check did not parse, writes to filtered list URLs, sibling endpoint paths, tooling
    names matched by prefix, `$expand` carrying hidden entities). All are closed and tested; configure and
    orchestrated commands whose items were refused by the scope now also end with exit code 9.

- **Scripts are documented for reuse ([docs/script-docs.md](docs/script-docs.md)).** A comment template
  for Groovy scripts: a first sentence with the words someone would search for, then `@reads`, `@writes`,
  `@body`, `@throws`, `@keywords`, `@example`.
  - discover and the graph read the tags. Script nodes now carry `reusable` (`true` for scripts of
    script collections), `keywords`, `reads` and `writes` (headers and properties the code uses by name),
    `docStatus` (`ok`, `incomplete`, `missing`), `usages` (flows using the script) and `shape` (equal for
    scripts that differ only in comments and formatting, to find near-duplicates).
  - `graph_search` with several words finds nodes that contain all of them (`"format date"`).
  - New lint rules `collection-script-doc-quality` (warning: placeholder first sentence, headers or
    properties the code uses that the comments do not name) and `collection-script-keywords` (info);
    `script-doc` also reports placeholder first sentences.
  - `cpictl script-doc <files>` checks single scripts offline (`--fail` for CI); `--hook` runs it as a
    Claude Code hook, which the cpi plugin now installs: after the agent writes a Groovy script it gets
    the missing parts back right away.
  - The skills search the graph for reusable scripts before writing one and use the template.
- **Graph: adapter and step versions, mappings.** Every adapter and step a flow uses is a `component` node
  (`component:adapter/HTTP/Receiver`, "OData receiver (OData V2)") with the versions in use, the newest and
  how many flows are behind it; the flow's version is on the `uses_component` edge. With the editor's
  component catalogue (`cpictl components import`) the node also says what the tenant offers and how many
  flows are outdated. Mapping files (by content hash, so copies are one node), referenced message mapping
  artifacts and value mappings that scripts look up are nodes too (`mapping`, `value_mapping`).
  See [docs/graph.md](docs/graph.md#versions-of-adapters-and-steps).

Security hardening (from a security review of the codebase):
- **IDs are escaped in every SAP API URL.** Package, artifact, runtime, Partner Directory, configuration and API
  Management keys were put into URLs as they came. An ID like `X')/IntegrationPackages('Y` changed which entity the
  tenant addressed. Ordinary IDs (letters, digits, `_.-`) produce the same URLs as before.
- **Git revisions from tool arguments are checked.** A revision starting with `-` is refused before git runs
  (`git diff --output=FILE` would have written a file; `lint --changed-since`, `compare`/`transport_check` `git:`).
- **Unzip is limited and safe by construction:** at most 1 GiB uncompressed and 100,000 entries; permissions are no
  longer taken from the archive (no setuid, no world-writable files); symlink entries are refused; a symlinked
  directory inside the destination cannot redirect files outside it.
- **The MCP server refuses requests larger than 16 MiB** with a parse error and keeps the session running, instead
  of growing memory without bound.
- **A config file every user may write is refused**, because it decides which hosts the credentials go to
  (`chmod o-w`). Group-writable files are still accepted.
- **HTTP:** TLS 1.2 minimum; responses are capped at 1 GiB in memory; logged tenant error bodies have passwords,
  client secrets, tokens, `Authorization` headers and private keys replaced by `***`.
- **CI:** `govulncheck`; GitHub Actions are pinned by commit SHA.

## 0.20.0

- **Integration cells ([#24](https://github.com/cpars-innovation/cpicli/issues/24)).** A flow bound
  to an integration cell deploys there, but the public API lists only the Cloud Integration runtime,
  so `deploy` ran into a timeout (`task status "SUCCESS", runtime status "NOT_DEPLOYED"`). It now
  looks the flow up on the tenant's other runtimes (the Web UI's runtime list, which the tenant
  answers for the API key) and reports `DEPLOYED` with `runtimeLocation`, or `FAILED`. When the
  flow is nowhere, the timeout says the task succeeded and names the cell as the likely place.
  New `cpictl runtimes` (MCP `list_runtimes`) lists the runtimes and what is deployed on each.
  The mock tenant has cell-bound flows (`Artifact.RuntimeLocation`, `Runtime.Location`) and both
  Web UI endpoints. Go: `ops.ListRuntimes`, `cpi.Runtime.Locations`, `cpi.Runtime.LocationArtifacts`,
  `ops.Result.RuntimeLocation`.
- New lint rule `incomplete-script-step` (error, fixed by default; reported by CPI Studio on
  [#20](https://github.com/cpars-innovation/cpicli/issues/20)). A script step without
  `activityType`, `subActivityType` or `componentVersion` passes Check and deploys, but the runtime
  fails it (`"mappingClass" is null`). Go: `iflow.ScriptStepGaps`, `iflow.CompleteScriptSteps`.
- `unsupported-script-class` is now info, not warning. Studio deployed a minimal `Thread.sleep` on an
  integration cell without a refusal, so "a cell refuses Thread" no longer holds as stated. The stub
  (1.4.0) sleeps with `TimeUnit.MILLISECONDS.sleep`, which a cell accepts.
- Script pattern rules (`println`, `body-as-string`, `unsupported-script-class`, ...) no longer match
  inside comments.

## 0.19.0

- **Test tools run on a tenant again (harness 1.2.0, stub 1.3.0, XSLT flow 1.1.0;
  [#20](https://github.com/cpars-innovation/cpicli/issues/20)).** The flows cpictl shipped had no
  `<bpmn2:incoming>`/`<bpmn2:outgoing>` references. A tenant deploys such a flow, but its runtime
  builds the route from them: the process never ran, and the message completed with the body it
  came in with. That is why the harness echoed the body without calling the ProcessDirect address,
  which we had put down to two runtimes. Run `cpictl test tools install --deploy`. A send through an
  older harness that finds no message of the flow under test now names that cause. The mock tenant's
  demo content had the same defect and is fixed; the mock now runs no step of such a flow either.
- New lint rule `missing-flow-reference` (error, fixed by default by `lint --fix`): elements that do
  not list their sequence flows. Flows from SAP's editor always have them; generated or hand-written
  models may not.
- `send` and test runs wait up to two minutes for the endpoint of a flow that is `STARTED` but not
  yet listed in `ServiceEndpoints`. On the tenant we tried, the endpoint appeared about 80 s after the
  deploy reported success. The mock tenant can simulate this (`EndpointDelay`,
  `Artifact.EndpointHidden`).
- Message log attachments are read from a real tenant: `PayloadSize` comes as a string there (`"33"`),
  which failed the attachment list with a warning.
- `test xslt --online` verified on a tenant (the XSLT test flow had never run there before 1.1.0,
  see above). A failed message's answer (HTTP 500) has no ID headers there, only `The MPL ID for the
  failed message is : <ID>`: `send` and test runs take the message ID from that text, and online
  XSLT cases read the error (Saxon's message) from the message log. The tenant's engine does not
  report the text of `xsl:message terminate="yes"` (`Processing terminated by xsl:message at line
  N`): see docs/testing.md. The mock answers the same way.
- `credentials set-*` no longer logs the tenant's 404 as a warning when it creates a credential.

- Verified on a second real tenant: `test tools install` without `--package` now really adopts the
  package where tools already are (the flag defaulted to `CPICTLTesting`, which made the 0.18.0
  fix refuse instead, [#21](https://github.com/cpars-innovation/cpicli/issues/21)).
- A refused upload or deploy trigger (5xx) adds the tenant's reason to the error (`... response
  code = 500; the tenant says: invalid header field (line 11)`, `"Failed to deploy Value Mapping id:
  X"`), also for `update artifact`; runtime error information with several issues is one line
  (`... | Source element is not assigned | Target element is not assigned`). The mock answers with
  the texts the tenant returned ([#22](https://github.com/cpars-innovation/cpicli/issues/22)).
- `delete artifact` without `--type` (MCP `delete_artifact` without `artifact_type`) no longer takes
  a value mapping for a message mapping: a tenant's `MessageMappingDesigntimeArtifacts(Id=â¦)`
  answers for an artifact of any type, so that type is tried last; asking for a message mapping
  that is another type is refused. The mock answers the same way.

## 0.18.0

- Message logs: a detail the key may not read (403/401 on message store entries, attachments,
  custom headers, adapter attributes or the error text) is a warning, no longer a failure of the
  whole read. `send --wait` and test runs work with a key without `esbmessagestorage.read`
  ([#19](https://github.com/cpars-innovation/cpicli/issues/19)).
- `send --process-direct`: when the harness answers without message IDs, its own log is found by
  time; when the flow under test then never logs, the error says that the harness completed but
  did not reach the ProcessDirect address, and what to check
  ([#20](https://github.com/cpars-innovation/cpicli/issues/20)).
- `test tools install` decides the package before uploading anything: tools already installed
  elsewhere make the others join them (a note says so), a different `--package` or tools spread over
  several packages are refused up front, so a failed install leaves the tenant as it was
  ([#21](https://github.com/cpars-innovation/cpicli/issues/21)).
- Mock tenant refuses what real tenants refused: a manifest header without a space after the colon
  (upload 500 `invalid header field (line N)`), a value mapping with an empty value (deploy 500), a
  message mapping without an assigned target (deploy ERROR `Target element is not assigned`)
  ([#22](https://github.com/cpars-innovation/cpicli/issues/22)).
- Test cases: `expect.response_headers` (name case-insensitive, value exact, `null`: absent);
  `SentMessage.ResponseHeaders` holds the answer's headers without cookies
  ([#23](https://github.com/cpars-innovation/cpicli/issues/23)).
- Deploy: a build and deploy task that ends `FAIL` while the runtime runs the new version `STARTED`
  is reported as deployed with a warning naming both (`DeployResult.Warnings`); a deployment that
  never reaches the runtime mentions integration cell refusals. Lint `unsupported-script-class`:
  scripts using `Thread`, which an integration cell refuses at deploy
  ([#24](https://github.com/cpars-innovation/cpicli/issues/24)).

- Script cases ([#13](https://github.com/cpars-innovation/cpicli/issues/13)): YAML cases that call one
  script function with a message and check body, headers, properties (`null`: absent), return
  value, exception, message log and duration, in the format shared with CPI Studio
  (`docs/script-case.schema.json`): `.cpi/tests/<FlowId>/scripts/<script file>/<case>.yaml` and
  `.cpi/tests/collections/<CollectionId>/<case>.yaml`. `cpictl test scripts cases` (MCP
  `run_script_cases`; Go `testrun.LoadScriptCases`, `scripttest.RunCases`) runs them locally on the
  stand-ins through the new Gradle task `cpictlScriptCases` of `test scripts init`'s `build.gradle`
  (an older one needs `init --force`). `pd`, `value_mappings`, `secure` and `keystore` set what SAP's
  services answer; they are local only, a later run on the tenant skips such cases.
  `collections` is reserved below `.cpi/tests` (not a flow's test folder). `call.args` also works
  for a flow's scripts (custom functions of message mappings): `MappingContext` and `Output`
  parameters are supplied by the runner, and with `Output` `returns` is the list of added values.
- A runtime `DeployedOn` without a time zone (`2026-10-15T12:54:54.223`, seen on a trial tenant) is
  read as UTC instead of being ignored with a warning on every status check
  ([#18](https://github.com/cpars-innovation/cpicli/issues/18)).

- Script tests: the stand-ins `cpictl test scripts init` writes (`tests/stubs`) now cover SAP's script
  API as CPI Studio's library does: `Message` v1 and v2 (body conversion, attachments, SOAP
  headers), `Exchange`, the message log, `ITApiFactory` with `SecureStoreService`,
  `KeystoreService`, `PartnerDirectoryService`, `ValueMappingApi`, the data store and number ranges,
  SOAP fault classes, `MappingContext` / `Output`. Tests set the values the services answer with
  (`cpictl.standin.CaseContext.builder()`, see `tests/stubs/README.md`). **Change:** `Message` is an
  interface now, as at SAP: tests use `new MessageV1()` / `new MessageV2()`, and the message log is
  `messageLogFactory` plus `CaseContext.log`. `build.gradle` gains Camel attachments,
  `javax.activation`, slf4j-api and Bouncy Castle; the stand-ins need JDK 17+. The data store
  classes, `ValueMappingApi.getMappedValues` and `MappingContext` / `Output` are not verified against
  SAP's javadoc (marked in the README). The version 2 `Message` keeps the 0.17.0 rule: no
  `getHeader(...)`, version 2 scripts read `getHeaders().get(name)`. Existing projects keep their
  files unless `init --force` ([#14](https://github.com/cpars-innovation/cpicli/issues/14)).

## 0.17.0

- Lint compares the flows with the pipeline files, offline: `configure-unknown-parameter` (a
  configure file sets a key the flow lacks: configure fails), `configure-missing-parameter` (a
  configure file covering the package has no value for a parameter) and `flow-without-deployment`
  (a flow in a package folder the deploy config covers, without its own entry). Files from
  `repository.configure` / `repository.deployConfig` in `.cpi/lint.yaml`, or `--configure` /
  `--deploy-config` (also for the MCP `lint` tool through `.cpi/lint.yaml`).
- Lint `header-empty-vs-absent`: a flow sets a header to an empty value and calls, through
  ProcessDirect, a flow that tests it against null (an empty header is not null).
- `cpictl test scripts init` also writes the Groovy script 2.x stand-in
  (`com.sap.it.script.v2.api.Message`) without the version 1 `getHeader` methods, so tests of
  `script/v2/` scripts fail on calls the 2.x API lacks.
- `cpi-plan`: takes a decision log or architecture proposal as input, asks open decisions in
  rounds (each question with a recommended answer, dependent ones later), and labels every API,
  service and event with its source (tenant, SAP documentation, user, new; otherwise
  "unverified"). `cpi-build` must not invent APIs either. docs/plugin.md lists optional
  third-party research MCP servers (SAP documentation, API Hub, Road Map, Notes).
- `send_test_message`: the description now says that URLs below a listed endpoint and `path` work
  (supported since 0.12.0).

- `cpictl mcp --branch-policy <file>` (optional, off by default): tools that change the tenant
  are refused (errorCategory `branch_readonly`) while a repository under `--root` is on a
  read-only branch (`readonlyBranches` patterns, a detached root checkout, a tier outside
  `writableEnvironments`). Checked on every call, so a checkout during the session counts;
  `help {"topic": "server"}` shows the verdict. See docs/mcp.md, Branch policy.
- `iflow layout` / `layout_iflow`: each receiver sits above the step that calls it (below when
  steps are in the way) with a straight line, the pools moved apart to make room; the column
  right of the pool is only the fallback.
- Discovery leaves out cpictl's test tooling flows (`skippedTestTooling`), describes each
  exception subprocess (`exceptionSubprocesses`: steps, end events, local process calls;
  summary `emptyExceptionSubprocess`, `exceptionSubprocessEnds`) and counts script steps by
  collection or local script (`scriptSteps`, `collectionScriptCalls`). `cpi-discover` uses them
  and treats a uniform log level as a likely default.

- Lint rules from field feedback: `exception-subprocess-message-end` (an exception subprocess
  that swallows the error: Message End with nothing that raises it again),
  `dead-local-process` (a local process nobody calls, with the receivers only it uses),
  `inline-local-process` (a local process called once that is a straight line of steps) and
  `duplicate-header-case` (`OrderNo` and `orderNo`: one header in Camel). Checked against SAP's
  Pipeline flows without findings.
- A refused upload (4xx) says what the tenant answered and, when the artifact is open in the
  Web UI, who holds the edit lock since when and how to remove it (`upload_artifact`,
  `update artifact`, the orchestrator).
- `cpictl mcp --opt-in <tool>` (`CPICTL_OPT_IN`) offers an opt-in tool (`unlock_artifact`, the
  delete tools) without limiting the other tools as `--tools` does. `help` lists every toolset
  with the members the server does not offer and why (`notOffered`).
- Skills: `cpi-build` has `editing-pitfalls.md` (review the whole flow, absent vs empty, model
  details that break the editor) and `http-receiver.md` (address and query handling, dynamic
  method, CSRF, 4xx diagnosis); `cpi-review` and `cpi-operate` adopt the matching checks
  (TRACE only after deploy, report times in UTC and local time, local / tenant / not run kept
  apart).

## 0.16.0

- `cpictl test xslt --online` (Go `XSLTOptions.Online`): XSLT cases run on the tenant's XSLT
  engine through the new test tooling flow `CPICTL_Test_XSLT` (HTTPS `/cpictl/xslt`, XSLT mapping
  with the stylesheet from the Partner Directory, PID `CPICTL_Test`); the stylesheet is uploaded
  for the run and removed afterwards (`--keep-uploads`). `cpictl test tools install` installs the
  three tools (`--only xslt`) ([#13](https://github.com/cpars-innovation/cpicli/issues/13)).
- HTTP requests send header names exactly as given (Go canonicalised them, e.g.
  `SAP_ApplicationID` went out as `Sap_applicationid`): scripts and stylesheets see test message
  headers with their real names.

- XSLT mappings in the Partner Directory: `cpictl test xslt` (Go `testrun.LoadXSLT`,
  `testrun.RunXSLT`) runs cases from `.cpi/tests/pd/<PID>/<ID>/<case>.yaml` with Saxon
  (`--saxon-jar`, `CPICTL_SAXON_JAR` or `--command`): headers and properties as `xsl:param`,
  expectations `output` (compared as XML), `output_contains`, `output_not_contains`,
  `output_xpath`, `error_contains`. Results and JUnit like test runs. Schema
  `docs/xslt-case.schema.json`. Checked with Saxon-HE 9.9
  ([#12](https://github.com/cpars-innovation/cpicli/issues/12)).

- Test runs: a failed case (or an error after the message was sent) carries the first 8 KB of
  the endpoint's answer (`CaseResult.Response`, `ResponseContentType`); the MCP server redacts
  it with `--redact-payloads` ([#15](https://github.com/cpars-innovation/cpicli/issues/15)).
- `cpictl test scripts init` (Go `scripttest.Init`) writes `build.gradle` and the SAP script API
  stand-ins into the project, so `cpictl test scripts` runs without copying them from the skill
  ([#14](https://github.com/cpars-innovation/cpicli/issues/14)).

## 0.15.0

- `cpictl test scripts` (Go `pkg/scripttest`): runs the Gradle build of the script collection
  tests and reports every test and every collection function with its line coverage (JaCoCo, per
  method), the test files and methods that call it and its status (passed, failed, skipped,
  untested). `--no-run` reads the reports of an earlier run
  ([#11](https://github.com/cpars-innovation/cpicli/issues/11)).
- Test run diagnostics have the message's path through the flow (`Diagnostics.Path`): the model
  steps that ran in order, the failing one marked; steps not listed were not reached
  ([#11](https://github.com/cpars-innovation/cpicli/issues/11)).

- Receiver stub 1.2.0: conditional answers per rule (`when`: `pathContains`, `header`,
  `bodyContains`, each entry overriding the answer fields it sets) and delays (`delayMs`, up to
  60 s). The recorded call names the chosen answer (`StubCall.Matched`) and carries the stub's
  processing time (`StubCall.DurationMs`). CLI `test stub set --delay --when-file`, MCP
  `set_stub_response` `delay_ms`, `when`. Run `cpictl test tools install --deploy` to update the
  stub ([#11](https://github.com/cpars-innovation/cpicli/issues/11)).
- Test runs report their phases (`testrun.Options.Phase`, `PhaseEvent`): apply, deploy and
  restore of the configuration, and per case send, wait_log, stub_calls and diagnose. A restore
  that failed can be retried in the same process (`Result.RetryRestore`). `SendTestMessage`
  reports once when the endpoint answered and the wait for the log begins
  ([#11](https://github.com/cpars-innovation/cpicli/issues/11)).
- The test case schema has a `title` and `examples` for every field (form editors such as CPI
  Studio's) ([#11](https://github.com/cpars-innovation/cpicli/issues/11)).

- Test messages through the harness: when no deployed flow consumes the ProcessDirect address,
  `send` / `send_test_message` / test runs fail at once with that reason instead of waiting the
  whole timeout for a flow log that cannot appear. The mock tenant's "no consumer" error lists the
  deployed ProcessDirect senders; a regression test runs cases through the harness that
  `InstallTestTools` installs ([#10](https://github.com/cpars-innovation/cpicli/issues/10)).

- Upload compares `metainfo.prop` (and other `.prop` files) by their entries as Java reads them:
  the tenant rewrites the description with `:` escaped and a comment line, so an unchanged
  artifact was reported as changed and, with versioning manifest, refused ("content differs but
  Bundle-Version equals the tenant's"). This made `cpictl test tools install` fail on a second run
  ([#7](https://github.com/cpars-innovation/cpicli/issues/7)). The mock tenant now stores
  `metainfo.prop` like a tenant.
- An artifact that exists in another package: the error names that package ("X already exists in
  package P, not in Q") instead of "not found in package Q". A deployment that never reaches the
  runtime says so in its timeout error (check that the tenant's runtime is up).
- Lint `hardcoded-secret`: an address parameter (`*URL`, `*Uri`, `*Endpoint`, `*Path`, `*Host`) or a
  URL value is not a secret unless the URL carries credentials (user info, `token=`, `sig=`,
  `key=`, ...); such a URL is now reported under any parameter name
  ([#8](https://github.com/cpars-innovation/cpicli/issues/8)).
- Lint leaves SAP-delivered content out by default: findings carry the package `vendor` (from the
  snapshot's `<package>.json`, `SAP` for `com.sap.` IDs without one); `ignoreVendors` in
  `.cpi/lint.yaml` (default `[SAP]`, `[]` checks all) and `Result.SkippedVendor`
  ([#9](https://github.com/cpars-innovation/cpicli/issues/9)).

## 0.14.0

- Test tooling: the user role of the harness's and the stub's HTTPS senders is externalised
  (`CPICTL_Harness_Role`, `CPICTL_Stub_Role`, default `ESBMessaging.send`). `cpictl test tools
  install --role <role>` (MCP `install_test_tools` `role`, Go `TestToolsOptions.Role`) sets it
  before the deploy, so on a shared tenant only clients with that role can reach ProcessDirect
  flows through the harness; without `--role` the configured role stays. `test tools status`
  (`TestToolStatus.Role`) shows it. The tooling's version is now 1.1.0: run `cpictl test tools
  install --deploy` to update ([#6](https://github.com/cpars-innovation/cpicli/issues/6)).

## 0.13.0

- Test runs: `config.yaml` can set the parameters of other flows (`flows:`), for receivers in the
  flows a case's flow calls (ProcessDirect, JMS); a case that expects a failed message
  (`message_status: FAILED`, ...) no longer needs `http_status`. End-to-end test of runner, stub
  and configuration on the mock tenant. With `--redact-payloads` the MCP server also masks the
  response and stub-call excerpts that `run_tests` failures quote.

- Test tooling ships with cpictl: `cpictl test tools install [--package CPICTLTesting] [--deploy]
  [--only harness|stub]` (MCP `install_test_tools`) uploads the test harness `CPICTL_Test_Harness`
  (HTTPS `/cpictl/test` -> ProcessDirect `${header.CpictlTargetAddress}`) and the new receiver stub
  `CPICTL_Test_Stub` (HTTPS `/cpictl/stub/*`) into their package; `test tools status` shows
  versions, deployment and the stub URL. The stub records every request as the message log
  attachment `cpictl-stub-request` with the custom headers `CpictlStubRule` and `CpictlStubPath`, and
  answers per rule from the Partner Directory (`CPICTL_Stub/<rule>`): `cpictl test stub set <rule>
  --status --body-file --content-type --header` / `test stub clear <rule>` (MCP
  `set_stub_response`). Go API: `ops.StubCalls`, `ops.SetStubResponse`, `ops.ClearStubResponse`.
  Install and `stub set` are refused on a production tier unless `--allow-production`. The mock
  tenant emulates both flows (dynamic `${header.*}` addresses, receivers pointing at the mock's
  own `/http/...` URLs). See [docs/testing.md](docs/testing.md#test-tooling-harness-and-receiver-stub).
- Test runs. Test cases in `.cpi/tests/<FlowId>/<case>.yaml` (the cpi-test skill's format, now
  checked strictly with file:line errors; `endpoint` is accepted as the old name of `url`) run
  with `cpictl test run` (MCP `run_tests`) and are listed with `cpictl test list` (MCP
  `list_tests`, local). Each case sends its message like `send` (HTTP, `path`, ProcessDirect via
  the harness, `idoc` / `idoc_file`, `odata`), waits for the log (`wait`, default 60s) and checks
  `http_status`, `message_status`, `response_contains`, `response_not_contains`,
  `response_xpath`, `response_json`, `error_contains`, `custom_headers`, `steps_include`,
  `max_duration` and `stub_calls` (calls recorded by the receiver stub `CPICTL_Test_Stub`). New
  keys `description`, `tags`, `skip`, `order`, `flow`. A failed case lists each expectation
  (expected, actual) and diagnostics: message GUID, last error, `errorInformation`, failing step
  and the root of the message path. `--parallel` (cases with `stub_calls` run alone), `--junit`,
  `--events` (one item per case). `--apply-config` (MCP `apply_config`) sets the flow's
  `config.yaml` parameter values, redeploys, runs its cases and restores the previous values and
  redeploys again, also on failure or cancellation (keys reported, never values); without it a
  differing `config.yaml` is a warning. Exit codes: 0 all passed, 5 a case failed, 7 passed and
  unrunnable cases, else the cause. Refused on a production tier unless `--allow-production`.
  `run_tests` counts in MCP build loops like `send_test_message` (each distinct failure once).
  Schema: [docs/test-case.schema.json](docs/test-case.schema.json); docs:
  [testing.md](docs/testing.md#test-runs). Go: `pkg/testrun` (`Load`, `Run`, `WriteJUnit`,
  `List`, `XPath`, `JSONPath`), `ops.StubCall` / `ops.StubCalls`.
- Mock tenant: an inbound endpoint with `Harness` forwards to the ProcessDirect address in
  `CpictlTargetAddress` like the test harness flow.
- Plugin (0.3.2): the cpi-test skill writes cases (new keys, `config.yaml`, `stub_calls`) and runs
  them with `run_tests` instead of sending each message by hand.

- Production guard: a `tier` setting (profile key, `--tier`, `CPICTL_TIER`). On `prod`
  (`production`, `prd`), `send` and MCP `send_test_message` are refused unless `--allow-production`
  (for MCP: when the server is started with it; no tool argument lifts it). A project
  `cpictl.yaml` from the repository may set neither `tier` nor `allow-production`.

## 0.12.0

- `send` / `send_test_message`: `--path` (MCP `path`) appends a sub-path and query to the flow's
  endpoint, and `--url` may be a URL below a listed endpoint, for flows that route on the path
  (a SOAP sender at `/out/` reached as `/cxf/out/test`, HTTPS addresses ending in `/*`). Other
  hosts, other flows' paths and `..` are still refused. The mock tenant routes such sub-paths too.

- OData and IDoc in discovery, the graph and lint. Discovery records per OData channel (OData V2/V4,
  SuccessFactors OData, OData senders) the version, operation, resource path and entity set, query
  options, paging, `$batch`, the EDMX under `edmx/` and the host (`triggers[].odata`,
  `receivers[].odata`), per IDoc channel the direction, address path, literal `sap-client` and
  content type (`.idoc`), and per flow the IDoc types it handles (`idocTypes`, from XPaths, `IDOCTYP`
  conditions and payloads, and mappings and schemas with the control record), each with where it
  was found. The graph has the node types `odata_entity` (`<host>/<entity set>`) and `idoc_type`
  and the edges `reads_odata`, `writes_odata`, `receives_idoc` and `sends_idoc`
  ([graph.md](docs/graph.md#odata-and-idoc)). New lint rules: `odata-query-without-paging`,
  `odata-single-calls-in-loop`, `odata-hardcoded-query`, `idoc-sap-client-literal`,
  `idoc-no-idempotency` and `idoc-control-record-literal`. `hardcoded-endpoint` now also checks
  OData receivers (`HCIOData`). Go: `ops.ODataChannelOf`, `ops.IDocChannelOf`,
  `ops.ODataOperationKind`.
- Plugin (0.3.1): the discover skill and the conventions template cover OData and IDoc; the
  improvement catalogue has the new rules.
- IDoc and OData test messages. `cpictl send --idoc FILE` (MCP `send_test_message` `idoc`) sends
  IDoc XML to the flow's IDoc sender (checks the EDI_DC40 control record, reports DOCNUM and
  IDOCTYP); `--odata-method`, `--entity-set`, `--key`, `--query` (MCP `odata_method`,
  `entity_set`, `key`, `query`) build an OData V2 request against the flow's OData sender.
  `cpictl idoc template` (MCP `idoc_template`, local) writes an IDoc XML skeleton to fill. Go:
  `pkg/idoc`, `ops.TestMessage.IDoc` / `.OData`.
- Mock tenant: IDoc senders at `/cxf/<address>` (plain or SOAP-wrapped IDoc XML, IDoc headers,
  ApplicationMessageId from DOCNUM), OData V2 senders at `/gw/odata/<namespace>/<service>;v=<n>`
  (`$metadata` from the flow's EDMX, entity sets run the flow), IDoc receivers answered by the
  landscape's systems; `--credentials strict` covers them. Paths, headers and answers SAP
  documents but that were not verified on a tenant are marked as assumptions in
  [docs/mock-tenant.md](docs/mock-tenant.md#idoc-and-odata-senders). The demo landscape has two
  new flows, `Orders_IDoc_In` (ORDERS05 IDocs, with traffic) and `Orders_OData_Service`.

## 0.11.0

- Script collections as documented, tested libraries. New lint rules: `collection-script-doc` (a
  public function of a script collection without a doc comment), `collection-script-tests` (a
  function no test calls; tests in `tests/scripts/<package>/<collection>/`, outside the artifact
  folders), `collection-script-coverage` (line coverage per script from a JaCoCo report, default
  minimum 80 %, also when the report is missing or older than the script) and `script-doc` (info:
  a flow script that says nothing about what it does). Settings: `scriptTests` in `.cpi/lint.yaml`.
- Discovery reads script collections (`scriptCollections`: each script's summary and functions
  with their doc comments) and which collection functions flows call (`collectionScripts`);
  `graph_search` finds collection scripts by what their comments say. Go: `ops.ParseScriptDoc`.
- Plugin (0.3.0): the build skill looks for an existing collection function before writing one,
  documents and tests what it adds to a collection ([script-tests.md](plugin/skills/cpi-build/script-tests.md):
  Gradle build, `Message` stubs, example test, verified with Groovy 4 and JaCoCo); improve, discover
  and the review checklist follow.

## 0.10.0

- Plugin (0.2.1): the reviewer reads .iflw changes with `compare` `model: true` instead of the
  line diff.

- `compare --model` (MCP `compare` with `model: true`, Go `ops.CompareOptions.Model`): a semantic
  diff of each changed .iflw per element and per property instead of an unreadable line diff of
  one-line XML (`files[].model`): steps, events, gateways, participants and adapters (address,
  authentication, versions, ...) added / removed / changed with their properties, renames,
  sequence flows (source, target, condition), the flow's own properties; shapes that only moved
  are marked `moved`; sensitive values are masked. The text output prints one line per change,
  e.g. `~ adapter MessageFlow_Sender (ProcessDirect): address: /a -> /b`. Go:
  `iflow.DiffModels`, `iflow.DiffModelsWith` (`IgnoreGeometry`), `ModelDiff.Summary`;
  `iflow.Parse` also returns the participants and the collaboration's properties.

- Progress events (`--events <file>` or `--events -`): JSON lines `start`, one `item` per artifact
  (`snapshot`, `orchestrator`, `deploy`, `undeploy`, `configure`) and `end` with exit code and
  category, for progress displays without parsing log lines. Go: `ops.OrchestratorOptions.Progress`
  (and `snapshot.Options.Progress`).

- `orchestrator --plan` (and `ops.PlanOrchestration`) no longer fills the update counters and
  artifact statuses (`packagesUpdated`, `artifactsChanged`, `successfulArtifactUpdates`, â¦): a plan
  writes nothing, its outcome is in `plan[]`. Failures still count.
- `matrix`: every row has `cells`, the tiers in promotion order (also tiers without the artifact,
  `present: false`); `tiers` stays as the map. `compare`: every item has `differences`, all
  differing aspects (`content`, `version`, `parameters`), not only the one `status` names.

- Diagram geometry for flow viewers: `iflow.ReadDiagram(data)` returns the shape bounds and line
  waypoints of an .iflw by BPMN element ID, the pools (participants) and lanes, the flow nodes
  with type, name and component, the sequence flows and the message flows with their adapter;
  elements without a shape or line are listed as undrawn. New command
  `cpictl iflow diagram <path> --output json`.

- MCP instructions per toolset: `help {"topic": "instructions", "toolsets": ["build", â¦]}`
  returns the server instructions for those toolsets only (the general part, mode and loop policy,
  plus the sections of their tools); without `toolsets` the active ones (after `--mode`, `--tools`,
  `--toolset`; with `--dynamic-toolsets` the enabled ones). The instructions are now built from
  fragments keyed by toolset, separated by blank lines.
- MCP progress: a `tools/call` with `_meta.progressToken` gets `notifications/progress` while
  `deploy`/`undeploy` poll the runtime status ("artifact X: STARTING, check 3/30"),
  `discover_tenant` runs its phases, `check_guidelines` polls and `send_test_message` waits.
  For Go callers: `ops.Progress`/`ops.ProgressFunc`, and the optional `Progress` field of
  `ops.Options`, `ops.DiscoverOptions` and `ops.TestMessage`; `ops.CheckGuidelinesWith` with
  `ops.GuidelineOptions` (`CheckGuidelines` is unchanged).
- MCP resources: `resources/list` and `resources/read` (capability `resources`) offer the cpi
  skills and their files (`cpictl://skills/<name>[/<file>]`), the workflows
  (`cpictl://workflows`) and the loop journals under `--root` (`cpictl://loops/<id>`,
  `text/markdown`). Unknown URIs are JSON-RPC errors; loop URIs cannot leave the root.
- Fix (MCP): a `notifications/cancelled` sent right after its `tools/call` could arrive before the
  call was registered and be ignored; calls are now registered before they start.

- Component catalogue: `sourceDates` records when the editor metadata was imported and when
  versions were last learned (`generatedAt` changes with every write); `components list` prints
  the editor metadata's age.

- Cancellation and injectable HTTP client for Go callers: `exe.WithContext(ctx)` returns a copy
  of an executer whose requests (and retry waits) end with ctx and that shares the session (CSRF
  token, cookies, OAuth token). `httpclnt.NewWithOptions(httpclnt.Options{â¦, HTTPClient})` and
  `cpi.ServiceDetails.HTTPClient` set the client (transport, proxy, timeout). The OAuth token
  request had no timeout; it now uses the client's (default 30 s). `pkg/ops` functions that take
  a context cancel their tenant calls with it, and the CLI's requests end on Ctrl+C.

- Typed errors for Go callers: `ops.ErrorCategory(err)` and `ops.ExitCode(err)` with exported
  constants (`ops.CategoryUsage`, â¦, `ops.ExitUsage`, â¦); the usage, partial and failed errors
  implement `ExitCode() int`, so `errors.As` with an `ExitCode` interface works everywhere.
- The CLI's JSON envelope has `errorCategory` (as MCP tool results) and `schemaVersion` (1).
- `doctor`: every check has `category` (`auth` or `tenant_http` when it is not ok) and
  `httpStatus`.

- Fix: `MessagePathFor` (`logs tree --message`, `get_trace_tree message_guid`) panicked for an
  unknown message GUID; it is a usage error now.
- Fix: data race on the batch boundary counter when batches were built concurrently.
- Fix: "does not exist" checks for packages, designtime artifacts, API proxies and products
  compared error texts; they use the HTTP status now.
- Fix: `config-generate` creates the output file's directory.

- MCP loop policy: `cpictl mcp --loop-required` refuses tools that change the tenant or trigger
  processing while no loop is open (`errorCategory: "loop_required"`, exit code 2);
  `--loop-max-iterations`, `--loop-max-deploys`, `--loop-max-same-errors` and `--loop-max-minutes`
  cap the limits `loop_start` accepts (a higher value is a usage error naming the cap; omitted
  limits get the default lowered to the cap). Also as `cpictl.yaml` keys and `CPICTL_LOOP_*`.
- MCP loops: `deploy` with `dry_run: true` no longer counts against `max_deploys`; only failures
  that belong to the loop (message after `loop_start`, or of an artifact uploaded, deployed or
  sent to in the loop) count toward `same_error_limit`, so reading older failures while
  diagnosing no longer stops the loop.
- MCP masking in one place for every tool result: values of sensitive names (authorization,
  cookie, password, secret, token, credential, API key) are masked in all name/value lists
  (custom header properties, adapter attributes, step properties, trace headers and properties,
  `get_trace_tree` keys, the `find_messages_by_header` filter); `--mask-pattern` adds name
  patterns; `--redact-payloads` replaces message bodies (test responses, attachments, message
  store entries, trace payloads, data store entries, variables) with a placeholder, size and
  sha256.
- MCP results use root-relative, slash-separated paths (also in error texts).
- MCP `help`: every tool has a `class` (`read`, `local`, `write`, `deploy`, `process`, `log`,
  `destructive`) next to its `effect`; toolsets carry each tool's effect and class
  (`toolEffects`) and an `other` toolset lists tools in no toolset. `help {"topic": "server"}`
  reports the effective `readOnly`, the toolsets, the loop policy and the masking options.
- MCP: a call to a tool the mode or filters removed returns an error result (`isError: true`,
  `errorCategory: "usage"`, the reason) instead of a JSON-RPC error.

- Mock tenant: `validate` checks component versions against the runtime profile
  (`integrationcell`) like a tenant: a channel with version 1.0 of an adapter that has a newer one
  (or without `componentVersion`, which the tenant reads as 1.0) fails with `This component HTTP
  with version 1.0 is not supported in integrationcell profile.`, a variant URI the tenant does
  not know with `Enter adapter details for channel`, and adapters or steps newer than the tenant
  offers fail too. The versions come from a built-in component catalogue (SAP's editor metadata of
  an integrationcell tenant); `landscape.yaml` can bring its own (`components:`, also per tier).
- Mock tenant: `--credentials strict` checks credentials like a tenant with two service keys: the
  API user or client (`--api-user`, `--api-password`, `--api-client-id`, `--api-client-secret`)
  on `/api/v1`, the runtime client (`--runtime-client-id`, `--runtime-client-secret`, default
  `mock-rt`) on `/http/...` and `/cxf/...`; the other key gets 403, wrong credentials 401, and the
  token endpoint issues a token per client. The default `--credentials any` accepts any
  credentials as before. The start output prints `CPICTL_RUNTIME_OAUTH_*` for `cpictl send`.
- Mock tenant: uploads set `ModifiedAt` and `ModifiedBy` (the API user or OAuth client of the
  request) on every save, also outside the live mode and for value mappings; the artifact itself
  reports `ModifiedBy` too.
- Mock tenant: the demo's `Billing_Post` script writes an `Invoice` attachment, so failed
  postings have a trace and an attachment (scripts calling `addAttachmentAsString` get one);
  data stores and log files are empty lists with `--seed empty` too (were 404).

- Go API (docs/go-api.md): logic that was only reachable through the CLI is public.
  - Deploy configs and orchestrator plans: `ops.LoadDeployConfig`, `ops.PlanOrchestration`
    (the code of `orchestrator --plan`), `ops.NewOrchestrator` for full runs,
    `ops.PlanDeployments`, `lint.DeploymentCopiesOf`; the deploy and configure file models
    moved to `pkg/models`.
  - `pkg/versioning`, `pkg/manifest` and `pkg/pdrepo` (local Partner Directory files, now
    `pdrepo.New`) moved out of `internal`; `ops.PDSnapshot` is the code of `pd-snapshot`.
  - `ops.NewLogLevelReverter` (`Schedule`, `RunDue`, `RevertAll`), used by the MCP server.
  - `ops.ListArtifacts` reports `ModifiedBy` and `ModifiedAt`.

- Go API: the snapshot is public as `pkg/snapshot`: `snapshot.Take(ctx, exe, dir, Options)`
  with a progress callback per artifact, `Result` (items, counts, changed `Paths`, state),
  `State`/`ArtifactState`/`LoadState`, `Commit`. `cpictl snapshot` runs it (one implementation).
  See [docs/go-api.md](docs/go-api.md).
- Go API: content hashing and normalised diffs are public as `pkg/content` (`UploadHash`,
  `ContentHash`, `TreeHash`, `NormalizeTree`, `NormalizeProperties`, `TreeDiff`, `UnifiedDiff`,
  ...), moved from `internal/file`; the hashes are unchanged (a test pins them), so existing
  snapshot states stay valid.
- Go API: `ops.UploadRequest` has `Baseline` (a snapshot state: compare without a download, as
  the orchestrator does) and `KeepRuntime` (never undeploy: a content change with the running
  version sets `Redeploy`).
- `snapshot`: an artifact in draft that is skipped (`--draft-handling SKIP`) is reported with
  status `draft` (was `unchanged` with a note), counted as such and listed in the job summary; the
  state file keeps it with `draft: true`.
- `snapshot`: `--dir-git-repo` may be a folder inside a Git working tree (the repository is found
  above it); only changes below it are committed, and a commit is refused when the index holds
  staged changes outside it. `--git-commit-changed-only` commits only what the snapshot wrote or
  removed instead of every change below `--dir-git-repo`.
- `snapshot`, `snapshot restore`: downloads go to a temporary folder of the run, created in
  `--dir-work` (default now the system's temporary directory instead of `/tmp` itself) and removed
  after the run; `--keep-work-dir` keeps it.
- `KeepRuntime` of an upload (orchestrator) also covers changed configured parameters: reported
  as to be deployed again instead of undeploying.

## 0.9.1

- Plugin (0.2.0): new skill `cpi-operate` (what is failing, follow a business key with
  `find_messages_by_header`, JMS queues: inspect, retry, move; locks, certificates, connections,
  tenant settings, log archives). `cpi-build` checks edit locks before changing a flow, takes new
  component versions from `list_components` and changes value mappings; `cpi-test` uses the
  error information, step properties, business-key search and JMS queues for asynchronous
  chains; `cpi-discover` reads integration connections and the component catalogue; the reviewer
  runs lint (`component-newer-than-tenant` is a blocker) and checks locks.

## 0.9.0

Many new tenant APIs (so an agent can do what a Web UI user can). Every read was checked on a
real Cloud Foundry tenant; most write calls follow the API metadata and are tested against the
mock tenant only, notably: value mapping `set`, JMS retry/move/delete, keystore key generation,
CSR, chain upload and delete, PGP import, access policies, alternative partners and authorized
users, delete artifact/package, external logging and archiving switches.

- `cpictl connections`: the integration connections the tenant computes from its deployed flows
  (sender host -> flows -> receiver host; `--refresh` recomputes). MCP
  `list_integration_connections`.
- `cpictl log-files archive --type http|trace --out x.zip`: the latest log files as one zip. MCP
  `download_log_archive`.
- `cpictl tenant-settings`: external logging and archiving on/off and the last archiving runs;
  `tenant-settings external-logging --on|--off --confirm`, `tenant-settings archiving --on
  --confirm`. MCP `get_tenant_settings` (read only).
- `cpictl components learn` (tenant) records custom adapters deployed on the tenant with their
  version (`deployedAdapters`). The API has no list of SAP's own adapter versions; those come
  from the editor metadata (`components import`).
- Mock tenant: integration connections (derived from the running flows; it requires the
  `InvalidateCache` header like a tenant), log file archives, external logging and archiving
  switches.

- Component catalogue (`.cpi/components.json`, [docs/components.md](docs/components.md)): the
  adapter and step variants (`cmdVariantUri`) and versions the tenant offers.
  `cpictl components import <editor metadata>` reads the Web UI's editor metadata (what the
  browser loads from `/api/1.0/metadata`; it needs the browser login); `cpictl components learn`
  and every `cpictl discover` add the versions existing flows use. `cpictl components list`;
  MCP `list_components` (`build`, `improve`), which the build skill uses for new steps and
  adapters. Lint: new rule `component-newer-than-tenant` (error: Check and deploy would fail),
  and `outdated-component` reports what the tenant offers.
- `cpictl delete artifact --artifact-id X [--type ...] --confirm` and `cpictl delete package
  --package-id X --confirm`: delete designtime content as the Web UI does. A deployed artifact is
  refused unless `--undeploy-first` (undeploys, waits, then deletes); a package that still has
  artifacts is refused unless `--with-artifacts`. Without `--type` the type is found on the tenant.
  MCP: `delete_artifact`, `delete_package` (destructive, `confirm: true`, **opt-in**: offered only
  when `--tools` names them exactly, in no toolset).
- `cpictl valmap list|get|set`: value mappings (`ValueMappingDesigntimeArtifacts`, `ValMapSchema`,
  `ValMaps`, `DefaultValMaps`); `set` adds a value pair to an existing schema or changes the target
  value of a source value (function import `UpsertValMaps`), then deploy the value mapping. MCP:
  `list_value_mappings`, `get_value_mapping` (`inspect`, `build`), `set_value_mapping` (`build`,
  `confirm: true`). Reads verified on a real tenant; the `UpsertValMaps` call follows the API
  metadata and is not yet verified on a tenant. Deleting single value pairs is not offered.
- `deploy` accepts any 2xx answer of the deploy call and takes only a plain-text answer as the task
  ID (the API metadata declares the designtime entity as the answer for message and value
  mappings). Tests cover deploying all four designtime types against the mock tenant.
- Mock tenant: deleting artifacts and packages, value mappings (demo: `Billing_CountryCodes`), and
  a deploy with the wrong artifact type answers 404.
- JMS message management, as Manage Message Queues in the Web UI: `cpictl jms messages --queue Q
  [--failed-only]`, `jms retry|move|delete --queue Q (--id ID ... | --all [--failed-only]) --confirm`
  (`move --to T`), `jms activate|deactivate --queue Q`; `jms queues` shows the flows using a queue
  (`Queues?$expand=Artifacts`). Messages are read through `MessagingQueues('Q')/MessagingMessages`
  (verified on a Cloud Foundry tenant; an unknown queue name is a usage error, the tenant would
  list nothing). Retry and move post `RetryMessagingMessages` / `MoveMessagingMessages` with a JSON
  body, delete removes `MessagingMessages(jmsMessageId,queueName)`: these calls are not verified on
  a tenant yet. MCP: `list_jms_messages` (`monitor`), `retry_jms_messages`, `move_jms_messages`
  (`confirm: true`), `set_jms_queue_state` (also in mode `operate`) and `delete_jms_messages`
  (`confirm: true`, **opt-in** like `unlock_artifact`). The mock tenant keeps the message of a
  failed JMS consumer in its queue (demo: `Orders_Billing`).
- Messages by custom header value without a scan: `cpictl logs search --header OrderNo=4711
  [--since ...]`, MCP `find_messages_by_header`, through
  `MessageProcessingLogCustomHeaderProperties` with `$filter` on `Name`/`Value` and `$expand=Log`
  (one call, tenant-wide; flow, package, time and status narrow it). `logs --header`,
  `list_message_logs custom_header` and `logs tree --message --key-header` (`get_trace_tree
  key_headers`) use it too and need no scope any more; tenants without the entity set fall back
  to the scoped scan. The mock serves the entity set.
- Message details: `logs get` / `get_message_log` add `errorInformation` (error type and
  `lastErrorModelStepId`, the `.iflw` element where the message failed) and print adapter
  attributes; `logs steps --properties` / `get_message_steps properties` add each step's
  properties (`RunSteps?$expand=RunStepProperties`, the only way the tenant serves them).
- Security material beyond credentials and certificates (verified read-only on a real tenant
  where it had data; write payloads follow the API's metadata and are not yet verified on a tenant):
  - `cpictl keystore generate-key-pair`, `generate-ssh-key` (generated, or `--ssh-file` import with
    the password from env/file/stdin), `csr` (PKCS#10 PEM of a key pair), `upload-chain` (the CA's
    answer), `chain`, `ssh-public-key` (OpenSSH format), `history` (`HistoryKeystoreEntries`) and
    `delete --confirm` (SAP-owned entries refused). The API offers no restore of history or backup
    entries.
  - `cpictl pgp list` (public and secret keys with user IDs and sub keys, never key material),
    `pgp export-public`, `pgp import-public --confirm` (replaces the public keyring).
  - `credentials list` includes OAuth2 authorization code credentials (`--kind oauth2-authcode`;
    no client secret or refresh token).
  - `cpictl access-policies list|create|delete|add-reference|delete-reference`.
  - `cpictl audit-log --since 24h [--user] [--object]`; a 403 (no role, as on trial tenants) is a
    `missing_role` result, and `cpictl doctor` probes the audit log.
- Partner Directory: `cpictl pd list` / `ops.ListPDPartners` (per partner: string and binary
  counts, content types, alternative partners, authorized users; values are not downloaded,
  `--sizes` adds the binary bytes), `pd alternative-partners list|create|delete` and
  `pd authorized-users list|create|delete`. `ops.PDContentTypes` lists SAP's binary content types
  with extensions and MIME types; `pd-deploy --keys` now maps `.txt`, `.zip`, `.gz`, `.zlib` and
  `.crt` files too.
- MCP: `list_keystore_history`, `get_certificate_chain`, `get_csr`, `get_ssh_public_key`,
  `generate_key_pair`, `upload_certificate_chain`, `list_pgp_keys`, `list_access_policies`,
  `create_access_policy`, `add_artifact_reference`, `list_audit_logs`, `list_pd_partners`,
  `list_alternative_partners`, `create_alternative_partner`, `list_authorized_users`,
  `create_authorized_user`. The delete tools (`delete_keystore_entry`, `delete_access_policy`,
  `delete_artifact_reference`, `delete_alternative_partner`, `delete_authorized_user`) need
  `confirm: true` and are **opt-in** like `unlock_artifact`. The `security` and
  `partner-directory` toolsets include the new tools. The mock tenant serves all of them.

- `cpictl locks list` / `locks unlock --artifact-id X --confirm`: edit locks of artifacts (who holds
  one, since when) and removing one, as Unlock in the Web UI (the holder's unsaved changes are
  lost). Uses `/api/v1/IntegrationDesigntimeLocks`; verified on a real tenant. MCP: `list_locks`
  (`inspect`, `build`) and `unlock_artifact`, which needs `confirm: true` and is **opt-in**: no mode
  offers it, only `--tools` naming it exactly. The mock tenant has locks (landscape tier `locks`;
  demo dev: `Billing_Post`).

- Mock tenant: the demo flows now pass a real tenant's Check (adapter and step versions and
  properties as SAP's own content has them; `Billing_Post` uses a version 2 Groovy script;
  `Partner_Notify` sends to SFTP from its end event). The mock's `validate` runs a structural check
  and answers in SAP's format (`Check execution result: Failed` plus the JSON findings).
- SFTP receivers name their credential in `credential_name`: discover, the graph, `transport check`
  and the mock now read it (before only `credentialName`).

- Fix: `tenant:<profile>` sides (`compare`, `matrix`, `transport check --target/--source`) with
  OAuth sent the token request to the token host's root instead of `/oauth/token`
  ("oauth2: cannot parse json"). Found on a real tenant.

- Groovy script step version 2 (Groovy 4, `com.sap.it.script.v2.api`, scripts under `script/v2/`):
  lint resolves `v2/<name>.groovy` references, so v2 scripts are no longer reported as unused
  (and `lint --fix` no longer deletes them); v2 scripts stay out of the script collection fixes;
  new rule `prefer-script-v2` (info) for version 1 steps; the build skill writes new scripts as
  version 2.
- Fix: the flow model counted nested parts with an id (a router's `conditionExpression`, a loop's
  `standardLoopCharacteristics` / `loopCondition`) as steps; lint reported them as unconnected and
  `lint --fix` removed them, breaking routers and loops. Only direct children of a process are
  steps now.
- `hardcoded-secret` no longer reports parameters that name a credential or key (`â¦_REF`,
  `â¦_ALIAS`, `â¦_NAME`, `â¦CREDENTIAL`, `â¦_ID`) when the value is an identifier.

- Fix: `update artifact` (and everything reading `MANIFEST.MF`) failed with "EOF" on a manifest
  exactly as a tenant exports it (no closing blank line), e.g. a flow from `iflow copy --from`.
  Found on a real tenant.
- Errors no longer print a Go stack trace (only with `--debug`).

- Fix: `log-files` sent `$orderby`, which the tenant refuses on that collection (HTTP 501 on Cloud
  Foundry); it now lists without it and sorts newest first itself. Verified on a real tenant.
- Packages created without `ShortText` get the package name as short text (with a warning): the
  tenant refuses a package without one (HTTP 400).
- Mock tenant, closer to a real tenant (findings of CPI Studio, verified on a real tenant):
  packages carry `ShortText` and `Description` and creating one without `ShortText` fails with the
  tenant's 400; an upload whose `parameters.propdef` lacks `<constraint/>` fails with the tenant's
  500; the demo propdefs have the shape the Web UI writes; credentials, keystore, data stores and
  log files refuse `$top` (and log files `$orderby`) with the tenant's answers.
- Mock admin API: a fault can stay until deleted (`"count": -1`) and carry the tenant's error
  message (`"message"`), so an API area can answer like a tenant that does not offer it.

- Fix: `doctor` probed some API areas with requests the commands never send (`$top=1` on
  credentials, data stores and log files; the keystore without `keystoreName`), so tenants that
  reject those options showed HTTP 400 / 501 for areas that work. The probes now send the
  commands' own requests, show the tenant's error message, and report 501 as "not offered by the
  tenant". `doctor` also recognises a profile as configuration (it reported "no config file or
  profile" while using one).

## 0.8.0

### Mock tenant

- `cpictl mock-tenant --seed-dir <dir>`: load your own landscape (`landscape.yaml` plus content in
  the `snapshot` layout) with tiers, receiver systems and message traffic, instead of the demo.
  See [docs/mock-tenant.md](docs/mock-tenant.md#landscapes---seed-dir).
- The mock runs flows: one message log per flow, ProcessDirect and JMS hand-over, receivers
  answered by the landscape's systems (latency, failures), a receiver with a missing credential
  fails. `--live-traffic <speed>` keeps generating the landscape's traffic in real time (at most
  one message per millisecond and rule; a negative `trafficScale` is refused).
- Admin API `/_mock/...` (systems, faults, runs, message logs, state export and import) to change
  a running mock. It needs `Authorization: Bearer <token>`: `--admin-token`, or a random token
  printed at start as `CPICTL_MOCK_ADMIN_TOKEN`. `/_mock/run` accepts `count` up to 1000. The
  state export contains stored secrets and artifact content: do not load real customer secrets.
- Message logs are bounded: `--log-retention` (default `168h`, measured back from the newest log,
  not the clock) and at most 100 000 logs, oldest dropped first; new logs are merged into the list
  instead of re-sorting it. `/_mock/messagelogs` reports how many it kept.
- Two flows on one address: the second deployment ends in `ERROR` with `the address /orders/in is
  already used by Orders_In` in its runtime error information, as on a real tenant; undeploying the
  first flow frees the address.
- `pkg/mocktenant`: the mock as a Go library for tests of tools built on cpicli (`Start`, `Serve`,
  `SeedDemo`, `SeedDir`, `SeedLandscape`, `MessageLogs`, `Tenant.AdminToken`). Experimental: the
  API may change in minor versions until cpicli 1.0.

### Fixes

- Demo landscape: message logs no longer lie in the future (runs that would end after the start
  are left out), and the test and prod tiers no longer share one failure pattern.
- Paths from flags, config and environment variables were rejected when they contained the
  tenant user ID or OAuth client ID (e.g. user `cpi` blocked `.cpi/`, `mock` blocked
  `mock-landscapes/`), and every path when a secret was set to an empty value. Only the password
  and the client secret are checked now, and only when at least 8 characters long.

## 0.7.0

### MCP: tools per task

- `cpictl mcp --toolset inspect|build|test|monitor|promote|improve|partner-directory|security`:
  offer only the tools of the session's task (combined with `--tools`, the mode still applies).
  See [docs/mcp.md](docs/mcp.md#toolsets).
- `cpictl mcp --dynamic-toolsets`: start with `help`, `doctor`, `list_toolsets` and
  `enable_toolset`; the agent enables the toolsets it needs and the server sends
  `notifications/tools/list_changed`. Off by default, for clients without list-changed support.
  See [docs/mcp.md](docs/mcp.md#dynamic-toolsets).
- MCP `help` lists the toolsets (`help {"topic": "toolsets"}`) with the tools the server offers,
  for clients that select tools per step themselves.

### Message paths

- `cpictl logs tree --message <guid>` (MCP `get_trace_tree` with `message_guid`): the path of any
  message across flows by its correlation ID; `--key-header` (custom header properties the flows
  write) joins runs with another correlation ID, e.g. after Event Mesh or an external system.
  Trees now have `hops` (with how each was linked: span, predecessor, inferred, header) and a
  `pathKey` per route. See [docs/monitoring.md](docs/monitoring.md#following-a-message-without-a-tracer).

### Mock tenant

- `cpictl mock-tenant`: an in-memory CPI tenant for local development, demos and tests, with a
  demo landscape per tier (`--tier dev|test|prod`: flows linked by ProcessDirect and JMS, real
  models with diagrams, a day of messages with failures and the `OrderNo` custom header, tiers
  that differ like real ones), live deploys and test messages, Basic Auth or OAuth, optional TLS
  with a generated CA. See [docs/mock-tenant.md](docs/mock-tenant.md).

### Fixes

- `snapshot` without `--dir-git-repo` (and no `snapshot.dirGitRepo`) wrote the packages
  relative to the file system root; it now stops with exit code 2. Relative `--dir-git-repo` and
  `--dir-artifacts` (`.` and `packages`) are accepted.

## 0.6.0

- `cpictl compare <A> <B>` (MCP `compare`): two tiers (`tenant:<profile>`), Git refs
  (`git:<ref>[:<path>]`) or content trees per artifact: `same`, `content_differs`,
  `version_differs`, `parameters_differ`, `only_a`, `only_b`; changed files (`--diff`: unified
  diffs), `parameters.prop` keys (`--show-values`), designtime / running version, draft and who
  changed it last on the tenant; `--fail-on-diff` for CI. Tenants are normalized like `snapshot`,
  so a snapshot equals its tenant. See [docs/compare.md](docs/compare.md).
- `cpictl logs summary` (MCP `message_summary`): message volume and failures per flow, per
  connection between flows (predecessor links, or graph connections by correlation ID) and per
  error fingerprint over a time window. See [docs/monitoring.md](docs/monitoring.md).
- Error fingerprints are a public function (`ops.ErrorFingerprint`), shared by the loop limits and
  the summary.
- `cpictl matrix <tier>...`: version matrix of Git and each tier (designtime, draft, running
  version and status, last changed by) with the tiers each artifact is `behind` on.
- `transport check` answers "will it run on the target?":
  - compares each flow's configuration with the source tier (`--source tenant:<profile>`, else
    `parameters.prop`): parameters without a value on the target fail, values that would travel
    from the source and identical environment-specific values (URLs, hosts) warn;
  - resolves credentials and key aliases named by parameters (`{{SFTP Credential}}`) with the
    target's value and checks them;
  - warns about key aliases expiring within `--expiry-days` (default 30), fails on expired ones;
  - `--allow-missing credential,keystore,pd,parameters,dependency` (MCP `allow_missing`) reports
    gaps that someone else will close as warnings instead of failures.
- `cpictl transport deps|check|copy` (MCP `transport_check`): what artifacts need (script
  collections and mappings they reference, called flows, credentials, Partner Directory
  parameters; `--with-deps` adds the referenced artifacts), pre-checks against the target tenant
  (draft, changes outside the pipeline, dependencies, called flows, credentials, PD parameters,
  parameters without a value in the target's configure file; exit 5 on a failed check), and
  copying artifact folders between content trees or Git refs. See [docs/transport.md](docs/transport.md).
- The package artifact list reads `ModifiedBy` (else `CreatedBy`) where the tenant reports it.

## 0.5.0

- `cpictl iflow layout <path>...` (MCP `layout_iflow`): lays out the diagram of `.iflw` files:
  flow order left to right, router branches one below the other, right-angled lines that cross no
  step, exception subprocesses below the main flow, senders and receivers next to their steps.
  Only the diagram changes; a second run changes nothing. `--mode tidy` (keeps the order of
  branches, default) or `full`, `--check` (exit 5 on problems), `--dry-run`, spacing in
  `.cpi/lint.yaml` (`layout`). See [docs/lint.md](docs/lint.md#diagram-layout).
- Lint rule `layout` (missing shapes or lines, overlaps, shapes outside their pool, lines through
  steps, cramped shapes); `--fix-rules layout` lays out the flagged diagrams.
- The `cpi-build`, `cpi-improve` and `cpi-review` skills use `layout_iflow` instead of placing
  shapes by hand.
- `lint --fix` no longer rewrites `'` as `&apos;` in the models it edits.
- Opt-in end-to-end test on a development tenant (`go test -tags e2e`, `CPICTL_E2E=1`): plan,
  upload and deploy, two snapshots without diff, comparison with the snapshot state, a change
  deployed once, layout accepted. See [docs/e2e.md](docs/e2e.md).
- Lint and the flow model moved to `pkg/lint` and `pkg/iflow` (Go API; the CLI is unchanged).

- **Drafts no longer fail the orchestrator.** An artifact in draft on the tenant (someone edits
  it in the Web UI) is skipped: not uploaded, not deployed, one warning per ID, and the run goes
  on (exit 0 when drafts are the only problem). See [docs/orchestrator.md](docs/orchestrator.md#drafts).
  - New status `skipped-draft` in `--output json` (`artifacts[].status`, `counts.skippedDraft`,
    `stats.skippedDrafts`), in the summary and in the job summary (own section: ID, package,
    tenant designtime version, running version, repository `Bundle-Version`).
  - `--plan` predicts it (`upload: skipped-draft  no deploy`) instead of reporting a failure.
  - Per deployed ID: a draft on a deployment copy or prefix variant skips only that ID.
  - Artifacts deployed without an upload (`--deploy-only`, `sync: false`) are checked too.
  - `orchestrator.draftHandling: SKIP|ERROR` (`--draft-handling`, `CPICTL_DRAFT_HANDLING`,
    `--fail-on-draft`), default `SKIP`; `ERROR` keeps the old behaviour (exit 5).
  - MCP `upload_artifact` / `upload_artifacts` return `SKIPPED` with `skipped: "draft"` and the
    reason; `deploy` (and `deploy --pending`) skip drafts with `skipped: "draft"`, and
    `deploy --pending` keeps them in the pending file for the next run.
- `snapshot --draft-handling ADD` writes a numeric `Bundle-Version` for drafts (the repository's
  when higher, else the last saved or running version, else `1.0.0`) instead of
  `Bundle-Version: Active`, and marks them: `new (draft)` / `changed (draft)`, JSON `draft`, state
  file `draft`. A `Bundle-Version: Active` left by v0.4.0 is replaced.
- `snapshot` normalizes `metainfo.prop` like `parameters.prop` (no timestamp comment, sorted keys),
  so an unchanged artifact gives no diff. The first snapshot rewrites it once. `download` too.
- `snapshot` no longer writes parameters the tenant keeps but `parameters.propdef` no longer
  declares (e.g. after a rename); they are reported per artifact as `orphanParameters`.
  `--keep-orphan-parameters` writes them.
- `snapshot`: packages outside `--ids-include` / in `--ids-exclude` give one info line with the
  count instead of one warning per package (listed with `--debug`).
- `orchestrator` result: `artifacts` (status per deployed ID: `created`, `updated`, `unchanged`,
  `failed`, `skipped-draft`, `not-uploaded`, with the deployment result) and `counts`.
- `orchestrator --artifact-filter` also takes the artifact folder (`artifactDir`, as change
  detection passes it) or the folder's source ID: both select every ID deployed from that folder.
  Before, only `artifactId` matched, so a folder name selected nothing for deployment copies.

- `lint`: checks the flows of a content tree (local files only) with 30 rules in 8 groups and
  reports rule, severity and suggestion. See [docs/lint.md](docs/lint.md).
  - reuse: scripts and mappings in several flows (-> script collection, global or per package),
    missing script collections; Partner Directory candidates: routers on many literal values,
    lookup tables in scripts, flows deployed several times with different `configOverrides`.
  - dead weight (unconnected steps, unused scripts, resources, parameters, no-op content
    modifiers, properties nobody reads), simplification, robustness, performance,
    configuration (fixed endpoints, URLs and secrets in scripts), hygiene.
  - `.cpi/lint.yaml` for severities, thresholds and script collection names; a baseline
    (`--update-baseline`) so `--fail-on` fails only on new findings; `--changed --since`.
  - `--fix` (`--dry-run`): moves scripts into script collections, deletes unused scripts,
    removes unconnected steps (`--fix-rules all`: also no-op content modifiers).
- MCP tools `lint` (read) and `lint_fix` (local files).
- Skill `cpi-improve`: lint, write proposals to `.cpi/improvements/`, apply one at a time.

## 0.4.0

- `snapshot` for a repository with one copy of every artifact (`packages/` in the tenant layout,
  edited by developers, deployed by the orchestrator). See [docs/snapshot.md](docs/snapshot.md).
  - Per artifact: `new`, `changed`, `unchanged`, `deleted`, `local-modified`, `local-only`,
    `derived`, in the text output, `--output json` (`counts`, `artifacts`) and the job summary.
  - `--dry-run` writes no files and no state; `--fail-on-local-modified` exits 5 (CI).
  - **Local edits are no longer overwritten**: an artifact whose files differ from what the last
    snapshot wrote is skipped as `local-modified` (`--overwrite-local` forces it). The state has a
    hash of every local file (`filesHash`).
  - A written artifact folder is replaced by the tenant's content, so files deleted on the
    tenant are deleted locally. Artifacts and packages deleted on the tenant are reported;
    `--prune` removes them (never local edits, never local-only folders).
  - Deployment copies are not written: IDs deployed from another `artifactDir`, and
    `deploymentPrefix` variants of artifacts and packages, read from `--deploy-config` (else
    `orchestrator.deployConfig`). A copy edited on the tenant is reported as a warning.
    `--include-derived` turns this off. For artifacts deployed with `configOverrides`, the
    repository's values of those keys are kept.
  - Stable output: `parameters.prop` without the timestamp comment and with sorted keys, LF line
    endings for text files, binaries byte for byte; an unchanged snapshot gives no diff, the
    state file included.
- `download` / MCP `download_artifact` normalize `parameters.prop` the same way.

## 0.3.0

- OpenCode: MCP setup (`opencode.json`) and `cpictl skills install --agent opencode`
  (`.opencode/skills`, `--user`: `~/.config/opencode/skills`). Cursor setup expanded (global
  file, `${env:...}`, tool approval). Examples with profiles and with environment variables in
  [docs/examples/agents](docs/examples/agents); see [docs/agents.md](docs/agents.md).

- Defaults unified: deployment status every 10 s, up to 30 checks (5 minutes) for `deploy`
  (before 30 s x 10), `orchestrator` and `configure` (before 15 s x 5, which timed out slow
  deployments after 75 s); 5 deployments at the same time per package (before 3). All defaults
  in one table: [docs/configuration.md](docs/configuration.md#defaults).
- Job summary: `orchestrator`, `configure`, `deploy`, `undeploy` and `snapshot` append a markdown
  summary (counts, plan, deployments with errors first) to `$GITHUB_STEP_SUMMARY`, or to
  `--summary FILE`; `--summary off` disables it. See [docs/ci.md](docs/ci.md#job-summary).
- `cpictl doctor` (MCP: `doctor`): checks configuration, connection and authentication, and per
  API area whether the credentials can use it (403: missing role, 404: not offered). Read only.
- MCP: `upload_artifacts` uploads several artifacts in one call (8 at a time); `get_parameters`
  takes `artifact_ids`. `list_packages` and `list_artifacts` results are reused for
  `--cache-ttl` seconds (default 60, `cached: true`; `refresh: true` re-reads); every tool that
  changes the tenant clears the cache.
- Parallel: `orchestrator --parallel` (default 8) uploads and compares artifacts at the same time
  across all packages (packages are still created first); `configure --parallel` (8) reads the
  parameters of all artifacts at the same time and writes the changes one after another;
  `configure pull --parallel` (8) reads packages and artifacts in parallel; `drift --parallel`
  (8, before: 4).
- Deploy once per pipeline: `orchestrator --defer-deploy` and `configure --defer-deploy` add what
  needs a deployment (and why) to `.cpi/pending-deploy.json`; `cpictl deploy --pending` deploys
  each artifact once, with force when any step needs it, and keeps only failures in the file.
  `deploy --plan` (also with `--artifact-ids`) predicts without triggering. See
  [docs/ci.md](docs/ci.md#pipeline-snapshot-update-configure-deploy-once).
- `orchestrator`: a content change with the running version is no longer undeployed during the
  upload; phase 2 deploys it with force, so the runtime keeps running in between.
- Plan mode: `orchestrator --plan` reports per artifact whether it would be created, updated or
  left unchanged and whether it would be deployed, and why; nothing is written. `configure
  --plan` (= `--dry-run`) now also says which artifacts would be deployed and why (`plan` in the
  result). MCP: `upload_artifact` and `deploy` take `dry_run`.
- `orchestrator`: compares existing artifacts with the snapshot state (`.cpi/snapshot-state.json`,
  written by `snapshot` earlier in the pipeline) instead of downloading each one again. Artifacts
  the state does not cover, or that changed on the tenant since the snapshot, are downloaded as
  before. `--snapshot-state` picks the file (`off`: always download), `--verify-download`
  downloads anyway. New statistics: `comparedWithSnapshot`, `downloadedForComparison`,
  `artifactsChanged`, `artifactsUnchanged`. `snapshot` records the tenant host and a content
  hash per artifact for that.
- Every command and the MCP server retry tenant reads (GET) answered with 429 or 502-504 up to
  three times with backoff (before: `snapshot` only). `--read-retries` (`CPICTL_READ_RETRIES`)
  sets the count, `0` turns it off. Writes are never retried.
- `cpictl stats`: local usage statistics. Every command and MCP tool call appends name, source,
  exit code, duration and time to `~/.cpictl/stats.jsonl` (no arguments, hosts or names; nothing
  is sent anywhere; compacted at 1 MiB; `CPICTL_STATS=off` disables it).
- MCP: every tool result has `durationMs`; the server log has one line per finished call.

## 0.2.4

- Every command logs the time it took at the end (`â± snapshot finished in 4m12s`, JSON log field
  `durationMs`); the `--output json` envelope has a new field `durationMs`.
- `snapshot`: `--parallel` (default now 8) limits the artifacts downloaded at the same time across
  all packages instead of the packages: the artifacts of a large package are downloaded in
  parallel too, so it no longer runs alone at the end. A failing artifact does not stop the rest
  of its package. The result reports `artifactsDownloaded`, `artifactsSkipped` and `seconds`.

## 0.2.3

- `snapshot`: `--incremental` skips the download of artifacts whose designtime version,
  `ModifiedAt`, configured parameters (SHA-256) and local copy (SHA-256) are unchanged since the
  last snapshot (state in `.cpi/snapshot-state.json`, committed with the snapshot; artifacts
  without `ModifiedAt` are always downloaded). Packages run `--parallel` (default 4); a failing
  package no longer aborts the snapshot (exit code 7, the rest is written and committed).
  Throttled or gateway-failed reads (429, 502-504) are retried with backoff. See
  [docs/snapshot.md](docs/snapshot.md).

## 0.2.2

- Versioning for promotion (`dev -> test -> prod`, same content = same version), see
  [docs/versioning.md](docs/versioning.md):
  - `--versioning manifest|keep|tenant-bump` (env `CPICTL_VERSIONING`) on `update artifact`,
    `sync`, `snapshot restore`, `orchestrator`, `configure`, `deploy` and `mcp`; `versioning` per
    package or artifact in deployment and configure files for exceptions. `manifest`: upload sets
    the designtime version to `Bundle-Version` of the repository (SaveAsVersion when the tenant
    did not take it), deploy refuses lower versions (no timestamp exception). `keep`: tenant
    versions, no downgrade guard. `tenant-bump`: max(designtime, runtime)+1 on content changes.
    Upload and deploy log the version per artifact and why (`versionReason`, `versioning`).
  - `cpictl version bump [--changed] [--level] [--package] [--artifact] [--dry-run]` and MCP
    `bump_versions`: raise `Bundle-Version` of artifacts changed since the commit that last set
    it; no tenant access.
  - Export (`sync --target git`, `snapshot`) keeps the repository's `Bundle-Version` (or takes a
    higher designtime version) instead of the download's (usually 1.0.0); `download` writes the
    designtime version. Content comparisons ignore `Bundle-Version`.
  - `manifest` details: content that differs from the tenant's while `Bundle-Version` equals the
    tenant's designtime or running version is refused before anything is written (bump it); the
    version set with SaveAsVersion is read back; a lower target version is attempted with a
    warning and a refusal is reported with the version to exceed; the orchestrator deploys only
    the directory's `Bundle-Version` (rule `guard` otherwise).
  - Rules in upload and deploy results and logs: `manifest`, `bump`, `keep`, `tenant`, `guard`
    (plus `version`, `modified after deployment`, `allowDowngrade` without a mode), with a reason.
- Orchestrator multi-deploy: rewriting `Bundle-SymbolicName` for a final artifact ID keeps its
  attributes (`; singleton:=true` was dropped) and removes continuation lines of the old
  `Bundle-Name`; values are wrapped at 72 bytes.
- MCP `upload_artifact` returns the result (version, rule) together with an error.

- Deploy (`deploy`, `configure`, `orchestrator`, MCP `deploy`): a designtime version older than
  the running one is deployed when the designtime artifact was changed after the running version
  was deployed (designtime `ModifiedAt` later than runtime `DeployedOn`; e.g. the runtime came
  from a manual deployment of an older build with a bumped version). Otherwise, or when a
  timestamp is missing, it is still refused. Every result names the deciding rule
  (`version`, `modified after deployment`, `allowDowngrade`) on its log line and in `rule`.
- `configure`: `allowDowngrade: true|false` per artifact and per package in the configure file
  (artifact wins, then package, then `--allow-downgrade` / `configure.allowDowngrade` /
  `deploy.allowDowngrade`); before, configure could not allow a downgrade at all. The
  modification time is read before parameters are written, so a parameter change never makes
  older content look new. The refusal names the `allowDowngrade` key.
- `resources` / MCP `list_resources`: `ResourceSize` sent as a string (`"1234"`) or with
  decimals no longer fails (`cannot unmarshal string into ... ResourceSize`).
- Partner Directory (`pd diff`, `pd get`, `pd-snapshot`, `pd-deploy`, MCP `pd_diff`,
  `get_pd_parameters`): all pages are read. The tenant returns at most 30 binary parameters per
  page; listings stopped after the first page, so further binaries showed as missing or
  `create`, and snapshots could miss them. Paging now follows `__next` or `$skip` until
  `__count` is reached.

## 0.2.1

- `configure`: artifacts without `parameters` (script collections, mappings, flows that only need
  a deployment) no longer fail with 404 (`Integration design time artifact not found`): their
  parameters are not read, and with `deploy: true` they are deployed unless the runtime already
  runs the designtime version. Artifacts whose parameters are unchanged are now also deployed
  when the designtime version is newer than the runtime (they were skipped). `parameters` on a
  type other than Integration is reported as an error before anything is written; `config_diff`
  skips artifacts without parameters.
- Skills: cpi-test starts every run with the static checks (`validate_artifact`,
  `check_guidelines`, runtime version) and reports them; cpi-build runs `check_guidelines`
  after the validation.
- Package IDs: only letters and digits are accepted (`packages create`, MCP `create_package`);
  the tenant refuses `_`, `-` and `.`. Examples and the cpi-discover skill no longer suggest them.

## 0.2.0

- MCP tool `help`: what the server offers in its mode (available and disabled tools), workflows
  (task -> skill, tools, docs), the cpi skills with their instructions and reference files, and
  the CLI commands; `topic` for details of one tool, skill, skill file or command. Lets clients
  without skill support use the skills.
- `cpictl skills list|show|install`: the skills are built into the binary; `install` copies them
  into `.agents/skills`, `.cursor/skills`, `.gemini/skills` or `.claude/skills` (repository or
  `--user`) without a checkout of this repository.
- `docs/mcp.md` is checked to mention every MCP tool.
- `cpictl iflow copy` (MCP `copy_iflow`): copy an integration flow from the tenant or a local
  folder under a new ID, name, description and version; renames the model and `.project`,
  keeps `;singleton:=true`, wraps manifest lines correctly, and changes every sender address
  (in the model or in `parameters.prop`), refusing to keep one unless asked. See
  [docs/new-flows.md](docs/new-flows.md). The `cpi-build` skill uses it for new flows.
- MCP `upload_artifact` without `name` uses `Bundle-Name` of the manifest, as the CLI does
  (it used the ID).
- Plugin: brief template for new flows (`.cpi/templates/brief.md`, filled in as
  `.cpi/briefs/<name>.md`; cpi-plan asks only for what is missing), a *Templates* section in
  the conventions (one reference flow per pattern, proposed by cpi-discover, agreed by the
  team) and house scripts in `.cpi/templates/scripts/`; cpi-build copies from them.
- Content graph: `discover` (MCP `discover_tenant`) also writes `.cpi/graph.json`: flows,
  packages, endpoints, receiver systems, credentials, scripts, headers, properties and Partner
  Directory parameters as nodes; `sends_to` links flows through matching ProcessDirect and JMS
  addresses (`{{parameter}}` addresses resolved with `parameters.prop`). Query it with
  `cpictl graph search|neighbors|path|build` and the MCP tools `graph_search`, `graph_neighbors`,
  `graph_path` (read a local file only). Discovery now also records receiver addresses,
  the values of address parameters and literal Partner Directory references per flow.
  See [docs/graph.md](docs/graph.md).
- Codex, Cursor and Gemini CLI: MCP configuration examples (`docs/examples/agents`),
  `scripts/install-skills.sh` to copy the skills into `.agents/skills`, `.cursor/skills` or
  `.gemini/skills`, an `AGENTS.md` template, and [docs/agents.md](docs/agents.md).
  `cpi-review` reviews by itself when there is no `cpi-reviewer` agent.

## 0.1.0

First release.

- CLI for SAP Cloud Integration: inspect (`packages`, `artifacts`, `status`), designtime
  (`update artifact`, `update package`), runtime (`deploy`, `undeploy`), parameters
  (`params`, `configure`), multi-package deployments (`orchestrator`, `config-generate`),
  Git (`sync`, `snapshot`), API Management and Partner Directory commands.
- `--output json` result documents and a stable exit code contract.
- Deployments confirmed via the BuildAndDeployStatus task and a fresh runtime artifact,
  with one structured result per artifact (including designtime and runtime version).
- `drift` (CLI and MCP): local artifacts vs designtime and runtime (in_sync, tenant_newer,
  local_newer, diverged, not_on_tenant). Content comparison no longer needs an external `diff`
  program (it failed on Windows).
- Runtime data: data stores (list, entries, get, delete with confirm), variables, JMS queues and
  broker, number ranges, log files (tail), idempotent repository, ID mapper (CLI and MCP).
- `set_log_level` reverts to INFO after `revert_after_minutes` and on server shutdown; trace tools
  report a missing role (403) as `status: "missing_role"` instead of an auth error.
- Build loops: `loop_start` / `loop_status` / `loop_end` with server-enforced limits
  (iterations, repeated errors, wall clock, deploys); exit code 8 / `stopped`. `cpictl mcp --mode
  discover|operate|develop|full`.
- Tracing across flows: `send` / `send_test_message` send a W3C `traceparent` and return the
  `traceId`; `logs tree` / `get_trace_tree` build the call tree and the first failure;
  `logs --header name=value` / `custom_header` and `--package-id` search by custom header
  (scoped, capped client-side scans). Message logs include `applicationMessageType`,
  `packageName` and `predecessorMessageGuid`.
- `configure` writes only changed parameters and redeploys only changed artifacts (`--force`,
  `--dry-run` diff, `--offline`); MCP `config_diff`. `pd deps` / `pd_dependencies` show which
  flows read which Partner Directory parameters.
- Partner Directory: `pd get` / `get_pd_parameters`, `pd diff` / `pd_diff`, and
  `pd-deploy --keys PID:ID` / `pd_deploy keys` for single-parameter changes.
- Downgrade guard: a designtime version older than the running one is not deployed unless
  `--allow-downgrade` / `allow_downgrade`.
- Message processing logs: `logs` (query, `--wait` for final status, error texts),
  `logs get` (error text, custom headers, adapter attributes, attachments, persisted messages),
  `logs steps` (failing step), `logs attachment`, `logs payload`.
- `validate` and `guidelines` (tenant check and design guidelines), `endpoints`,
  `resources`, `download`, `status --runtime-status ERROR`.
- Security material: `credentials` (list, set-user, set-oauth2, set-secure-param, declarative
  `apply`, delete) with secrets from env/file/stdin only; `keystore` (list with expiry check,
  export-cert, import-cert).
- `send` (test messages to a flow's endpoint or, through a test harness flow, to a
  ProcessDirect address; waits for the processing log), `log-level` (e.g. TRACE),
  `logs trace` / `logs trace-message` (payload and headers per step), `discover`
  (inventory of existing flows for conventions), `packages create`.
- CSRF tokens handled once per session with transparent refresh and retry.
- `cpictl mcp --read-only / --tools / --disable-tools`: limit the tools per server.
- MCP server (`cpictl mcp`) with tools for listing, status, message logs, parameters,
  upload, validation, deploy, undeploy, Partner Directory deploy and read-only security
  material.
- Claude Code plugin `cpi` (marketplace in this repository): skills cpi-discover, cpi-plan,
  cpi-build, cpi-test, cpi-review and the read-only cpi-reviewer agent; conventions live in
  each content repository under `.cpi/`.
- Profiles: `~/.cpictl/<name>.yaml`, `cpictl profile list|use|current`, `--profile`,
  `CPICTL_PROFILE`; every tenant command logs the profile and host it uses.
- Project file: `cpictl.yaml` in the repository (no secrets; home credentials are never sent
  to hosts it sets), merged over `$HOME/cpictl.yaml`.
- `CPICTL_CONFIG` selects the config file; a warning when a config file with secrets is
  readable by others.
- Settings via flags, `CPICTL_*` environment variables and `$HOME/cpictl.yaml`.
