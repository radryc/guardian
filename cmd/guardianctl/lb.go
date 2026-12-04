package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/radryc/guardian/internal/cli/command"
	cliformat "github.com/radryc/guardian/internal/cli/format"
	"github.com/radryc/guardian/internal/cli/output"
	"github.com/radryc/guardian/internal/traffic"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func lbListCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("lb list", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	providerFlag := flags.String("provider", "", "filter by provider: aws,gcp,kubernetes,lb-edge")
	sourceFlag := flags.String("source", "", "filter by source: managed,observed,registry")
	partitionFlag := flags.String("partition", "", "filter by partition")
	queryFlag := flags.String("q", "", "substring filter on name, scope, location, endpoint, partition, intent, or asset")
	return &command.Command{Description: "List load balancers across cloud providers, Kubernetes, and lb-edge", Flags: flags, Run: func(ctx context.Context, _ []string) error {
		inventory, err := traffic.List(ctx, store, traffic.Options{
			Providers:  traffic.ParseProviders(splitCSV(*providerFlag)),
			Sources:    traffic.ParseSources(splitCSV(*sourceFlag)),
			Partitions: splitCSV(*partitionFlag),
			Query:      strings.TrimSpace(*queryFlag),
			Edge:       traffic.EdgeConfigFromEnv(),
		})
		if err != nil {
			return err
		}
		if printer.Format == cliformat.FormatJSON {
			printer.PrintJSON(inventory)
			return nil
		}
		rows := make([][]string, 0, len(inventory.Records))
		for _, record := range inventory.Records {
			rows = append(rows, []string{
				string(record.Provider),
				record.Scope,
				record.Location,
				record.Name,
				string(record.Kind),
				string(record.Source),
				record.Status,
				record.Endpoint,
				portsCell(record),
			})
		}
		printer.PrintTable([]string{"PROVIDER", "SCOPE", "LOCATION", "NAME", "KIND", "SOURCE", "STATUS", "ENDPOINT", "PORTS"}, rows)
		return nil
	}}
}

