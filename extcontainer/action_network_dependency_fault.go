// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package extcontainer

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/opencontainers/runtime-spec/specs-go"
	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_commons/network"
	"github.com/steadybit/action-kit/go/action_kit_commons/network/netfault"
	"github.com/steadybit/action-kit/go/action_kit_commons/network/nsrunner"
	"github.com/steadybit/action-kit/go/action_kit_commons/network/proxyfault"
	"github.com/steadybit/action-kit/go/action_kit_commons/ociruntime"
	"github.com/steadybit/action-kit/go/action_kit_sdk"
	"github.com/steadybit/extension-container/config"
	"github.com/steadybit/extension-container/extcontainer/container/types"
	"github.com/steadybit/extension-container/extcontainer/flags"
	"github.com/steadybit/extension-kit/extbuild"
	"github.com/steadybit/extension-kit/extutil"
)

// dependencyFaultSpec describes one proxy-based dependency-fault action. The
// three actions (delay / HTTP abort / connection reset) share all interception
// and lifecycle logic and differ only by this spec — mirroring the per-fault
// action split of the istio extension.
type dependencyFaultSpec struct {
	id          string
	label       string
	description string
	extraParams []action_kit_api.ActionParameter
	buildFault  func(cfg map[string]any) (proxyfault.Fault, error)
	// cleartextHTTPOnly marks a fault that can only act on cleartext HTTP (the
	// L7 status injection). It drops 443 from the default intercept ports and
	// makes Prepare reject an explicit 443, since HTTPS/TLS cannot be aborted
	// without terminating TLS.
	cleartextHTTPOnly bool
	// decryptsHTTPS marks a fault that needs the requests inside TLS to apply
	// per request: with an interception CA configured, the proxy decrypts
	// matched HTTPS for it.
	decryptsHTTPS bool
	// hint, when set, is rendered as an action-level hint in the UI (spanning all
	// parameters) — e.g. warning that the synthesized status/body is HTTP-only.
	hint *action_kit_api.ActionHint
}

var latencyFaultSpec = dependencyFaultSpec{
	id:          "network_dependency_latency",
	label:       "Slow outgoing HTTP(s) dependency",
	description: "Add latency to calls to a specific dependency, selected at L7 by hostname (TLS SNI / HTTP Host). Works over HTTPS and for CDN/cloud endpoints with shared or rotating IPs — slows one named dependency, unlike \"Delay outgoing traffic\", which slows all traffic to an IP.",
	extraParams: []action_kit_api.ActionParameter{
		{
			Name: "delay", Label: "Latency", Description: extutil.Ptr("Latency to add before forwarding to the dependency."),
			Type: action_kit_api.ActionParameterTypeDuration, DefaultValue: extutil.Ptr("500ms"), Required: extutil.Ptr(true), Order: extutil.Ptr(3),
		},
		{
			Name:        "resetExisting",
			Label:       "Reset existing connections",
			Description: extutil.Ptr("Reset existing keep-alive/pooled connections at start so they reconnect through the proxy and feel the latency immediately. Off: only new connections are affected."),
			Type:        action_kit_api.ActionParameterTypeBoolean, DefaultValue: extutil.Ptr("true"), Required: extutil.Ptr(false), Order: extutil.Ptr(4),
		},
	},
	buildFault: func(cfg map[string]any) (proxyfault.Fault, error) {
		d := time.Duration(extutil.ToInt64(cfg["delay"])) * time.Millisecond
		if d <= 0 {
			return proxyfault.Fault{}, fmt.Errorf("delay must be greater than 0")
		}
		return proxyfault.Fault{Latency: d}, nil
	},
	decryptsHTTPS: true,
}

var httpAbortFaultSpec = dependencyFaultSpec{
	id:          "network_dependency_http_response",
	label:       "Intercept outgoing HTTP request",
	description: "Intercept a specific dependency's cleartext HTTP requests and return a synthesized HTTP response (L7) — a status code, and optionally a custom body, headers and a delay — selected at L7 by Host header. Cleartext HTTP only; for HTTPS dependencies use \"Slow outgoing HTTP(s) dependency\" or the L7 mode of \"Reset TCP/HTTP(s) connection\".",
	extraParams: []action_kit_api.ActionParameter{
		{
			Name: "httpStatus", Label: "Response status", Description: extutil.Ptr("HTTP status code to return."),
			Type: action_kit_api.ActionParameterTypeInteger, DefaultValue: extutil.Ptr("503"), Required: extutil.Ptr(true), Order: extutil.Ptr(3),
		},
		{
			Name: "responseHeaders", Label: "Response headers", Description: extutil.Ptr("Headers to return (e.g. Content-Type, Retry-After)."),
			Type: action_kit_api.ActionParameterTypeKeyValue, Required: extutil.Ptr(false), Order: extutil.Ptr(4), Group: extutil.Ptr(groupResponseDetails),
		},
		{
			Name: "responseBody", Label: "Response body", Description: extutil.Ptr("Body to return. Empty returns a default message. Content-Length is set automatically."),
			Type: action_kit_api.ActionParameterTypeTextarea, Required: extutil.Ptr(false), Order: extutil.Ptr(5), Group: extutil.Ptr(groupResponseDetails),
		},
		{
			Name: "responseDelay", Label: "Response delay (ms)", Description: extutil.Ptr("Delay before returning the response, e.g. to mimic a slow-then-failing dependency."),
			Type: action_kit_api.ActionParameterTypeInteger, DefaultValue: extutil.Ptr("0"), Required: extutil.Ptr(false), Order: extutil.Ptr(6), MinValue: extutil.Ptr(0), Group: extutil.Ptr(groupResponseDetails),
		},
	},
	buildFault: func(cfg map[string]any) (proxyfault.Fault, error) {
		status := int(extutil.ToInt64(cfg["httpStatus"]))
		if status < 100 || status > 599 {
			return proxyfault.Fault{}, fmt.Errorf("httpStatus must be within [100,599], got %d", status)
		}
		var headers map[string]string
		if cfg["responseHeaders"] != nil {
			h, err := extutil.ToKeyValue(cfg, "responseHeaders")
			if err != nil {
				return proxyfault.Fault{}, fmt.Errorf("invalid responseHeaders: %w", err)
			}
			headers = h
		}
		// Response Delay reuses the proxy's latency stage, which runs before the
		// synthesized response is written — so the client waits, then gets the fake
		// response.
		delay := time.Duration(extutil.ToInt64(cfg["responseDelay"])) * time.Millisecond
		return proxyfault.Fault{HTTPStatus: status, HTTPBody: extutil.ToString(cfg["responseBody"]), HTTPHeaders: headers, Latency: delay}, nil
	},
	cleartextHTTPOnly: true,
	decryptsHTTPS:     true,
	hint: &action_kit_api.ActionHint{
		Type:    action_kit_api.HintWarning,
		Content: "Response status and body apply to **cleartext HTTP only** — HTTPS (port 443) isn't supported.",
	},
}

