# Content graph

`cpictl discover` (MCP: `discover_tenant`) writes two files:

| File | What it is | Good for |
|------|------------|----------|
| `.cpi/discovery.json` | Facts per flow plus a summary (counts, naming, shared scripts) | Deriving conventions |
| `.cpi/graph.json` | The same content as nodes and edges | Lookups: who calls whom, who uses what |

Agents query the graph with three tools instead of reading the whole discovery file. The tools
read the local file only; they never contact the tenant and work in every mode, including
`discover`.

| Question | MCP call | CLI |
|----------|----------|-----|
| Where is the billing flow / address / host? | `graph_search {query: "billing"}` | `cpictl graph search billing` |
| Which flows call `Billing`? | `graph_neighbors {node: "Billing", direction: "in", edge_types: ["sends_to"]}` | `cpictl graph neighbors Billing --direction in --edge-types sends_to` |
| What does `Orders_In` trigger downstream? | `graph_neighbors {node: "Orders_In", direction: "out", edge_types: ["sends_to"], depth: 3}` | `cpictl graph neighbors Orders_In --direction out --edge-types sends_to --depth 3` |
| Which flows use credential `SFTP_User`? | `graph_neighbors {node: "credential:SFTP_User"}` | `cpictl graph neighbors credential:SFTP_User` |
| Which flows read PD parameter `SAP_SYSTEM_001:Identity`? | `graph_neighbors {node: "pd:SAP_SYSTEM_001:Identity"}` | `cpictl graph neighbors pd:SAP_SYSTEM_001:Identity` |
| Which flows call the S/4 system? | `graph_neighbors {node: "system:s4.example.com"}` | `cpictl graph neighbors system:s4.example.com` |
| How does a message get from `Orders_In` to `Invoice_Send`? | `graph_path {from: "Orders_In", to: "Invoice_Send"}` | `cpictl graph path Orders_In Invoice_Send` |
| Which flows handle IDoc type `ORDERS05`? | `graph_search {query: "ORDERS05"}`, then `graph_neighbors {node: "idoc_type:ORDERS05"}` | `cpictl graph neighbors idoc_type:ORDERS05` |
| Which flows write sales orders in S/4? | `graph_neighbors {node: "odata_entity:s4.example.com/A_SalesOrder", edge_types: ["writes_odata"]}` | `cpictl graph neighbors odata_entity:s4.example.com/A_SalesOrder --edge-types writes_odata` |

## Nodes

IDs are `<type>:<key>`. Every tool also accepts a bare key (`Orders_In`; flows are tried first)
or a unique name.

