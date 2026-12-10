// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH
// Author: Tom Handal <thandal@roblox.com>
// Author: Johannes Edmeier <johannes.edmeier@steadybit.com>

package extcontainer

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/opencontainers/runtime-spec/specs-go"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_commons/network"
	"github.com/steadybit/action-kit/go/action_kit_commons/network/dnsinject"
	"github.com/steadybit/action-kit/go/action_kit_commons/ociruntime"
	"github.com/steadybit/action-kit/go/action_kit_sdk"
	"github.com/steadybit/extension-container/config"
	"github.com/steadybit/extension-container/extcontainer/container/types"
	"github.com/steadybit/extension-kit/extbuild"
	"github.com/steadybit/extension-kit/extutil"
)

var _ action_kit_sdk.Action[DNSErrorInjectionState] = (*dnsErrorInjectionAction)(nil)
var _ action_kit_sdk.ActionWithStatus[DNSErrorInjectionState] = (*dnsErrorInjectionAction)(nil)
var _ action_kit_sdk.ActionWithStop[DNSErrorInjectionState] = (*dnsErrorInjectionAction)(nil)

var (
	dnsInjectHandles     = map[string]dnsinject.DNSInject{}
	dnsInjectHandlesLock sync.Mutex
)

type DNSErrorInjectionState struct {
	ExecutionId string
	ContainerID string
}

type dnsErrorInjectionAction struct {
	ociRuntime ociruntime.OciRuntime
	client     types.Client
}

func NewNetworkDNSErrorInjectionAction(r ociruntime.OciRuntime, client types.Client) action_kit_sdk.Action[DNSErrorInjectionState] {
	return &dnsErrorInjectionAction{ociRuntime: r, client: client}
}

func (a *dnsErrorInjectionAction) NewEmptyState() DNSErrorInjectionState {
	return DNSErrorInjectionState{}
}

func (a *dnsErrorInjectionAction) Describe() action_kit_api.ActionDescription {
	return action_kit_api.ActionDescription{
		Id:          fmt.Sprintf("%s.network_dns_error_injection", BaseActionID),
		Label:       "DNS error injection",
		Description: "Inject DNS errors (NXDOMAIN/SERVFAIL/TIMEOUT) into DNS queries using eBPF.",
		Version:     extbuild.GetSemverVersionStringOrUnknown(),
		Icon:        new(dnsErrorInjectIcon),
		TargetSelection: &action_kit_api.TargetSelection{
			TargetType:         targetID,
			SelectionTemplates: &targetSelectionTemplates,
		},
		Technology:  new("Container"),
		Category:    new("Network"),
		Kind:        action_kit_api.Attack,
		TimeControl: action_kit_api.TimeControlExternal,
		Status: new(action_kit_api.MutatingEndpointReferenceWithCallInterval{
			CallInterval: new("2s"),
		}),
		Widgets: new([]action_kit_api.Widget{
			action_kit_api.MarkdownWidget{
				Type:        action_kit_api.ComSteadybitWidgetMarkdown,
				Title:       "DNS error injection statistics",
				MessageType: "dns_stats_markdown",
				Append:      false,
			},
		}),
		Parameters: dnsErrorInjectionParameters(),
	}
}

func (a *dnsErrorInjectionAction) Prepare(ctx context.Context, state *DNSErrorInjectionState, request action_kit_api.PrepareActionRequestBody) (*action_kit_api.PrepareResult, error) {
	container, _, err := getContainerTarget(ctx, a.client, *request.Target)
	if err != nil {
		return nil, err
	}
	containerId := RemovePrefix(container.Id())

	processInfo, err := getProcessInfoForContainer(ctx, a.ociRuntime, containerId, specs.NetworkNamespace)
	if err != nil {
		return nil, err
	}

	if isUsingHostNetwork(processInfo.Namespaces) {
		if config.Config.DisallowHostNetwork {
			return &action_kit_api.PrepareResult{
				Error: &action_kit_api.ActionKitError{
					Title:  "Container is using host network",
					Detail: new("This is disallowed by your system administrators."),
					Status: extutil.Ptr(action_kit_api.Failed),
				},
			}, nil
		}
		if extutil.ToBool(request.Config["failOnHostNetwork"]) {
			return &action_kit_api.PrepareResult{
				Error: &action_kit_api.ActionKitError{
					Title:  "Container is using host network",
					Detail: new("The container uses the host network, and \"Fail on host network\" is turned on."),
					Status: extutil.Ptr(action_kit_api.Failed),
				},
			}, nil
		}
	}

	opts, err := parseDNSInjectOpts(request.Config)
	if err != nil {
		return nil, err
	}

	sidecarId := fmt.Sprintf("%s-%s", request.ExecutionId.String()[24:], containerId[:min(8, len(containerId))])
	handle, err := dnsinject.NewProcess(ctx, a.ociRuntime, processInfo, sidecarId, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to create dns-inject process: %w", err)
	}

	state.ExecutionId = request.ExecutionId.String()
	state.ContainerID = containerId

	dnsInjectHandlesLock.Lock()
	dnsInjectHandles[state.ExecutionId] = handle
	dnsInjectHandlesLock.Unlock()

	return &action_kit_api.PrepareResult{}, nil
}