// resetFaultSpec is not registered as a standalone action: the L7 connection
// reset is exposed through the "Reset TCP Connection" attack's L7 checkbox,
// which drives a dependencyFaultAction built from this spec.
var resetFaultSpec = dependencyFaultSpec{
	id:          "network_dependency_reset",
	label:       "Reset TCP connection (L7)",
	description: "Reset (RST) connections to a specific dependency, selected at L7 by hostname (TLS SNI / HTTP Host).",
	buildFault: func(map[string]any) (proxyfault.Fault, error) {
		return proxyfault.Fault{Reset: true}, nil
	},
	decryptsHTTPS: true,
}

var _ action_kit_sdk.Action[DependencyFaultState] = (*dependencyFaultAction)(nil)
var _ action_kit_sdk.ActionWithStatus[DependencyFaultState] = (*dependencyFaultAction)(nil)
var _ action_kit_sdk.ActionWithStop[DependencyFaultState] = (*dependencyFaultAction)(nil)

type proxyHandle struct {
	proxy   proxyfault.Proxy
	opts    proxyfault.Opts
	sidecar ociruntime.LinuxProcessInfo
	id      string
	// upstreamCAs are the custom CA paths holding a certificate when the attack
	// was prepared, for the tip on failed forwards.
	upstreamCAs []string
	// upstreamTipLogged makes that tip appear once per execution.
	upstreamTipLogged atomic.Bool
}

var (
	dependencyFaultHandles     = map[string]*proxyHandle{}
	dependencyFaultHandlesLock sync.Mutex
)

type DependencyFaultState struct {
	ExecutionId string
}

type dependencyFaultAction struct {
	ociRuntime ociruntime.OciRuntime
	client     types.Client
	spec       dependencyFaultSpec
}

func NewNetworkDelayDependencyAction(r ociruntime.OciRuntime, client types.Client) action_kit_sdk.Action[DependencyFaultState] {
	return &dependencyFaultAction{ociRuntime: r, client: client, spec: latencyFaultSpec}
}

func NewNetworkHttpAbortDependencyAction(r ociruntime.OciRuntime, client types.Client) action_kit_sdk.Action[DependencyFaultState] {
	return &dependencyFaultAction{ociRuntime: r, client: client, spec: httpAbortFaultSpec}
}

func (a *dependencyFaultAction) NewEmptyState() DependencyFaultState {
	return DependencyFaultState{}
}

func (a *dependencyFaultAction) Describe() action_kit_api.ActionDescription {
	return action_kit_api.ActionDescription{
		Id:          fmt.Sprintf("%s.%s", BaseActionID, a.spec.id),
		Label:       a.spec.label,
		Description: a.description(),
		Hint:        a.hint(),
		Version:     extbuild.GetSemverVersionStringOrUnknown(),
		TargetSelection: &action_kit_api.TargetSelection{
			TargetType:         targetID,
			SelectionTemplates: &targetSelectionTemplates,
		},
		Technology:  extutil.Ptr("Container"),
		Category:    extutil.Ptr("Network"),
		Kind:        action_kit_api.Attack,
		TimeControl: action_kit_api.TimeControlExternal,
		Status: extutil.Ptr(action_kit_api.MutatingEndpointReferenceWithCallInterval{
			CallInterval: extutil.Ptr("2s"),
		}),
		Widgets: extutil.Ptr([]action_kit_api.Widget{
			action_kit_api.MarkdownWidget{
				Type:        action_kit_api.ComSteadybitWidgetMarkdown,
				Title:       "Dependency fault statistics",
				MessageType: dependencyStatsMessageType,
				Append:      false,
			},
		}),
		ParameterGroups: new([]action_kit_api.ParameterGroup{dependencyTrafficFilterGroup}),
		Parameters:      a.parameters(),
	}
}

func (a *dependencyFaultAction) parameters() []action_kit_api.ActionParameter {
	params := append(commonDependencyParameters(a.percentageDescription()), a.spec.extraParams...)
	// Only meaningful when the proxy decrypts HTTPS and so opens its own TLS
	// connection to the dependency.
	if a.spec.decryptsHTTPS && config.Config.TLSInterceptEnabled() {
		params = append(params, flags.UpstreamSkipVerifyParameter(16))
	}
	return params
}

// dependencyStatsMessageType ties the Status messages to the Markdown widget.
const dependencyStatsMessageType = "dependency_fault_stats_markdown"

