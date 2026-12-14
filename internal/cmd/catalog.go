package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/cpars-innovation/cpicli/internal/catalogfetch"
	"github.com/cpars-innovation/cpicli/internal/config"
	"github.com/cpars-innovation/cpicli/internal/output"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func NewCatalogCommand() *cobra.Command {
	c := &cobra.Command{
		Use:   "catalog",
		Short: "Read the system catalogue of the cpictl gateway",
		Long: `Read the system catalogue the cpictl gateway serves (gateway, --gateway or a
gateway profile): one generated page per flow (docs/flows/<flow id>.md:
description, triggers, receivers, parameters, scripts, callers and callees
across teams, reuse status, the owning team's guide), overviews
(docs/README.md, docs/reuse.md, docs/dependencies.md, docs/systems.md, package
pages under docs/<team>/) and manifest.json, graph.json and discovery.json.

Files are fetched with your gateway login (cpictl auth login, else
CPICTL_GATEWAY_TOKEN), only from the gateway, and cached per user: within
--max-age no request is made, after it a conditional one. When the gateway
cannot be reached the cached copy is used with a warning. A file you may not
read answers like a missing one. For the graph, cpictl graph --graph <gateway
URL>/v1/catalog/graph.json joins it with your own.`,
		Example: `  cpictl catalog list
  cpictl catalog get docs/flows/Orders_In.md
  cpictl catalog get --flow iflow:Orders_In
  cpictl catalog get manifest.json --output json`,
		Annotations: map[string]string{annotationOffline: "true"},
	}
	c.PersistentFlags().Duration("max-age", catalogfetch.DefaultMaxAge, "Use a cached file without asking the gateway again for this long (then a conditional request)")

	get := &cobra.Command{
		Use:          "get [PATH]",
		Short:        "Print a catalogue file (docs/….md, manifest.json, graph.json, discovery.json)",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		Annotations:  map[string]string{annotationOffline: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			flow, _ := cmd.Flags().GetString("flow")
			var p string
			switch {
			case flow != "" && len(args) == 1:
				return output.Usagef("give a PATH or --flow, not both")
			case flow != "":
				var err error
				if p, err = catalogfetch.FlowPath(flow); err != nil {
					return output.Usagef("%v", err)
				}
			case len(args) == 1:
				p = args[0]
			default:
				return output.Usagef("give a PATH (e.g. docs/README.md) or --flow")
			}
			if err := catalogfetch.CheckPath(p); err != nil {
				return output.Usagef("%v", err)
			}
			d, err := catalogFetcher(cmd).Get(cmd.Context(), p)
			if err != nil {
				return err
			}
			if config.GetString(cmd, "output") == output.FormatJSON {
				res := map[string]any{"path": d.Path, "bundle": d.ETag, "fetched": d.Fetched, "content": string(d.Data)}
				if d.Stale != "" {
					res["stale"] = d.Stale
				}
				output.SetResult(cmd.Context(), res)
				return nil
			}
			_, err = cmd.OutOrStdout().Write(forTerminal(cmd, d.Data))
			return err
		},
	}
	get.Flags().String("flow", "", "Read the page of this flow: its artifact id or graph node id iflow:<id> (docs/flows/<id>.md)")

	list := &cobra.Command{
		Use:          "list",
		Short:        "List the catalogue's pages (from manifest.json, else docs/README.md)",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		Annotations:  map[string]string{annotationOffline: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			ix, err := catalogFetcher(cmd).List(cmd.Context())
			if err != nil {
				return err
			}
			if config.GetString(cmd, "output") == output.FormatJSON {
				res := map[string]any{"files": ix.Files}
				if ix.Readme != nil {
					res["readme"] = string(ix.Readme.Data)
				}
				if ix.Stale != "" {
					res["stale"] = ix.Stale
				}
				output.SetResult(cmd.Context(), res)
				return nil
			}
			if ix.Readme != nil {
				_, err = cmd.OutOrStdout().Write(forTerminal(cmd, ix.Readme.Data))
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(forTerminal(cmd, []byte(strings.Join(ix.Files, "\n")))))
			return err
		},
	}
	c.AddCommand(get, list)
	return c
}

// forTerminal drops the control characters other than tab, newline and
// carriage return (C0, DEL, C1) and the format characters but ZWNJ and ZWJ
// (bidi controls, zero-width spaces, tags) when stdout is a terminal: the pages are the
// teams' content, and an escape sequence in one must not drive the terminal.
// Piped output stays byte for byte.
func forTerminal(cmd *cobra.Command, b []byte) []byte {
	f, ok := cmd.OutOrStdout().(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return b
	}
	return stripControl(b)
}

func stripControl(b []byte) []byte {
	return []byte(strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return r
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			return -1
		case r == 0x200c || r == 0x200d:
			return r // ZWNJ, ZWJ: they join letters and emoji
		case unicode.Is(unicode.Cf, r):
			return -1 // format characters: bidi controls reorder what the terminal shows, the others are invisible
		}
		return r
	}, string(b)))
}

// catalogFetcher reads the gateway's catalogue with the gateway token, from
// the gateway only (cpicli#106).
func catalogFetcher(cmd *cobra.Command) *catalogfetch.Fetcher {
	maxAge, _ := cmd.Flags().GetDuration("max-age")
	gw := config.GetString(cmd, "gateway")
	if gw == "" {
		log.Debug().Msg("catalog: no gateway set")
	}
	return &catalogfetch.Fetcher{Gateway: gw, MaxAge: maxAge, Token: gatewayToken(cmd)}
}

// mcpCatalog is catalog_doc's reader: with a gateway only.
func mcpCatalog(cmd *cobra.Command) func(ctx context.Context, p string) (*catalogfetch.Doc, error) {
	gw := config.GetString(cmd, "gateway")
	if gw == "" {
		return nil
	}
	maxAge, _ := cmd.Flags().GetDuration("catalog-max-age")
	f := &catalogfetch.Fetcher{Gateway: gw, MaxAge: maxAge, Token: gatewayToken(cmd)}
	return f.Get
}
