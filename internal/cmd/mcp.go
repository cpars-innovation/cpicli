package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/cpars-innovation/cpicli/pkg/atomicfile"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/cpars-innovation/cpicli/internal/catalogfetch"
	"github.com/cpars-innovation/cpicli/internal/config"
	"github.com/cpars-innovation/cpicli/internal/graphfetch"
	"github.com/cpars-innovation/cpicli/internal/logger"
	"github.com/cpars-innovation/cpicli/internal/mcp"
	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/cpars-innovation/cpicli/internal/skillfetch"
	"github.com/cpars-innovation/cpicli/internal/skills"
	"github.com/cpars-innovation/cpicli/pkg/mask"
	"github.com/cpars-innovation/cpicli/pkg/ops"
	"github.com/cpars-innovation/cpicli/pkg/scope"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

// annotationNoEnvelope marks commands that own stdout (no JSON envelope).
const annotationNoEnvelope = "cpicli/no-envelope"

func NewMCPCommand(version string) *cobra.Command {
	c := &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server (stdio) for AI agents",
		Long: `Run a Model Context Protocol server on stdin/stdout.

The server uses the same tenant settings as every other command (flags,
CPICTL_* environment variables or cpictl.yaml). stdout carries the
protocol only; logs go to stderr as JSON lines.

Tools: list packages, artifacts, resources and parameters; create packages;
download, upload, validate, guideline check, deploy, undeploy (requires
confirm=true); runtime status and endpoints; send test messages; message logs,
steps, attachments and persisted messages; discovery of existing content;
pd_deploy (dry run unless dry_run=false). See docs/mcp.md.

send_test_message uses the --runtime-* credentials (default: the API
credentials), see 'cpictl send --help'.

Local paths given to tools are resolved against --root and may not leave it.

Limit the tools per server, e.g. for a QA or production tenant:
  --read-only                     no tool that changes the tenant or sends messages
  --tools list_*,get_*            only matching tools
  --disable-tools undeploy,pd_*   everything except these
  --opt-in delete_artifact        also offer an opt-in tool (unlock_artifact, delete_*), keeping the rest
  --toolset build,test            only the tools of these tasks
  --dynamic-toolsets              start with only help, doctor and the toolset tools
  --all-tools                     list every tool from the start (clients without tools/list_changed)

By default the server lists the core tools (help, doctor, toolsets, packages,
artifacts, runtime status, message logs, trace tree) and the agent enables the
other toolsets as it needs them (enable_toolset; the client must support
tools/list_changed). --toolset, --tools, --dynamic-toolsets and --all-tools
choose the tools instead.
  --mode discover|operate|develop|full presets (combined with the above, the most
                                  restrictive wins)
Also as CPICTL_MODE, CPICTL_TOOLSET, CPICTL_DYNAMIC_TOOLSETS, CPICTL_ALL_TOOLS, CPICTL_READ_ONLY, CPICTL_TOOLS, CPICTL_DISABLE_TOOLS, CPICTL_OPT_IN. Disabled tools are not
listed; a call to one is an error result (errorCategory usage) that says why; a
pattern that matches no tool is an error.

Branch policy (optional, off by default):
  --branch-policy .cpi/branch-policy.yaml
                                  refuse tenant changes (errorCategory branch_readonly) while a
                                  repository is on a read-only branch; checked on every call

Loop policy (the model cannot change it):
  --loop-required                 tenant tools are refused (errorCategory loop_required)
                                  until loop_start opened a loop
  --loop-max-iterations, --loop-max-deploys, --loop-max-same-errors, --loop-max-minutes
                                  the highest limits loop_start accepts (higher: usage error);
                                  they also lower the defaults

Masking (on by default): message bodies and message error texts are withheld
(a placeholder with their size) and business keys read ••••; --send-payloads
sends them, masked. Every result passes the value masker: personal data (IBAN,
e-mail, phone, payment card), secret shapes (JWT, Bearer/Basic, private keys,
credentials and signatures in URLs) and values of sensitive names (authorization,
cookie, password, secret, token, credential, API key) read ••••. --mask-pattern
adds name patterns, --mask-config rules (docs/ai-agents.md). A write tool refuses
an argument that carries ••••. Local paths in results are relative to --root.
All flags can also be set in cpictl.yaml (e.g. loop-required: true) or as
CPICTL_* environment variables.`,
		Example: `  # Claude Code / any MCP client configuration
  {"mcpServers": {"cpi": {"command": "cpictl", "args": ["mcp", "--root", "/path/to/repo"],
    "env": {"CPICTL_TMN_HOST": "...", "CPICTL_OAUTH_HOST": "...",
            "CPICTL_OAUTH_CLIENTID": "...", "CPICTL_OAUTH_CLIENTSECRET": "..."}}}}`,
		SilenceUsage: true,
		Annotations:  map[string]string{annotationNoEnvelope: "true", annotationNoStats: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			// stdout is the protocol channel: logs always as JSON lines on stderr
			logger.Init(cmd.ErrOrStderr(), true, viper.GetBool("debug"))

			mode := config.GetString(cmd, "mode")
			versionMode, err := versioningMode(cmd)
			if err != nil {
				return err
			}
			root := config.GetString(cmd, "root")
			// model files are rewritten in place (layout, lint --fix, normalisation):
			// a link in the root must not lead such a write outside it
			if err := atomicfile.Confine(root); err != nil {
				return err
			}
			defer func() { _ = atomicfile.Confine("") }()
			ledger := mcp.NewLedger(root)
			ledger.Policy = mcp.LoopPolicy{Required: config.GetBool(cmd, "loop-required"), Caps: mcp.LoopLimits{
				MaxIterations: config.GetInt(cmd, "loop-max-iterations"), SameErrorLimit: config.GetInt(cmd, "loop-max-same-errors"),
				WallClockMinutes: config.GetInt(cmd, "loop-max-minutes"), MaxDeploys: config.GetInt(cmd, "loop-max-deploys")}}
			for name, v := range map[string]int{"loop-max-iterations": ledger.Policy.Caps.MaxIterations, "loop-max-same-errors": ledger.Policy.Caps.SameErrorLimit,
				"loop-max-minutes": ledger.Policy.Caps.WallClockMinutes, "loop-max-deploys": ledger.Policy.Caps.MaxDeploys} {
				if v < 0 {
					return output.Usagef("--%s must not be negative (0: no cap)", name)
				}
			}
			maskPatterns := stringListSetting(cmd, "mask-pattern")
			redactPayloads := config.GetBool(cmd, "redact-payloads") && !config.GetBool(cmd, "send-payloads")
			maskCfg, _, err := loadMaskConfig(config.GetString(cmd, "mask-config"))
			if err != nil {
				return err
			}
			maskCfg, masker, err := gatewayMaskConfig(cmd, maskCfg)
			if err != nil {
				return err
			}
			gatewayMode := config.GetString(cmd, "gateway") != ""
			if gatewayMode && !redactPayloads {
				log.Warn().Msg("--send-payloads is ignored in gateway mode: payloads and error texts stay withheld")
				redactPayloads = true
			}
			redactor, err := mcp.NewRedactor(root, maskPatterns, redactPayloads, masker)
			if err != nil {
				return output.Usagef("invalid --mask-pattern: %v", err)
			}
			redactor.Config = maskCfg
			maskingControl := config.GetString(cmd, "masking-control")
			if !slices.Contains(mcp.MaskingControls, maskingControl) {
				return output.Usagef("--masking-control must be one of %s", strings.Join(mcp.MaskingControls, ", "))
			}
			if gatewayMode && maskingControl == mcp.MaskingFull {
				log.Warn().Msg("--masking-control full is not available in gateway mode: tighten applies")
				maskingControl = mcp.MaskingTighten
			}
			if !redactPayloads {
				fmt.Fprintln(cmd.ErrOrStderr(), "cpictl mcp: message payloads and error texts are sent to the client (--send-payloads); values are still masked")
			}
			graphs := stringListSetting(cmd, "graph")
			fetcher := graphFetcher(cmd)
			fetcher.Resolve(cmd.Context(), graphs) // fetch the URLs at start; warns about those it cannot read
			skillCatalog, skillFetcher := gatewaySkills(cmd)
			defer skillFetcher.Stop()
			exe := tenantExecuter(cmd)
			levels := mcp.NewLogLevelReverter(exe)
			all := ledger.Wrap(mcp.Tools(mcp.Config{
				Exe:          exe,
				LogLevels:    levels,
				Root:         config.GetString(cmd, "root"),
				PollInterval: time.Duration(config.GetInt(cmd, "poll-interval")) * time.Second,
				MaxChecks:    config.GetInt(cmd, "max-checks"),
				TenantHost:   tenantTarget(cmd),

				NewEndpointExecuter: endpointExecuter(cmd),
				DenyFullSync:        mode == "develop",
				Versioning:          versionMode,
				CacheTTL:            time.Duration(config.GetInt(cmd, "cache-ttl")) * time.Second,
				Tier:                config.GetString(cmd, "tier"),
				AllowProduction:     config.GetBool(cmd, "allow-production"),
				ResolveGraphs: func(ctx context.Context) []ops.ExtraGraph {
					return fetcher.Resolve(ctx, graphs)
				},
				Catalog: mcpCatalog(cmd),
			}))
			var branchPolicy *mcp.BranchPolicy
			if file := config.GetString(cmd, "branch-policy"); file != "" {
				if branchPolicy, err = mcp.LoadBranchPolicy(file, root, config.GetString(cmd, "tier")); err != nil {
					return err
				}
				all = branchPolicy.Wrap(all)
				d := branchPolicy.Decide()
				log.Info().Bool("readOnly", d.ReadOnly).Strs("reasons", d.Reasons).Msgf("Branch policy %s", file)
			}
			readOnly, _ := cmd.Flags().GetBool("read-only")
			filter := mcp.ToolFilter{ReadOnly: readOnly, Allow: config.GetStringSlice(cmd, "tools"), Deny: config.GetStringSlice(cmd, "disable-tools"),
				OptIn: config.GetStringSlice(cmd, "opt-in")}
			toolsets := config.GetStringSlice(cmd, "toolset")
			dynamic := config.GetBool(cmd, "dynamic-toolsets")
			allTools := config.GetBool(cmd, "all-tools")
			if allTools && dynamic {
				return output.Usagef("--all-tools and --dynamic-toolsets exclude each other")
			}
			// by default the core tools are listed and the rest on demand;
			// a tool selection of the user's lists exactly that
			onDemand := !allTools && !dynamic && len(toolsets) == 0 && len(filter.Allow) == 0
			dynamic = dynamic || onDemand
			if len(toolsets) > 0 && !dynamic {
				names, err := mcp.ToolsetTools(toolsets)
				if err != nil {
					return err
				}
				filter.Allow = append(filter.Allow, names...)
			}
			tools, removedTools, err := mcp.ApplyFiltersWithReasons(all, mode, filter)
			if err != nil {
				return err
			}
			// tools the access scope can never allow (the local one, and in
			// gateway mode the user's scope from the gateway) are not offered
			scopes := []*scope.Scope{activeScope}
			if gw := config.GetString(cmd, "gateway"); gw != "" {
				scopes = append(scopes, gatewayScopeForMCP(cmd, gw))
			}
			var byScope []mcp.RemovedTool
			tools, byScope = mcp.ScopeFilter(tools, scopes...)
			removedTools = append(removedTools, byScope...)
			if len(tools) == 0 {
				return output.Usagef("the access scope leaves no tools")
			}
			var removed []string
			reasons := map[string]string{}
			for _, r := range removedTools {
				removed = append(removed, r.Name)
				reasons[r.Name] = r.Reason
			}
			if len(removed) > 0 {
				log.Info().Msgf("Tools disabled by configuration: %s", strings.Join(removed, ", "))
			}
			// help reports the tools that are really available, so it is added after filtering
			var server *mcp.Server
			help := mcp.HelpInfo{Scope: activeScope, Tools: tools, Removed: removed, Reasons: reasons, Mode: mode, ReadOnly: readOnly,
				Commands: commandInfos(cmd.Root()), Loop: ledger.Policy, MaskPatterns: maskPatterns, RedactPayloads: redactPayloads,
				ServerInstructions: mcp.ModeInstructions(mode) + mcp.LoopPolicyInstructions(ledger.Policy), BranchPolicy: branchPolicy,
				Skills: skillCatalog}
			if branchPolicy != nil {
				help.ServerInstructions += branchPolicy.Instructions()
			}
			if dynamic {
				help.ActiveToolsets = func() []string { return server.EnabledToolsets() }
			}
			help.Listed = func(name string) bool { return server.IsListed(name) }
			tools = append(tools, mcp.HelpTool(help),
				mcp.ContentTool(func() *mcp.ContentStore { return server.Contents() }, func() string { return root }, redactor.Withholding))
			for _, t := range mcp.MaskingTools(func() *mcp.Redactor { return redactor }, maskingControl) {
				if t.Name != "set_masking" || maskingControl != mcp.MaskingFixed {
					tools = append(tools, t)
				}
			}
			var instructions string
			if len(toolsets) > 0 && !dynamic {
				// only the parts of these toolsets, and no list of the many
				// tools they leave out: smaller, and nothing to plan around
				instructions = mcp.ToolsetInstructions(toolsets) + help.ServerInstructions +
					"\n\nToolset: " + strings.Join(toolsets, ", ") + ". Only the tools of these tasks are available; call help to see them."
				if readOnly {
					instructions += " This server is read-only: it cannot change the tenant or send messages; ask the user to make changes."
				}
			} else if dynamic {
				// the parts of the toolsets enabled later come with
				// enable_toolset's result
				instructions = mcp.FilteredInstructions(mcp.ToolsetInstructions(toolsets), filter, removed) + help.ServerInstructions
			} else {
				instructions = mcp.FilteredInstructions(mcp.Instructions, filter, removed) + help.ServerInstructions
			}
			switch {
			case onDemand:
				instructions += mcp.OnDemandInstructions()
			case dynamic:
				instructions += mcp.DynamicInstructions()
			}
			server = mcp.NewServer("cpicli", version, instructions, tools)
			server.Removed, server.Redactor, server.Root = reasons, redactor, root
			server.Skills = skillCatalog
			server.FullResults = config.GetBool(cmd, "full-results")
			server.VerboseResults = config.GetBool(cmd, "verbose-results")
			server.StructuredContent = config.GetBool(cmd, "structured-content")
			if onDemand {
				// a client that loads tool schemas on demand itself gets
				// every tool, and the instructions of the tasks by help
				all := mcp.FilteredInstructions(mcp.ToolsetInstructions(nil), filter, removed) + help.ServerInstructions + mcp.TaskInstructionsIndex()
				if err := server.UseOnDemandTools(nil, all); err != nil {
					return err
				}
			} else if dynamic {
				if err := server.UseDynamicToolsets(toolsets); err != nil {
					return err
				}
			}
			log.Info().Bool("dynamicToolsets", dynamic).Msgf("MCP server started with %d tools", len(tools))
			err = server.Serve(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
			// time-boxed log levels (TRACE) are set back when the server stops
			levels.RevertAll()
			return err
		},
	}
	c.Flags().String("root", ".", "Directory that local paths of tool calls are confined to")
	addVersioningFlag(c)
	c.Flags().Int("poll-interval", 10, "Default seconds between deploy/undeploy status checks")
	c.Flags().Int("max-checks", 30, "Default maximum number of deploy/undeploy status checks")
	c.Flags().Int("cache-ttl", 60, "Seconds list_packages and list_artifacts results are reused (0: no cache); any tool that changes the tenant clears them")
	c.Flags().String("mode", "", "Preset: discover (read-only), operate (read tools + set_log_level), develop (all tools, no pd_deploy full_sync), full (all tools, no restrictions)")
	c.Flags().Bool("read-only", false, "Offer only tools that do not change the tenant or trigger processing")
	c.Flags().StringSlice("tools", nil, "Offer only these tools (names or patterns such as list_*)")
	c.Flags().StringSlice("toolset", nil, "Offer only the tools of these tasks: "+strings.Join(mcp.ToolsetNames(), ", ")+" (combined with --tools; the mode still applies)")
	c.Flags().Bool("full-results", false, "Return results as the CLI prints them: no lean fields, empty values and columns (payloads are still stored and shown by reference)")
	c.Flags().Bool("verbose-results", false, "Return every result in the envelope {ok, exitCode, durationMs, result} (default: the result alone; errors as {errorCategory, error, exitCode})")
	c.Flags().Bool("structured-content", false, "Also send each result as structuredContent, in the verbose envelope (for SDK clients that read it)")
	c.Flags().Bool("all-tools", false, "List every tool from the start (about 26,000 tokens per turn), for clients that do not reload the tool list on tools/list_changed. Default: the core tools, the rest on demand (enable_toolset)")
	c.Flags().Bool("dynamic-toolsets", false, "List only help, doctor, list_toolsets and enable_toolset at the start; the agent enables the toolsets it needs (the client must support tools/list_changed). --toolset then names the toolsets enabled at the start. The listing is not an access limit: tools the server offers can be called before their toolset is enabled; limit access with --mode, --tools, --read-only or an access scope")
	c.Flags().StringSlice("opt-in", nil, "Also offer these opt-in tools (exact names: unlock_artifact, delete_*), without limiting the other tools as --tools does")
	c.Flags().StringSlice("disable-tools", nil, "Do not offer these tools (names or patterns); wins over --tools")
	c.Flags().String("branch-policy", "", "Policy file (YAML or JSON): tools that change the tenant are refused while a repository under --root is on a read-only branch (off without it)")
	c.Flags().Bool("loop-required", false, "Refuse tools that change the tenant or trigger processing (errorCategory loop_required) while no loop is open (loop_start)")
	c.Flags().Int("loop-max-iterations", 0, "Highest max_iterations loop_start accepts (0: no cap); also lowers the default")
	c.Flags().Int("loop-max-deploys", 0, "Highest max_deploys loop_start accepts (0: no cap); also lowers the default")
	c.Flags().Int("loop-max-same-errors", 0, "Highest same_error_limit loop_start accepts (0: no cap); also lowers the default")
	c.Flags().Int("loop-max-minutes", 0, "Highest wall_clock_minutes loop_start accepts (0: no cap); also lowers the default")
	c.Flags().StringArray("graph", nil, "Also read this graph (repeatable, read-only): a file (e.g. a shared catalogue of every team's content), or an https:// URL on the cpictl gateway (--gateway), fetched with your gateway login and cached (--graph-max-age); a file may be outside --root. The graph tools search and connect the local graph and these, the local graph winning for the nodes it has; each node says which graph it came from")
	c.Flags().Bool("gateway-skills", true, "With a gateway (--gateway): also serve the skills the gateway offers you, next to cpictl's own (a skill of cpictl wins on a name clash). Fetched with your gateway login, checked against their digests and cached; refreshed in the background after --skills-max-age")
	c.Flags().Duration("skills-max-age", skillfetch.DefaultMaxAge, "Ask the gateway for its skills again after this long (a conditional request; no restart needed)")
	c.Flags().Duration("catalog-max-age", catalogfetch.DefaultMaxAge, "With a gateway (--gateway): catalog_doc uses a cached catalogue page for this long, then asks again (a conditional request)")
	c.Flags().Duration("graph-max-age", graphfetch.DefaultMaxAge, "Refresh a --graph URL when a graph tool runs after this long (a conditional request; no restart needed)")
	c.Flags().StringArray("mask-pattern", nil, "Also mask the values of names (headers, properties, attributes, parameters) matching this regular expression (case-insensitive; repeatable)")
	c.Flags().Bool("redact-payloads", true, "Withhold message bodies (test message responses, attachments, message store entries, trace payloads, data store entries, variables) and message error texts, and mask business keys (default on; see --send-payloads)")
	c.Flags().String("masking-control", mcp.MaskingTighten, "How far the MCP client may change masking with set_masking: tighten (only more masking, the default), full (everything; for a client that keeps the tool from its agent, e.g. CPI Studio or the gateway), fixed (no changes)")
	c.Flags().Bool("send-payloads", false, "Send message bodies and error texts to the client (masked by the value masker): turns --redact-payloads off")
	addRuntimeAuthFlags(c)
	return c
}