// tlsInterceptCA returns the CA to hand the proxy, or nil to leave HTTPS
// untouched. A synthesized response needs it to act on HTTPS at all, and a
// latency or a reset to delay or reset every request rather than once per
// connection.
//
// A CA that is configured but unreadable is an error rather than a silent
// downgrade: quietly falling back would let HTTPS traffic flow untouched while
// the operator believes it is being faulted.
func (a *dependencyFaultAction) tlsInterceptCA(ports []uint16) (*proxyfault.TLSInterceptCA, error) {
	if !a.spec.decryptsHTTPS || !config.Config.TLSInterceptEnabled() {
		return nil, nil
	}
	// Only needed to decrypt 443 (or HTTPS on any port, when every port is
	// captured). Reading it for a cleartext-only scope would let a broken CA
	// mount break port-80 attacks that never wanted interception.
	if len(ports) > 0 && !slices.Contains(ports, uint16(443)) {
		return nil, nil
	}
	// Read at attack time rather than cached at startup, so replacing the Secret
	// takes effect on the next attack without restarting the extension.
	certPEM, err := os.ReadFile(config.Config.TLSInterceptCaCert)
	if err != nil {
		return nil, fmt.Errorf("cannot read the configured TLS interception CA certificate: %w", err)
	}
	keyPEM, err := os.ReadFile(config.Config.TLSInterceptCaKey)
	if err != nil {
		return nil, fmt.Errorf("cannot read the configured TLS interception CA key: %w", err)
	}
	// An empty half is silently dropped further down the chain, which would leave
	// HTTPS spliced through untouched while the UI claims interception is on —
	// the exact silent no-op this path exists to avoid.
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return nil, fmt.Errorf("the configured TLS interception CA is empty (%s / %s)",
			config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey)
	}
	// Readable and non-empty is not enough. The startup check only logs, so a CA
	// that is corrupt or whose halves do not match — mid-rotation, say — reaches
	// here; without this it would surface as a bare "transparent-proxy failed"
	// once the proxy rejected it, instead of naming the actual problem.
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return nil, fmt.Errorf("the configured TLS interception CA is not a usable certificate/key pair: %w", err)
	}
	return &proxyfault.TLSInterceptCA{
		CertPEM:      certPEM,
		KeyPEM:       keyPEM,
		LeafValidity: config.Config.TLSInterceptLeafValidity,
	}, nil
}

// description adapts the action description the same way as hint(), so an
// operator with interception configured is not told HTTPS is unsupported
// directly above a hint saying it is enabled.
func (a *dependencyFaultAction) description() string {
	if a.spec.cleartextHTTPOnly && config.Config.TLSInterceptEnabled() {
		return "Intercept a specific dependency's HTTP requests and return a synthesized HTTP response (L7) — a status code, and optionally a custom body, headers and a delay — selected at L7 by Host header or TLS SNI. HTTPS is included because an interception CA is configured; the target's workloads must trust it."
	}
	return a.spec.description
}

// percentageDescription says what Fault Probability counts. The proxy decides
// per request wherever it reads the requests — cleartext HTTP, and HTTPS when it
// decrypts it with the interception CA — and per connection otherwise.
func (a *dependencyFaultAction) percentageDescription() string {
	if a.spec.cleartextHTTPOnly && !decryptsWithCA(a.spec) {
		return "The chance that each matching request gets the fault. Every request is decided on its own, also on keep-alive connections, so over a short attack the observed rate can be above or below this value."
	}
	return "The chance that each matching request gets the fault. " + percentageScope(a.spec) + " " + observedRateHint
}

// observedRateHint says that Fault Probability is a chance, not an exact share.
const observedRateHint = "Over a short attack the observed rate can be above or below this value."

// percentageScope says what a fault's Fault Probability is decided per. Shared
// with the L7 mode of the TCP reset, so the attacks describe it the same way.
func percentageScope(spec dependencyFaultSpec) string {
	if decryptsWithCA(spec) {
		return "Every request is decided on its own, also on keep-alive connections, for cleartext HTTP and for HTTPS through the configured interception CA."
	}
	return "Per request for cleartext HTTP, per connection for HTTPS and other TCP traffic."
}

// decryptsWithCA reports whether the proxy decrypts HTTPS for the fault.
func decryptsWithCA(spec dependencyFaultSpec) bool {
	return spec.decryptsHTTPS && config.Config.TLSInterceptEnabled()
}

// httpsInterceptionHint is what decrypting HTTPS means for the workloads.
const httpsInterceptionHint = "every matched HTTPS connection is decrypted, whatever the fault probability. Workloads that don't trust the configured CA fail all their requests to the dependency. Unfaulted requests get a 502 if the extension can't verify the dependency's certificate. Mutual TLS isn't supported."

// hint adapts the action-level hint to whether HTTPS interception is available,
// so the UI never warns about a limitation that no longer applies.
func (a *dependencyFaultAction) hint() *action_kit_api.ActionHint {
	if a.spec.decryptsHTTPS && config.Config.TLSInterceptEnabled() {
		return &action_kit_api.ActionHint{
			Type:    action_kit_api.HintInfo,
			Content: "HTTPS interception is enabled: " + httpsInterceptionHint,
		}
	}
	return a.spec.hint
}