| Type | Key | Example |
|------|-----|---------|
| `package` | package ID; attributes: `name`, `shortText`, `description` (HTML removed, at most 500 characters; local discovery reads them from `<package>/<package>.json` as sync and snapshot write it) | `package:SalesOrders` |
| `iflow` | flow ID; attributes: package, version, `description` (the flow's Description), runtime status, triggers, log level, IDoc types | `iflow:Orders_In` |
| `endpoint` | `<adapter>:<address>` of a sender, or of a ProcessDirect / JMS receiver | `endpoint:ProcessDirect:/billing/in`, `endpoint:HTTPS:/orders/in`, `endpoint:JMS:Q.Invoices` |
| `system` | host of a receiver URL (HTTP, SOAP, OData, ...) | `system:s4.example.com` |
| `credential` | credential name or key alias | `credential:SFTP_User` |
| `script` | a flow's script: content hash (identical copies in several flows are one node), name the file name; a script collection's script: `<collection>/<file>` with `collection`, `package` and `functions` (public functions with the first sentence of their doc comments), linked by `uses_script` from each flow that calls it (`via` is the function). Both carry what reuse needs ([script-docs.md](script-docs.md)): `reusable` (`true` for script collections), `summary` (the first sentence of the file header, else of the first documented function), `header` (the file header comment: the first comment before any code, at the top or after the `package` and `import` lines; a comment directly above a function is the function's), `keywords`, `reads` and `writes` (headers and properties by name), `docStatus` (`ok`, `incomplete`, `missing`), `usages` (flows using it) and `shape` (equal for scripts that differ only in comments and formatting) | `script:3f2a9c0d1e4b`, `script:Orders_Scripts/Headers.groovy` |
| `header`, `property` | name set by a Content Modifier | `header:SAP_ApplicationID` |
| `customheader` | custom header property a script writes to the message log | `customheader:OrderId` |
| `pd` | literal Partner Directory parameter `PID:ID` (`:ID` when only the ID is literal) | `pd:SAP_SYSTEM_001:Identity` |
| `odata_entity` | `<host>/<entity set>` an OData or SuccessFactors OData receiver reads or writes; `SuccessFactors/<entity set>` for SuccessFactors without host; attributes: `version` (V2, V4), `operations` (all flows), `host`, `entitySet`. A host that cannot be resolved makes an entity of its own flow (`…@<flow>`, `unresolved`) | `odata_entity:s4.example.com/A_SalesOrder`, `odata_entity:SuccessFactors/User` |
| `idoc_type` | IDoc type (basic type or extension) a flow with an IDoc channel handles | `idoc_type:ORDERS05`, `idoc_type:ZORDERS05` |
| `component` | an adapter (`adapter/<name>[/<message protocol>]/<direction>`) or step (`step/<name>`) in all versions; name like "HTTP receiver", "OData receiver (OData V2)"; attributes: `kind`, `component`, `direction`, `transportProtocol`, `messageProtocol`, `variant` (cmdVariantUri without version), `versions` (version: flows, newest first), `newest`, `behind` (flows on an older version than the newest in use) and, with a component catalogue from the tenant's editor next to the discovery (`cpictl components import`), `offered` (the tenant's version) and `outdated` (flows below it) | `component:adapter/HTTP/Receiver`, `component:adapter/OData/OData V2/Receiver`, `component:step/GroovyScript` |
| `mapping` | a flow's mapping file (message mapping, XSLT, operation mapping) by content hash (the same file in several flows is one node), or a message mapping artifact a step references (`artifact: true`) | `mapping:9c1e0a7b2d4f`, `mapping:Shared_OrderMapping` |
| `value_mapping` | value mapping `<agency>/<identifier>` a script looks up with literal arguments (`getMappedValue`) | `value_mapping:SAP/Country` |

## Edges

| Type | From → to |
|------|-----------|
| `contains` | package → iflow |
| `exposes` | iflow → endpoint it is started by |
| `calls` | iflow → endpoint of another flow it sends to (ProcessDirect, JMS, or an HTTPS or SOAP sender) |
| `sends_to` | iflow → iflow, derived: the caller's `calls` endpoint is the other flow's `exposes` endpoint (`via` names it) |
| `calls_system` | iflow → system |
| `uses_credential` | iflow → credential |
| `uses_script` | iflow → script |
| `sets_header`, `sets_property` | iflow → header / property |
| `logs_header` | script → customheader |
| `reads_pd` | iflow → pd |
| `reads_odata` | iflow → odata_entity, operation Query or Read (`via` is the operation) |
| `writes_odata` | iflow → odata_entity, operation Create, Update, Merge, Patch, Delete, Function Import or `$batch` (`via` is the operation) |
| `receives_idoc` | iflow → idoc_type, the flow has an IDoc sender channel (`via`: where the type was found) |
| `sends_idoc` | iflow → idoc_type, the flow has an IDoc receiver channel (`via`: where the type was found) |
| `uses_component` | iflow → component, with the flow's `version` of it |
| `uses_mapping` | iflow → mapping (`via`: the step that references a mapping artifact) |
| `uses_value_mapping` | iflow → value_mapping |

`exposes`, `calls`, `calls_system`, `reads_odata` and `writes_odata` carry the `adapter`.

## Versions of adapters and steps

Every adapter and step a flow uses is a `component` node, its version on the `uses_component` edge.

- Which flows use the HTTP receiver, and in which version: `graph_neighbors` on
  `component:adapter/HTTP/Receiver` with `direction: "in"`; each edge has `version`.
- Where versions differ: `graph_search` with `types: ["component"]`; `versions` lists them,
  `behind` counts flows on an older one.
- Against the tenant: import the editor's component catalogue once (`cpictl components import`,
  [components.md](components.md)) into `.cpi/components.json`; the next discover marks `offered` and
  `outdated`. lint's `outdated-component` lists the same per flow.

## OData and IDoc

Discovery reads OData and IDoc channels beyond their address (`iflows[].receivers[].odata`,
`.idoc`; the same on `triggers` for senders):

- **OData** (OData V2/V4 receiver, SuccessFactors OData V2/V4, OData senders): `version`,
  `operation`, `resourcePath` and `entitySet`, `queryOptions` and their keys, `paging` and
  `pageSize`, `batch`, the `edmx` file under `edmx/` the channel was built from (named after the
  service URL), and the `host`.
- **IDoc**: `direction`, the address `path` (`/sap/bc/srt/idoc`), a literal `sapClient`, the
  `contentType`.