// stringListSetting returns a repeatable string flag. A YAML list in the
// config file is read as a list (bindFlags sets the flag to the list's text
// form, "[a b]").
func stringListSetting(cmd *cobra.Command, name string) []string {
	vals, _ := cmd.Flags().GetStringArray(name)
	if list, ok := viper.Get(name).([]any); ok && len(vals) == 1 && vals[0] == fmt.Sprintf("%v", list) {
		vals = make([]string, 0, len(list))
		for _, x := range list {
			vals = append(vals, fmt.Sprint(x))
		}
	}
	return vals
}

// gatewayScopeForMCP is the user's scope on the profile's SAP tenant, from
// the gateway's /whoami, read once at start (a policy change shows after a
// restart). nil when it cannot be read: the gateway still decides each call.
func gatewayScopeForMCP(cmd *cobra.Command, gw string) *scope.Scope {
	who, err := fetchWhoAmI(cmd, gw)
	if err != nil {
		log.Warn().Err(err).Msg("the gateway's /whoami could not be read: all tools are offered, the gateway decides each call")
		return nil
	}
	t, ok := who.Tenants[gatewayTenant(gw)]
	if !ok || t.Scope == nil {
		// nothing granted on this SAP tenant
		return &scope.Scope{Version: 1}
	}
	return t.Scope
}