func (a *dependencyFaultAction) Prepare(ctx context.Context, state *DependencyFaultState, request action_kit_api.PrepareActionRequestBody) (*action_kit_api.PrepareResult, error) {
	opts, err := a.parseOpts(request)
	if err != nil {
		return nil, err
	}

	// Cleartext-only faults (HTTP abort) cannot act on HTTPS: the proxy would have
	// to terminate TLS to inject a status, which it deliberately does not do. Fail
	// early with a clear message rather than silently passing 443 traffic through.
	if a.spec.cleartextHTTPOnly && !config.Config.TLSInterceptEnabled() && slices.Contains(opts.Ports, uint16(443)) {
		return &action_kit_api.PrepareResult{Error: &action_kit_api.ActionKitError{
			Title:  "Port 443 can't be intercepted",
			Detail: new("\"Intercept outgoing HTTP request\" synthesizes an HTTP response, which works on cleartext HTTP only — port 443 (HTTPS/TLS) can't be modified without terminating TLS. Remove 443 from the ports, or use \"Slow outgoing HTTP(s) dependency\" or the L7 mode of \"Reset TCP/HTTP(s) connection\" for HTTPS dependencies."),
			Status: extutil.Ptr(action_kit_api.Failed),
		}}, nil
	}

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
			return &action_kit_api.PrepareResult{Error: &action_kit_api.ActionKitError{
				Title:  "Container is using host network",
				Detail: new("This is disallowed by your system administrators."),
				Status: extutil.Ptr(action_kit_api.Failed),
			}}, nil
		}
		if extutil.ToBool(request.Config["failOnHostNetwork"]) {
			return &action_kit_api.PrepareResult{Error: &action_kit_api.ActionKitError{
				Title:  "Container is using host network",
				Detail: new("The container uses the host network, and \"Fail on host network\" is turned on."),
				Status: extutil.Ptr(action_kit_api.Failed),
			}}, nil
		}
		// The extension's ports are only on the target's loopback when it shares
		// the host network; keep them reachable when localhost is intercepted.
		if opts.InterceptLoopback {
			opts.LoopbackExcludePorts = ownPorts()
		}
	}
	log.Info().
		Str("execution", request.ExecutionId.String()).
		Str("container", containerId).
		Str("scope", interceptScope(opts)).
		Uints16("loopbackExcludePorts", opts.LoopbackExcludePorts).
		Msg("preparing dependency fault")

	// Idempotent + race-safe: atomically claim the execution slot, unless another
	// active dependency fault already overlaps this target's network namespace
	// (containers in the same pod share it). Two overlapping faults in one netns
	// don't stack — the first-installed proxy captures the traffic — so fail with
	// a clear message instead of silently doing nothing.
	state.ExecutionId = request.ExecutionId.String()
	reserved, conflictWith := reserveDependencyFaultHandle(state.ExecutionId, processInfo, opts)
	if conflictWith != "" {
		return &action_kit_api.PrepareResult{Error: &action_kit_api.ActionKitError{
			Title:  "Overlapping dependency fault already active",
			Detail: new("Another dependency fault is already active on this target's network namespace with an overlapping port/CIDR scope. Two overlapping dependency faults on the same target don't stack — the first one wins. Stop it first, or scope this fault to different ports or CIDRs."),
			Status: extutil.Ptr(action_kit_api.Failed),
		}}, nil
	}
	messages := interceptionMessages(opts, a.spec.cleartextHTTPOnly)
	upstreamCAs, invalidUpstreamCAs := flags.UpstreamCustomCAs()
	messages = append(messages, flags.UpstreamTLSMessages(opts, upstreamCAs, invalidUpstreamCAs)...)
	if !opts.InterceptLoopback {
		messages = append(messages, loopbackHostnameMessages(ctx, processInfo.Pid, opts.Fault.Hosts)...)
	}
	if !reserved {
		// A reservation/handle for this execution already exists — idempotent.
		return &action_kit_api.PrepareResult{Messages: &messages}, nil
	}

	sidecarId := fmt.Sprintf("%s-%s", request.ExecutionId.String()[24:], containerId[:min(8, len(containerId))])
	proxy, err := proxyfault.NewProcess(ctx, a.ociRuntime, processInfo, sidecarId, opts)
	if err != nil {
		removeDependencyFaultHandle(state.ExecutionId)
		return nil, fmt.Errorf("failed to create transparent-proxy process: %w", err)
	}

	storeDependencyFaultHandle(state.ExecutionId, &proxyHandle{proxy: proxy, opts: opts, sidecar: processInfo, id: sidecarId, upstreamCAs: upstreamCAs})

	return &action_kit_api.PrepareResult{Messages: &messages}, nil
}

// ownPorts are the extension's ports, kept out of an intercepted localhost.
func ownPorts() []uint16 {
	ports := []uint16{config.Config.Port}
	if config.Config.HealthPort > 0 && config.Config.HealthPort != config.Config.Port {
		ports = append(ports, config.Config.HealthPort)
	}
	return ports
}

// interceptScope describes which destination ports the proxy captures, and
// whether localhost is among them.
func interceptScope(opts proxyfault.Opts) string {
	localhost := "localhost excluded"
	if opts.InterceptLoopback {
		localhost = "localhost included"
	}
	if len(opts.Ports) == 0 {
		return "all TCP ports (" + localhost + ")"
	}
	parts := make([]string, len(opts.Ports))
	for i, p := range opts.Ports {
		parts[i] = strconv.Itoa(int(p))
	}
	return "ports " + strings.Join(parts, ", ") + " (" + localhost + ")"
}

// interceptionMessages tells the execution log what the attack captures and
// what it can fault, so a run explains itself — especially when every port is
// captured, where the scope is no longer visible in the configuration.
func interceptionMessages(opts proxyfault.Opts, cleartextHTTPOnly bool) action_kit_api.Messages {
	msgs := action_kit_api.Messages{{
		Level:   extutil.Ptr(action_kit_api.Info),
		Message: fmt.Sprintf("Intercepting %s of the target; only connections to %s are faulted.", interceptScope(opts), strings.Join(opts.Fault.Hosts, ", ")),
	}}
	if opts.InterceptLoopback {
		msgs = append(msgs, action_kit_api.Message{
			Level:   extutil.Ptr(action_kit_api.Warn),
			Message: "Localhost traffic passes through the proxy: existing localhost connections may be reset when the attack starts, and are closed when it ends.",
		})
	}
	if len(opts.Ports) > 0 {
		return msgs
	}
	if cleartextHTTPOnly && opts.TLSInterceptCA == nil {
		msgs = append(msgs, action_kit_api.Message{
			Level:   extutil.Ptr(action_kit_api.Warn),
			Message: "Only cleartext HTTP is faulted; HTTPS passes through untouched because no TLS interception CA is configured.",
		})
	} else {
		msgs = append(msgs, action_kit_api.Message{
			Level:   extutil.Ptr(action_kit_api.Info),
			Message: "All outgoing TCP traffic passes through the proxy. TLS to these hostnames is faulted on any port, including non-HTTP protocols such as Kafka over TLS.",
		})
	}
	return msgs
}