func (a *dnsErrorInjectionAction) Start(_ context.Context, state *DNSErrorInjectionState) (*action_kit_api.StartResult, error) {
	handle, ok := getDNSInjectHandle(state.ExecutionId)
	if !ok {
		return nil, fmt.Errorf("no dns-inject handle found for execution %s", state.ExecutionId)
	}

	if err := handle.Start(); err != nil {
		return nil, fmt.Errorf("failed to start dns-inject: %w", err)
	}

	return &action_kit_api.StartResult{}, nil
}

func (a *dnsErrorInjectionAction) Status(_ context.Context, state *DNSErrorInjectionState) (*action_kit_api.StatusResult, error) {
	handle, ok := getDNSInjectHandle(state.ExecutionId)
	if !ok {
		return unknownExecutionStatus(), nil
	}

	if exited, err := handle.Exited(); exited {
		removeDNSInjectHandle(state.ExecutionId)
		errMsg := "dns-inject exited unexpectedly"
		if err != nil {
			errMsg = fmt.Sprintf("dns-inject failed: %v", err)
		}
		return &action_kit_api.StatusResult{
			Completed: true,
			Error: &action_kit_api.ActionKitError{
				Title:  errMsg,
				Status: extutil.Ptr(action_kit_api.Errored),
			},
		}, nil
	}

	metrics, err := handle.Metrics()
	if err != nil {
		return &action_kit_api.StatusResult{Completed: false}, nil
	}

	return &action_kit_api.StatusResult{
		Completed: false,
		Messages:  new(formatDNSMetricsMessages(metrics)),
	}, nil
}

func (a *dnsErrorInjectionAction) Stop(_ context.Context, state *DNSErrorInjectionState) (*action_kit_api.StopResult, error) {
	handle, ok := getDNSInjectHandle(state.ExecutionId)
	if !ok {
		return nil, nil
	}
	removeDNSInjectHandle(state.ExecutionId)

	if err := handle.Stop(); err != nil {
		log.Warn().Err(err).Str("execution_id", state.ExecutionId).Msg("failed to stop dns-inject")
	}

	return nil, nil
}

// helpers

func dnsErrorInjectionParameters() []action_kit_api.ActionParameter {
	return []action_kit_api.ActionParameter{
		{
			Name:         "duration",
			Label:        "Duration",
			Description:  new("How long should the DNS errors be injected?"),
			Type:         action_kit_api.ActionParameterTypeDuration,
			DefaultValue: new("30s"),
			Required:     new(true),
			Order:        new(0),
		},
		{
			Name:         "dnsErrorType",
			Label:        "DNS error type",
			Description:  new("Which DNS errors to inject? Multiple types can be selected for random injection."),
			Type:         action_kit_api.ActionParameterTypeStringArray,
			DefaultValue: new("[\"NXDOMAIN\"]"),
			Required:     new(true),
			Options: new([]action_kit_api.ParameterOption{
				action_kit_api.ExplicitParameterOption{Label: "NXDOMAIN", Value: "NXDOMAIN"},
				action_kit_api.ExplicitParameterOption{Label: "SERVFAIL", Value: "SERVFAIL"},
				action_kit_api.ExplicitParameterOption{Label: "TIMEOUT", Value: "TIMEOUT"},
			}),
			Order: new(1),
		},
		{
			Name:        "hostname",
			Label:       "DNS hostnames",
			Description: new("Restrict injection to DNS queries whose name matches one of these hostnames exactly (case-insensitive; IDN and underscores allowed, e.g. _dmarc.example.com). If empty, all queries on the matching DNS server ports/CIDRs are affected."),
			Type:        action_kit_api.ActionParameterTypeStringArray,
			Required:    new(false),
			Order:       new(2),
		},
		{
			Name:         "port",
			Label:        "DNS server port",
			Description:  new("Port (or range) the DNS server listens on (typically 53). Only DNS traffic to/from this port is intercepted."),
			Type:         action_kit_api.ActionParameterTypeString,
			DefaultValue: new("53"),
			Required:     new(false),
			Order:        new(3),
		},
		{
			Name:        "cidr",
			Label:       "DNS server CIDRs",
			Description: new("IP CIDRs of the DNS server(s). Only queries destined for these IPs are affected. If empty, all DNS traffic on the matching port is affected."),
			Type:        action_kit_api.ActionParameterTypeStringArray,
			Required:    new(false),
			Order:       new(4),
		},
		{
			Name:         "failOnHostNetwork",
			Label:        "Fail on host network",
			Description:  new("Should the action fail if the container is using host network?"),
			Type:         action_kit_api.ActionParameterTypeBoolean,
			DefaultValue: new("true"),
			Required:     new(true),
			Order:        new(100),
		},
	}
}