// gatewayMaskConfig keeps a mask config from taking masking away in gateway
// mode: every built-in detector stays on, the config can only add names and
// rules (cpicli#75).
func gatewayMaskConfig(cmd *cobra.Command, c mask.Config) (mask.Config, *mask.Masker, error) {
	if config.GetString(cmd, "gateway") != "" && c.BuiltIns != nil {
		log.Warn().Msg("builtIns of --mask-config are ignored in gateway mode: every detector stays on")
		c.BuiltIns = nil
	}
	m, err := mask.New(c)
	if err != nil {
		return c, nil, output.Usage(fmt.Errorf("masking rules: %w", err))
	}
	return c, m, nil
}

// loadMaskConfig reads a --mask-config file (YAML or JSON); "" masks with
// every built-in detector.
func loadMaskConfig(file string) (mask.Config, *mask.Masker, error) {
	var c mask.Config
	if file == "" {
		return c, mask.Default(), nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return c, nil, output.Usagef("--mask-config: %v", err)
	}
	// unknown keys are errors: a misspelt "Names:" or "builtins:" would drop
	// rules silently (cpicli#75); JSON is YAML too
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return c, nil, output.Usagef("--mask-config %s: %v", file, err)
	}
	m, err := mask.New(c)
	if err != nil {
		return c, nil, output.Usagef("--mask-config %s: %v", file, err)
	}
	return c, m, nil
}

// gatewaySkills returns the skills the MCP server serves: cpictl's own and,
// with a gateway and --gateway-skills, the gateway's. The cached ones are
// read at start; the gateway is asked in the background, so a slow
// gateway never holds the server up.
func gatewaySkills(cmd *cobra.Command) (*skills.Catalog, *skillfetch.Fetcher) {
	gw := config.GetString(cmd, "gateway")
	if gw == "" || !config.GetBool(cmd, "gateway-skills") {
		return nil, nil
	}
	maxAge, _ := cmd.Flags().GetDuration("skills-max-age")
	f := &skillfetch.Fetcher{Gateway: gw, Token: gatewayToken(cmd), MaxAge: maxAge}
	f.LoadCached()
	f.Available()
	return &skills.Catalog{Extra: func(context.Context) []skills.Extra { return f.Available() }}, f
}