func (a *dependencyFaultAction) Start(ctx context.Context, state *DependencyFaultState) (*action_kit_api.StartResult, error) {
	handle, ok := getDependencyFaultHandle(state.ExecutionId)
	if !ok {
		return nil, fmt.Errorf("no transparent-proxy handle for execution %s", state.ExecutionId)
	}
	if err := handle.proxy.Start(); err != nil {
		// The proxy never came up: drop the handle (and clean up its bundle/rules)
		// so it doesn't linger in the map and block every future fault in this
		// netns via the overlap guard.
		if h, taken := takeDependencyFaultHandle(state.ExecutionId); taken {
			a.teardown(ctx, h)
		}
		return nil, fmt.Errorf("failed to start transparent-proxy: %w", err)
	}
	return &action_kit_api.StartResult{}, nil
}

func (a *dependencyFaultAction) Status(ctx context.Context, state *DependencyFaultState) (*action_kit_api.StatusResult, error) {
	handle, ok := getDependencyFaultHandle(state.ExecutionId)
	if !ok {
		return unknownExecutionStatus(), nil
	}
	if exited, err := handle.proxy.Exited(); exited {
		// The proxy is gone; still run the out-of-band revert so a proxy that
		// died before its Guard could clean up doesn't leak interception rules.
		// take makes this single-shot even if Stop races this Status.
		if h, taken := takeDependencyFaultHandle(state.ExecutionId); taken {
			a.teardown(ctx, h)
		}
		if err != nil {
			return &action_kit_api.StatusResult{
				Completed: true,
				Error:     &action_kit_api.ActionKitError{Title: fmt.Sprintf("transparent-proxy failed: %v", err), Status: extutil.Ptr(action_kit_api.Errored)},
			}, nil
		}
		// Clean exit (e.g. the --max-duration deadman firing) is a normal
		// completion, not an error.
		return &action_kit_api.StatusResult{Completed: true}, nil
	}
	messages := dependencyStatsMessages(handle.proxy, handle.opts)
	if snap, ok := handle.proxy.Metrics(); ok {
		if tip := flags.UpstreamErrorTip(handle.opts, handle.upstreamCAs, snap.UpstreamErrors); tip != nil && handle.upstreamTipLogged.CompareAndSwap(false, true) {
			if messages == nil {
				messages = &action_kit_api.Messages{}
			}
			*messages = append(*messages, *tip)
		}
	}
	return &action_kit_api.StatusResult{
		Completed: false,
		Messages:  messages,
	}, nil
}

// dependencyStatsMessages renders the proxy's latest metrics snapshot as the
// Markdown-widget message. Returns nil (no update) until the first snapshot
// arrives.
func dependencyStatsMessages(proxy proxyfault.Proxy, opts proxyfault.Opts) *action_kit_api.Messages {
	snap, ok := proxy.Metrics()
	if !ok {
		return nil
	}
	return extutil.Ptr(action_kit_api.Messages{{
		Message:   formatDependencyStatsMarkdown(snap, opts),
		Timestamp: extutil.Ptr(time.Now()),
		Type:      extutil.Ptr(dependencyStatsMessageType),
	}})
}

func formatDependencyStatsMarkdown(s proxyfault.Snapshot, opts proxyfault.Opts) string {
	// The proxy counts every connection the interception delivered to it as
	// "matched"; the ones that matched a dependency hostname are the per-host
	// counts. With all ports captured the difference is large, so show both.
	var toDependencies int64
	for _, st := range s.PerHost {
		toDependencies += st.Matched
	}
	var b strings.Builder
	b.WriteString("### Interception\n")
	fmt.Fprintf(&b, "- **Intercepting:** %s\n", interceptScope(opts))
	// Where the proxy reads the requests (cleartext HTTP, or HTTPS it decrypts),
	// each request is rolled on its own, so a keep-alive connection carrying many
	// requests is one faulted connection; only the request counters show the
	// share of requests that was faulted. Otherwise connections are what counts.
	if s.RequestsMatched > 0 {
		fmt.Fprintf(&b, "- **Requests to a dependency hostname:** %d\n", s.RequestsMatched)
		fmt.Fprintf(&b, "- **Requests faulted:** %d (%s)\n", s.RequestsFaulted, percentOf(s.RequestsFaulted, s.RequestsMatched))
	} else {
		fmt.Fprintf(&b, "- **Connections intercepted:** %d\n", s.ConnectionsMatched)
		fmt.Fprintf(&b, "- **To a dependency hostname:** %d\n", toDependencies)
		fmt.Fprintf(&b, "- **Connections faulted:** %d\n", s.ConnectionsFaulted)
	}
	b.WriteString("\n### What was done\n")
	fmt.Fprintf(&b, "- **Latency applied:** %d\n", s.LatencyApplied)
	fmt.Fprintf(&b, "- **HTTP responses injected:** %d\n", s.HTTPResponsesInjected)
	fmt.Fprintf(&b, "- **Connections reset:** %d\n", s.ConnectionsAborted)
	fmt.Fprintf(&b, "- **Forwarded untouched:** %d\n", s.ConnectionsProxied)
	if len(s.PerHost) > 0 {
		b.WriteString("\n### By dependency\n")
		if s.RequestsMatched > 0 {
			b.WriteString("| Hostname | Connections | Faulted | Requests | Requests faulted |\n|---|---|---|---|---|\n")
		} else {
			b.WriteString("| Hostname | Matched | Faulted |\n|---|---|---|\n")
		}
		for _, h := range s.SortedHosts() {
			st := s.PerHost[h]
			if s.RequestsMatched > 0 {
				fmt.Fprintf(&b, "| %s | %d | %d | %d | %d |\n", h, st.Matched, st.Faulted, st.RequestsMatched, st.RequestsFaulted)
			} else {
				fmt.Fprintf(&b, "| %s | %d | %d |\n", h, st.Matched, st.Faulted)
			}
		}
	}
	// A rejection means the client refused the certificate we minted for it, so
	// the fault never applied. Surfacing it here is the difference between the
	// operator seeing "the CA isn't trusted" and seeing an unexplained no-op.
	if s.UpstreamErrors > 0 {
		cause := "couldn't connect to the destination"
		if flags.VerifiesUpstream(opts) {
			cause += ", or couldn't verify the dependency's certificate"
		}
		fmt.Fprintf(&b, "\n_**Forwarding failed %d time(s).** The proxy %s._\n", s.UpstreamErrors, cause)
	}
	if s.TLSInterceptRejected > 0 {
		fmt.Fprintf(&b, "\n_**%d HTTPS connection(s) rejected the injected certificate.** The target's workload must trust the configured CA — and it usually reads its truststore at startup, so it may need restarting after the CA was installed. Certificate pinning and mutual TLS cannot be intercepted._\n", s.TLSInterceptRejected)
	}
	switch {
	case s.ConnectionsMatched == 0:
		b.WriteString("\n_No connections intercepted yet. If this stays at zero, check the ports and that traffic actually flows through this network namespace._")
	case toDependencies == 0:
		b.WriteString("\n_Connections are intercepted, but none to the dependency hostnames yet. If this stays at zero, check the hostnames (matched against the TLS SNI or HTTP Host header)._")
	}
	return b.String()
}