func parseDNSInjectOpts(config map[string]any) (dnsinject.Opts, error) {
	errorTypeStrings := extutil.ToStringArray(config["dnsErrorType"])
	if len(errorTypeStrings) == 0 {
		return dnsinject.Opts{}, fmt.Errorf("at least one DNS error type must be selected")
	}

	var errorTypes []dnsinject.ErrorType
	for _, s := range errorTypeStrings {
		switch s {
		case "NXDOMAIN":
			errorTypes = append(errorTypes, dnsinject.ErrorTypeNXDOMAIN)
		case "SERVFAIL":
			errorTypes = append(errorTypes, dnsinject.ErrorTypeSERVFAIL)
		case "TIMEOUT":
			errorTypes = append(errorTypes, dnsinject.ErrorTypeTimeout)
		default:
			return dnsinject.Opts{}, fmt.Errorf("invalid DNS error type: %s", s)
		}
	}

	portStr := extutil.ToString(config["port"])
	if portStr == "" {
		portStr = "53"
	}
	portRange, err := network.ParsePortRange(portStr)
	if err != nil {
		return dnsinject.Opts{}, fmt.Errorf("invalid port: %w", err)
	}

	var cidrs []net.IPNet
	cidrStrings := extutil.ToStringArray(config["cidr"])
	for _, s := range cidrStrings {
		cidr, err := network.ParseCIDR(s)
		if err != nil {
			return dnsinject.Opts{}, fmt.Errorf("invalid CIDR %q: %w", s, err)
		}
		cidrs = append(cidrs, *cidr)
	}

	hostnames := extutil.ToStringArray(config["hostname"])

	return dnsinject.Opts{
		ErrorTypes: errorTypes,
		CIDRs:      cidrs,
		PortRange:  portRange,
		Hostnames:  hostnames,
	}, nil
}

func formatDNSMetricsMessages(metrics *dnsinject.Metrics) []action_kit_api.Message {
	markdown := fmt.Sprintf(`### Packets Processed
- **Total Packets:** %d
- **DNS Requests Matched:** %d
- **Hostname Filtered:** %d

### Injections by Type
- **NXDOMAIN:** %d
- **SERVFAIL:** %d
- **TIMEOUT:** %d
- **Total Injected:** %d`,
		metrics.Seen,
		metrics.DnsMatched,
		metrics.HostnameFiltered,
		metrics.InjectedNxdomain,
		metrics.InjectedServfail,
		metrics.InjectedTimeout,
		metrics.Injected,
	)

	return []action_kit_api.Message{
		{
			Message:   markdown,
			Timestamp: new(time.Now()),
			Type:      new("dns_stats_markdown"),
		},
	}
}

func getDNSInjectHandle(executionId string) (dnsinject.DNSInject, bool) {
	dnsInjectHandlesLock.Lock()
	defer dnsInjectHandlesLock.Unlock()
	h, ok := dnsInjectHandles[executionId]
	return h, ok
}

func removeDNSInjectHandle(executionId string) {
	dnsInjectHandlesLock.Lock()
	defer dnsInjectHandlesLock.Unlock()
	delete(dnsInjectHandles, executionId)
}