func lbActionCommand(action string, store guardianapi.Store, printer *output.Printer) *command.Command {
	action = strings.ToLower(strings.TrimSpace(action))
	flags := flag.NewFlagSet("lb "+action, flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	idFlag := flags.String("id", "", "record id or name")
	backendFlag := flags.String("backend", "", "backend target ip:port (default: whole route)")
	reasonFlag := flags.String("reason", "", "reason recorded on a drain")
	ttlFlag := flags.String("ttl", "", "drain TTL such as 2h, or 0 for no expiry")
	return &command.Command{Description: describeLBAction(action), Flags: flags, Run: func(ctx context.Context, args []string) error {
		selector := strings.TrimSpace(*idFlag)
		if selector == "" && len(args) > 0 {
			selector = strings.TrimSpace(args[0])
		}
		if selector == "" {
			return fmt.Errorf("an id or name is required: guardianctl lb %s <id|name>", action)
		}
		backendIP, backendPort, err := parseBackendTarget(*backendFlag)
		if err != nil {
			return err
		}

		inventory, err := traffic.List(ctx, store, traffic.Options{Edge: traffic.EdgeConfigFromEnv()})
		if err != nil {
			return err
		}
		matches := matchRecords(inventory.Records, selector)
		switch len(matches) {
		case 0:
			return fmt.Errorf("load balancer %q not found", selector)
		case 1:
		default:
			ids := make([]string, 0, len(matches))
			for _, record := range matches {
				ids = append(ids, record.ID)
			}
			sort.Strings(ids)
			return fmt.Errorf("load balancer %q is ambiguous; use the full id: %s", selector, strings.Join(ids, ", "))
		}
		record := matches[0]
		if record.Provider != traffic.ProviderLBEdge {
			return fmt.Errorf("lb %s is only supported for lb-edge records; provider %s requires a provider-specific action", action, record.Provider)
		}
		port := int32(0)
		if len(record.Listeners) > 0 {
			port = record.Listeners[0].Port
		}
		if port <= 0 {
			return fmt.Errorf("record %q has no external port", record.Name)
		}
		cfg := traffic.EdgeConfigFromEnv()
		if cfg == nil {
			return fmt.Errorf("lb-edge is not configured; set LB_EDGE_URL and LB_EDGE_TOKEN")
		}
		result, err := traffic.EdgeAction(ctx, *cfg, traffic.EdgeActionRequest{
			Action:      action,
			Port:        port,
			BackendIP:   backendIP,
			BackendPort: backendPort,
			Reason:      strings.TrimSpace(*reasonFlag),
			TTL:         strings.TrimSpace(*ttlFlag),
		})
		if err != nil {
			return err
		}
		if printer.Format == cliformat.FormatJSON {
			printer.PrintJSON(result)
			return nil
		}
		target := fmt.Sprintf("route %d", port)
		if backendIP != "" {
			target = fmt.Sprintf("backend %s:%d on route %d", backendIP, backendPort, port)
		}
		status, _ := result["status"].(string)
		printer.PrintText("%s %s: %s\n", action, target, emptyCell(status))
		return nil
	}}
}

func describeLBAction(action string) string {
	if action == "drain" {
		return "Drain an lb-edge route or backend from the unified inventory"
	}
	return "Restore a drained lb-edge route or backend from the unified inventory"
}

func parseBackendTarget(raw string) (string, int32, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0, nil
	}
	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		return "", 0, fmt.Errorf("invalid --backend %q (want ip:port): %w", raw, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 {
		return "", 0, fmt.Errorf("invalid --backend port in %q", raw)
	}
	return host, int32(port), nil
}

func lbShowCommand(store guardianapi.Store, printer *output.Printer) *command.Command {
	flags := flag.NewFlagSet("lb show", flag.ContinueOnError)
	flags.SetOutput(ioDiscard{})
	idFlag := flags.String("id", "", "record id or name")
	return &command.Command{Description: "Show one load balancer from the unified inventory", Flags: flags, Run: func(ctx context.Context, args []string) error {
		selector := strings.TrimSpace(*idFlag)
		if selector == "" && len(args) > 0 {
			selector = strings.TrimSpace(args[0])
		}
		if selector == "" {
			return fmt.Errorf("an id or name is required: guardianctl lb show <id|name>")
		}

		inventory, err := traffic.List(ctx, store, traffic.Options{
			Edge: traffic.EdgeConfigFromEnv(),
		})
		if err != nil {
			return err
		}
		matches := matchRecords(inventory.Records, selector)
		switch len(matches) {
		case 0:
			return fmt.Errorf("load balancer %q not found", selector)
		case 1:
		default:
			ids := make([]string, 0, len(matches))
			for _, record := range matches {
				ids = append(ids, record.ID)
			}
			sort.Strings(ids)
			return fmt.Errorf("load balancer %q is ambiguous; use the full id: %s", selector, strings.Join(ids, ", "))
		}

		record := matches[0]
		if printer.Format == cliformat.FormatJSON {
			printer.PrintJSON(record)
			return nil
		}
		printer.PrintText("ID:        %s\n", record.ID)
		printer.PrintText("Provider:  %s\n", record.Provider)
		printer.PrintText("Kind:      %s\n", record.Kind)
		printer.PrintText("Source:    %s\n", record.Source)
		printer.PrintText("Scope:     %s\n", emptyCell(record.Scope))
		printer.PrintText("Location:  %s\n", emptyCell(record.Location))
		printer.PrintText("Status:    %s\n", emptyCell(record.Status))
		if record.Detail != "" {
			printer.PrintText("Detail:    %s\n", record.Detail)
		}
		printer.PrintText("Endpoint:  %s\n", emptyCell(record.Endpoint))
		printer.PrintText("Listeners: %s\n", listenersCell(record))
		printer.PrintText("Backends:  %s\n", backendsCell(record))
		printer.PrintText("Owner:     partition=%s intent=%s asset=%s\n", emptyCell(record.Partition), emptyCell(record.Intent), emptyCell(record.Asset))
		printer.PrintText("Evidence:  %s\n", emptyCell(record.Evidence))
		return nil
	}}
}

func matchRecords(records []traffic.Record, selector string) []traffic.Record {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return nil
	}
	exact := make([]traffic.Record, 0)
	for _, record := range records {
		if record.ID == selector || record.Name == selector {
			exact = append(exact, record)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	partial := make([]traffic.Record, 0)
	lowered := strings.ToLower(selector)
	for _, record := range records {
		if strings.Contains(strings.ToLower(record.ID), lowered) || strings.Contains(strings.ToLower(record.Name), lowered) {
			partial = append(partial, record)
		}
	}
	return partial
}

func portsCell(record traffic.Record) string {
	if len(record.Listeners) == 0 {
		return ""
	}
	ports := make([]string, 0, len(record.Listeners))
	for _, listener := range record.Listeners {
		if listener.Port <= 0 {
			continue
		}
		ports = append(ports, strconv.Itoa(int(listener.Port)))
	}
	return strings.Join(ports, ",")
}

func listenersCell(record traffic.Record) string {
	if len(record.Listeners) == 0 {
		return ""
	}
	out := make([]string, 0, len(record.Listeners))
	for _, listener := range record.Listeners {
		protocol := listener.Protocol
		if protocol == "" {
			protocol = "tcp"
		}
		value := protocol
		if listener.Port > 0 {
			value += ":" + strconv.Itoa(int(listener.Port))
		}
		if listener.Name != "" && listener.Name != protocol {
			value += " (" + listener.Name + ")"
		}
		if listener.TLS {
			value += " tls"
		}
		out = append(out, value)
	}
	return strings.Join(out, ", ")
}

func backendsCell(record traffic.Record) string {
	if len(record.Backends) == 0 {
		return ""
	}
	out := make([]string, 0, len(record.Backends))
	for _, backend := range record.Backends {
		value := backend.Target
		if backend.State != "" && backend.State != "unknown" {
			value += " (" + backend.State + ")"
		}
		out = append(out, value)
	}
	return strings.Join(out, ", ")
}

func emptyCell(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