// percentOf formats part as a percentage of total, with one decimal.
func percentOf(part, total int64) string {
	return fmt.Sprintf("%.1f%%", float64(part)*100/float64(total))
}

func (a *dependencyFaultAction) Stop(ctx context.Context, state *DependencyFaultState) (*action_kit_api.StopResult, error) {
	if h, taken := takeDependencyFaultHandle(state.ExecutionId); taken {
		a.teardown(ctx, h)
	}
	return nil, nil
}

// teardown stops the proxy and runs the idempotent out-of-band revert. The
// caller must have claimed the handle via takeDependencyFaultHandle, so teardown
// runs exactly once per execution even when Status (proxy exited) and Stop race.
func (a *dependencyFaultAction) teardown(ctx context.Context, handle *proxyHandle) {
	// Terminate the proxy: its in-process Guard tears down the interception.
	if err := handle.proxy.Stop(); err != nil {
		log.Warn().Err(err).Str("id", handle.id).Msg("failed to stop transparent-proxy")
	}

	// Belt-and-suspenders: an idempotent out-of-band revert removes the rules
	// even if the proxy was killed before its Guard could run.
	runner := nsrunner.NewRuncRunner(a.ociRuntime, nsrunner.SidecarOpts{
		TargetProcess: handle.sidecar,
		Id:            handle.id,
		Env:           []string{"XTABLES_LOCKFILE=/tmp/xtables.lock"},
	})
	if err := proxyfault.Revert(ctx, runner, handle.opts); err != nil {
		log.Warn().Err(err).Str("id", handle.id).Msg("out-of-band interception revert failed")
	}
}

// --- parameters & parsing ---

func commonDependencyParameters(percentageDescription string) []action_kit_api.ActionParameter {
	return []action_kit_api.ActionParameter{
		{
			Name: "hostname", Label: "Dependency hostnames", Description: extutil.Ptr("Apply the fault to connections to these hosts, matched by TLS SNI / HTTP Host (subdomain match)."),
			Type: action_kit_api.ActionParameterTypeStringArray, Required: extutil.Ptr(true), Order: extutil.Ptr(0),
		},
		{
			Name: "duration", Label: "Duration", Description: extutil.Ptr("How long should the fault be injected?"),
			Type: action_kit_api.ActionParameterTypeDuration, DefaultValue: extutil.Ptr("30s"), Required: extutil.Ptr(true), Order: extutil.Ptr(1),
		},
		{
			Name: "percentage", Label: "Fault probability", Description: extutil.Ptr(percentageDescription),
			Type: action_kit_api.ActionParameterTypePercentage, DefaultValue: extutil.Ptr("50"), Required: extutil.Ptr(true), Order: extutil.Ptr(2),
			MinValue: extutil.Ptr(0), MaxValue: extutil.Ptr(100),
		},
		{
			Name: "ip", Label: "Dependency IPs/CIDRs", Description: extutil.Ptr("Intercept traffic to these IP addresses or CIDR blocks. Empty intercepts all destinations. Interception is IPv4 only."),
			Type: action_kit_api.ActionParameterTypeStringArray, Required: extutil.Ptr(false), Order: extutil.Ptr(11), Advanced: extutil.Ptr(true), Group: extutil.Ptr(groupTrafficFilter),
		},
		{
			Name: "port", Label: "Dependency ports", Description: extutil.Ptr("Comma-separated destination ports to intercept. Empty intercepts all ports."),
			// No default: an attack intercepts every port unless the user narrows it.
			Type: action_kit_api.ActionParameterTypeString, Required: extutil.Ptr(false), Order: extutil.Ptr(12), Advanced: extutil.Ptr(true), Group: extutil.Ptr(groupTrafficFilter),
		},
		{
			Name: "excludeIp", Label: "Exclude IPs/CIDRs", Description: extutil.Ptr("Never intercept traffic to these IP addresses or CIDR blocks, in addition to the automatically protected agent/extension endpoints. Excludes take precedence over includes."),
			Type: action_kit_api.ActionParameterTypeStringArray, Required: extutil.Ptr(false), Order: extutil.Ptr(13), Advanced: extutil.Ptr(true), Group: extutil.Ptr(groupTrafficFilter),
		},
		{
			Name: "failOnHostNetwork", Label: "Fail on host network", Description: extutil.Ptr("Should the action fail if the container is using host network?"),
			Type: action_kit_api.ActionParameterTypeBoolean, DefaultValue: extutil.Ptr("true"), Required: extutil.Ptr(false), Order: extutil.Ptr(14),
		},
		attackLocalhostParameter(15),
	}
}