The IDoc adapter does not name the IDoc type, so discovery takes it from the flow's content
(`iflows[].idocTypes`, each with its `sources`): XPaths `/<TYPE>/IDOC`, `IDOCTYP` conditions and
payloads in steps and router conditions, and mappings and schemas that contain the control record
`EDI_DC40` (a name like `ORDERS05` or `ZORDERS05` in the file name, a schema's root element). A
flow with types but without an IDoc channel (e.g. a mapping flow behind ProcessDirect) gets no
IDoc edges; `graph_search` still finds it through its `idocTypes` attribute.

The graph links only OData receivers to entities, and only when the entity set and the operation
are known: a `{{parameter}}` resource path without a value or a computed operation gives no edge.

## Addresses and parameters

Addresses are often externalised (`{{Billing_Address}}`). Discovery resolves them with the
value in the flow's `parameters.prop`; the edge then says `via: "parameter Billing_Address"`.
That is the value of the downloaded design time. A value set on the tenant with *Configure*
(or `cpictl configure`) can differ, and the graph does not see it.

An address that cannot be resolved (no value, or computed at runtime with `${...}`) gets an
endpoint node of its own flow (`endpoint:ProcessDirect:{{X}}@Orders_In`, attribute
`unresolved`). Two flows are never linked just because they use the same parameter name.

## Several repositories

Teams that keep their content in separate repositories get one graph over all of them with a
repeated `--dir`, without copying anything:

```
cpictl discover --dir team-a=../team-a/packages --dir team-b=../team-b/packages
```

- Each package, flow and collection script carries its folder's label as attribute `source`
  (also `source` per package and flow in `discovery.json`). Without a label (`--dir ../team-a/packages`)
  the label is the folder name of the repository (the nearest parent with `.git`). A single `--dir`
  without a label has no sources, as before.
- Flows of different sources are linked like any others (`sends_to` through ProcessDirect, JMS and HTTP
  addresses), so a path or a caller in another team's repository shows up.
- `cpictl graph search --source team-a` (MCP: `graph_search {source: ["team-a"]}`) lists only the nodes
  of those sources; `graph neighbors` and `graph path` print `[source]` after each node of one.
- A package or flow ID that two sources have stops the discovery, naming them. `--allow-duplicates`
  keeps both: the graph then names those nodes `<source>/<id>` (`iflow:team-a/Orders_In`).
- Symbolic links to package folders are followed, so a folder of links works as well.

## A shared catalogue

An agent that works in one team's repository keeps `--root` there and can still search every
team's content: a pipeline builds a combined graph (see above) into a separate folder, and the server
joins it to the local graph:

```
cpictl mcp --root . --graph ../catalogue/.cpi/graph.json
cpictl graph path Orders_In Billing_In --graph ../catalogue/.cpi/graph.json
```

The local graph wins for the nodes it has (the current state of the team's own flows); the extra
graphs add the rest. Every node says where it came from (`graph`: `local` or the file). Extra graphs
are read only, and only from the command line or the configuration: a tool argument cannot name a
file outside `--root`.

### From the cpictl gateway

A gateway that serves the shared graph can be read directly: give the URL instead of a file. Every
developer then reads the same graph with the login they already use, and nobody keeps a copy current
by hand. The gateway serves its catalogue's graph at `/v1/catalog/graph.json` (cpictl-gateway after v0.3.0);
the flow pages next to it are read with `cpictl catalog` and `catalog_doc` ([catalog.md](catalog.md)).

```
cpictl graph search billing --gateway https://gw.example.com/t/dev --graph https://gw.example.com/v1/catalog/graph.json
cpictl mcp --root . --gateway https://gw.example.com/t/dev --graph https://gw.example.com/v1/catalog/graph.json
```

- The graph is fetched with your gateway token (`cpictl auth login`, else `CPICTL_GATEWAY_TOKEN`), and **only**
  from the gateway's own origin (scheme, host and port of `gateway`). A URL on any other host is refused
  before any request: it gets neither the token nor a request. Redirects are not followed. `https://` is
  required (plain `http://` only for localhost).
- The graph is cached per user (`<user cache dir>/cpictl/graphs`, readable by you only; a folder that belongs to
  another user is refused). Within `--graph-max-age` (default 15m) it is used without a request; after that cpictl
  asks the gateway again with `If-None-Match`, and a `304` keeps the copy. `cpictl mcp` fetches at start and
  refreshes when a graph tool runs after the max age, without a restart.
- Gateway not reachable: the cached copy is used, with a warning (cpictl waits at most 5 s for the gateway to
  answer when it has one; once it answers, a large graph has up to 60 s to download). No copy either: the graph is
  left out with a warning and the local graph still works. After a failed request the gateway is not asked again
  for a minute. A URL with a query string is refused.
- The response must be a graph (JSON with `nodes`) of at most 256 MiB. Nodes say where they came from with the
  URL (`graph` attribute).

## Limits

- The graph shows what the last discovery saw. Run discover again after changes; on a shared
  tenant, a discovery limited with `--package-ids` only links the flows of those packages
  (calls to other packages end at an endpoint without a flow behind it).
- ProcessDirect and JMS addresses link flows, and full addresses of the runtime: `https://<host>/http/orders/in` is the
  HTTPS sender `/orders/in`, `/cxf/...` a SOAP sender. The host is not compared, as the content does not name the
  runtime: a flow that calls the same path on another tenant is linked too. Senders of other adapters are not linked. OData entities and IDoc types relate flows
  that work on the same data; they do not mean that one calls the other.
- A Partner Directory reference whose partner ID is decided at runtime (`pd:${property.partner}:Mapping:Binary`, or a Groovy
  `getParameter` call with a variable) is the node `pd::Mapping`. One whose parameter ID is computed is not in the graph;
  `pd_dependencies` lists it for local content.
- `cpictl graph build` creates the graph from an existing `discovery.json`. Files from older
  cpictl versions lack receiver addresses and Partner Directory references, so discover again
  for the full graph. Without `graph.json`, the tools build the graph from `discovery.json` in
  the same folder.