// attackLocalhostParameter opts in to intercepting localhost, which the proxy
// otherwise leaves alone whether or not ports are given.
func attackLocalhostParameter(order int) action_kit_api.ActionParameter {
	return action_kit_api.ActionParameter{
		Name:        "attackLocalhost",
		Label:       "Attack localhost traffic",
		Description: extutil.Ptr("Also intercept localhost (127.0.0.0/8), e.g. sidecars. Its connections may be reset when the attack starts and ends."),
		Type:        action_kit_api.ActionParameterTypeBoolean, DefaultValue: extutil.Ptr("false"), Required: extutil.Ptr(true), Order: extutil.Ptr(order), Advanced: extutil.Ptr(true), Group: extutil.Ptr(groupTrafficFilter),
	}
}

func (a *dependencyFaultAction) parseOpts(request action_kit_api.PrepareActionRequestBody) (proxyfault.Opts, error) {
	cfg := request.Config

	ports, err := parsePortsList(extutil.ToString(cfg["port"]))
	if err != nil {
		return proxyfault.Opts{}, err
	}

	includeCIDRs, err := parseCIDRArgs(extutil.ToStringArray(cfg["ip"]))
	if err != nil {
		return proxyfault.Opts{}, fmt.Errorf("invalid dependency CIDR: %w", err)
	}
	userProvidedCIDRs := len(includeCIDRs) > 0
	if !userProvidedCIDRs {
		includeCIDRs = network.NetAny // 0.0.0.0/0 + ::/0
	}
	// Interception is currently IPv4-only. The default NetAny is silently reduced
	// to IPv4; but if the user explicitly listed any IPv6 CIDR, error rather than
	// quietly narrowing the fault's scope below what they configured.
	filtered := filterIPv4CIDRs(includeCIDRs)
	if userProvidedCIDRs && len(filtered) < len(includeCIDRs) {
		return proxyfault.Opts{}, fmt.Errorf("dependency IPs/CIDRs include IPv6, but interception is IPv4 only; remove the IPv6 entries")
	}
	includeCIDRs = filtered

	excludeCIDRs, err := a.buildExcludes(request)
	if err != nil {
		return proxyfault.Opts{}, err
	}

	fault, err := a.spec.buildFault(cfg)
	if err != nil {
		return proxyfault.Opts{}, err
	}
	fault.Hosts = extutil.ToStringArray(cfg["hostname"])
	prob := percentageToProbability(cfg["percentage"])
	fault.Probability = &prob

	interceptCA, err := a.tlsInterceptCA(ports)
	if err != nil {
		return proxyfault.Opts{}, err
	}

	duration := time.Duration(extutil.ToInt64(cfg["duration"])) * time.Millisecond

	// resetExisting (default true) resets warm connection pools on start so the
	// fault bites immediately; NoFlush is its inverse. Specs without the parameter
	// keep the default (flush on).
	resetExisting := true
	if cfg["resetExisting"] != nil {
		resetExisting = extutil.ToBool(cfg["resetExisting"])
	}

	return proxyfault.Opts{
		ExecutionId: request.ExecutionId.String()[24:],
		// ProxyPort 0: the proxy binds an OS-chosen port and targets its own
		// interception at that exact port, avoiding a pre-allocation race.
		ProxyPort:   0,
		MaxDuration: duration + 30*time.Second, // deadman if Stop never arrives
		// Emit metrics snapshots on stdout so Status can render live intercept
		// statistics (matched/faulted per hostname).
		MetricsStdoutInterval: 1 * time.Second,
		NoFlush:               !resetExisting,
		IncludeCIDRs:          includeCIDRs,
		ExcludeCIDRs:          excludeCIDRs,
		InterceptLoopback:     extutil.ToBool(cfg["attackLocalhost"]),
		// No ports means every port: the proxy then captures all of them and
		// finds HTTP(S) by its SNI/Host wherever it runs.
		Ports: ports,
		Fault: fault,
		// nil unless a CA is configured, so HTTPS stays untouched by default.
		TLSInterceptCA: interceptCA,
		// Only applies to decrypted HTTPS, and only when the experiment asks for it.
		UpstreamInsecureSkipVerify: flags.UpstreamSkipVerify(cfg, interceptCA),
	}, nil
}

// percentageToProbability maps a 0..100 percentage to a 0..1 probability,
// clamped to [0,1]: 0% means never, 100% means always. A missing/invalid value
// falls back to 1.0 (always).
func percentageToProbability(v any) float64 {
	var pct float64
	switch n := v.(type) {
	case float64:
		pct = n
	case float32:
		pct = float64(n)
	case int:
		pct = float64(n)
	case int64:
		pct = float64(n)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil {
			return 0.5 // unparseable: fall back to the declared 50% default
		}
		pct = f
	default:
		// Unknown type: fall back to the declared 50% default rather than the
		// least-conservative "always".
		return 0.5
	}
	p := pct / 100.0
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

func (a *dependencyFaultAction) buildExcludes(request action_kit_api.PrepareActionRequestBody) ([]net.IPNet, error) {
	var nwps []network.NetWithPortRange
	restricted, err := toExcludes(getRestrictedEndpoints(request))
	if err != nil {
		return nil, err
	}
	nwps = append(nwps, restricted...)
	nwps = append(nwps, network.ComputeExcludesForOwnIpAndPorts(config.Config.Port, config.Config.HealthPort)...)

	// User excludes are a protective list — a malformed entry must error, not be
	// silently dropped (which would let faulted traffic reach a dependency the
	// user meant to protect).
	userCIDRs, err := parseCIDRArgs(extutil.ToStringArray(request.Config["excludeIp"]))
	if err != nil {
		return nil, fmt.Errorf("invalid excludeIp: %w", err)
	}
	nwps = append(nwps, network.NewNetWithPortRanges(userCIDRs, network.PortRangeAny)...)

	// Condense to bound the resulting --exclude-cidrs arg length / rule count.
	nwps = netfault.CondenseNetWithPortRange(nwps, 500)

	// proxyfault excludes are IP-only, so port-scoped restricted endpoints are
	// intentionally widened to the whole IP (safe over-exclusion). Dedupe.
	seen := make(map[string]struct{}, len(nwps))
	out := make([]net.IPNet, 0, len(nwps))
	for _, n := range nwps {
		if _, ok := seen[n.Net.String()]; ok {
			continue
		}
		seen[n.Net.String()] = struct{}{}
		out = append(out, n.Net)
	}
	return out, nil
}

// parsePortsList parses the intercept ports. An empty list is valid and means
// every port.
func parsePortsList(s string) ([]uint16, error) {
	var out []uint16
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid port %q: %w", p, err)
		}
		out = append(out, uint16(n))
	}
	return out, nil
}

// parseCIDRArgs parses each entry with the shared network.ParseCIDR (which also
// accepts bare IPs), erroring on any malformed entry so a mistyped selector is
// never silently dropped.
func parseCIDRArgs(items []string) ([]net.IPNet, error) {
	var out []net.IPNet
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		n, err := network.ParseCIDR(s)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	return out, nil
}

func getDependencyFaultHandle(executionId string) (*proxyHandle, bool) {
	dependencyFaultHandlesLock.Lock()
	defer dependencyFaultHandlesLock.Unlock()
	h, ok := dependencyFaultHandles[executionId]
	// An unfilled reservation (no proxy yet) is held by an in-flight Prepare;
	// treat it as absent so Start/Status/Stop never dereference a nil proxy.
	if h == nil || h.proxy == nil {
		return nil, false
	}
	return h, ok
}

// takeDependencyFaultHandle atomically removes and returns a filled handle, so
// exactly one of racing Status/Stop callers tears it down. An unfilled
// reservation (nil proxy) is left in place and reported as absent.
func takeDependencyFaultHandle(executionId string) (*proxyHandle, bool) {
	dependencyFaultHandlesLock.Lock()
	defer dependencyFaultHandlesLock.Unlock()
	h, ok := dependencyFaultHandles[executionId]
	if !ok || h == nil || h.proxy == nil {
		return nil, false
	}
	delete(dependencyFaultHandles, executionId)
	return h, true
}

// reserveDependencyFaultHandle atomically claims the execution's slot, unless an
// already-active dependency fault overlaps the same network namespace and scope.
// Returns:
//   - reserved=true: the caller now owns a fresh reservation (fill it with
//     storeDependencyFaultHandle or release with removeDependencyFaultHandle).
//   - conflictWith set: another execution already intercepts overlapping traffic
//     in the same netns; the caller should fail (two overlapping faults in one
//     netns don't stack — the first-installed proxy captures the traffic).
//   - both zero: a reservation/handle for this execution already exists
//     (idempotent retry).
//
// The check and the claim happen under one lock, so concurrent Prepares can't
// both spawn a sidecar for the same execution or miss each other's scope: the
// reservation records the netns and scope up front (not a bare placeholder), so
// a second Prepare in the same netns sees the pending fault and is rejected.
func reserveDependencyFaultHandle(executionId string, sidecar ociruntime.LinuxProcessInfo, opts proxyfault.Opts) (reserved bool, conflictWith string) {
	dependencyFaultHandlesLock.Lock()
	defer dependencyFaultHandlesLock.Unlock()
	if _, exists := dependencyFaultHandles[executionId]; exists {
		return false, ""
	}
	inode := networkNamespaceInode(sidecar)
	for id, h := range dependencyFaultHandles {
		if h == nil {
			continue
		}
		if inode != 0 && inode == networkNamespaceInode(h.sidecar) && scopesOverlap(h.opts, opts.IncludeCIDRs, opts.Ports) {
			return false, id
		}
	}
	// Reserve with the netns + scope recorded (proxy nil until storeDependency-
	// FaultHandle fills it) so a concurrent Prepare can conflict-check against it.
	dependencyFaultHandles[executionId] = &proxyHandle{opts: opts, sidecar: sidecar}
	return true, ""
}

// networkNamespaceInode returns the inode of the process's network namespace, or
// 0 if unknown. Processes in the same netns (containers in one pod, or all host
// processes) share this inode, so it identifies "the same netns" across targets.
func networkNamespaceInode(info ociruntime.LinuxProcessInfo) uint64 {
	for _, ns := range info.Namespaces {
		if ns.Type == specs.NetworkNamespace {
			return ns.Inode
		}
	}
	return 0
}

// scopesOverlap reports whether two interception scopes can catch the same
// traffic: their port sets and CIDR sets both intersect. An empty port set
// means every port.
func scopesOverlap(existing proxyfault.Opts, cidrs []net.IPNet, ports []uint16) bool {
	return portsOverlap(existing.Ports, ports) && cidrsOverlap(existing.IncludeCIDRs, cidrs)
}

// portsOverlap compares the ports of a running dependency fault with those of a
// requested one; it is only called when a fault already runs in the same netns.
// An empty list means every port, so it overlaps any other list.
func portsOverlap(running, requested []uint16) bool {
	if len(running) == 0 || len(requested) == 0 {
		return true
	}
	for _, p := range running {
		if slices.Contains(requested, p) {
			return true
		}
	}
	return false
}

func cidrsOverlap(a, b []net.IPNet) bool {
	for i := range a {
		for j := range b {
			if a[i].Contains(b[j].IP) || b[j].Contains(a[i].IP) {
				return true
			}
		}
	}
	return false
}

// filterIPv4CIDRs keeps only IPv4 prefixes; the transparent proxy intercepts
// IPv4 only, so IPv6 CIDRs would never match.
func filterIPv4CIDRs(cidrs []net.IPNet) []net.IPNet {
	out := cidrs[:0:0]
	for _, c := range cidrs {
		if c.IP.To4() != nil {
			out = append(out, c)
		}
	}
	return out
}

func storeDependencyFaultHandle(executionId string, h *proxyHandle) {
	dependencyFaultHandlesLock.Lock()
	defer dependencyFaultHandlesLock.Unlock()
	dependencyFaultHandles[executionId] = h
}

func removeDependencyFaultHandle(executionId string) {
	dependencyFaultHandlesLock.Lock()
	defer dependencyFaultHandlesLock.Unlock()
	delete(dependencyFaultHandles, executionId)
}
