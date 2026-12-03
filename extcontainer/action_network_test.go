// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2024 Steadybit GmbH

package extcontainer

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	crand "crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"

	"github.com/google/uuid"
	"github.com/opencontainers/runtime-spec/specs-go"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_commons/network"
	"github.com/steadybit/action-kit/go/action_kit_commons/network/netfault"
	"github.com/steadybit/action-kit/go/action_kit_commons/network/proxyfault"
	"github.com/steadybit/action-kit/go/action_kit_commons/ociruntime"
	"github.com/steadybit/extension-container/config"
	"github.com/steadybit/extension-container/extcontainer/container/types"
	"github.com/steadybit/extension-container/extcontainer/flags"
	"github.com/steadybit/extension-kit/extconversion"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"hash/fnv"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func Test_should_revert_event_when_namespace_is_missing(t *testing.T) {
	defer func() {
		getProcessInfoForContainer = getProcessInfoForContainerImpl
	}()

	//given a started network action
	action := &networkAction{
		ociRuntime:  newMockedRunc(),
		client:      newMockedContainerClient().addContainer("test-container", nil),
		description: action_kit_api.ActionDescription{},
		optsProvider: func(ctx context.Context, sidecar netfault.SidecarOpts, request action_kit_api.PrepareActionRequestBody) (netfault.Opts, action_kit_api.Messages, error) {
			port := uint16(rand.IntN(65535))
			return &netfault.BlackholeOpts{
				Filter: netfault.Filter{
					Include: []network.NetWithPortRange{
						{Net: network.NetAnyIpv4, PortRange: network.PortRange{From: port, To: port}},
					},
				},
			}, nil, nil
		},
		optsDecoder: blackholeDecode,
	}

	ctx := context.Background()
	state := &NetworkActionState{}

	target := action_kit_api.Target{Attributes: map[string][]string{"container.id": {"test-container"}}}
	getProcessInfoForContainer = func(ctx context.Context, r ociruntime.OciRuntime, containerId string, nsTypes ...specs.LinuxNamespaceType) (ociruntime.LinuxProcessInfo, error) {
		return ociruntime.LinuxProcessInfo{
			Pid: 123,
			Namespaces: []ociruntime.LinuxNamespace{
				{
					Type:  specs.NetworkNamespace,
					Path:  "/some-path",
					Inode: 9999,
				},
			},
		}, nil
	}

	prepare, err := action.Prepare(ctx, state, action_kit_api.PrepareActionRequestBody{Target: &target})
	require.NoError(t, err)
	extractState(t, &prepare.State, state)

	start, err := action.Start(context.Background(), state)
	require.NoError(t, err)
	extractState(t, start.State, state)

	//when the stop is called for a net namespace that is gone
	_, err = action.Stop(context.Background(), state)
	require.NoError(t, err)

	//then we can start attacks again for the same net namespace (in case it is reused)
	getProcessInfoForContainer = func(ctx context.Context, r ociruntime.OciRuntime, containerId string, nsTypes ...specs.LinuxNamespaceType) (ociruntime.LinuxProcessInfo, error) {
		return ociruntime.LinuxProcessInfo{
			Pid: 456,
			Namespaces: []ociruntime.LinuxNamespace{
				{
					Type:  specs.NetworkNamespace,
					Path:  "/other-path",
					Inode: 9999,
				},
			},
		}, nil
	}

	prepare2, err := action.Prepare(ctx, state, action_kit_api.PrepareActionRequestBody{Target: &target})
	require.NoError(t, err)
	extractState(t, &prepare2.State, state)

	start2, err := action.Start(context.Background(), state)
	require.NoError(t, err)
	extractState(t, start2.State, state)

	_, err = action.Stop(context.Background(), state)
	require.NoError(t, err)
}

func Test_mapToNetworkFilter_excludeIp(t *testing.T) {
	tests := []struct {
		name         string
		actionConfig map[string]any
		wantExcluded []string
	}{
		{
			name:         "no excludeIp yields no parameter excludes",
			actionConfig: map[string]any{},
			wantExcluded: nil,
		},
		{
			name: "excludeIp CIDRs and IPs are excluded on all ports",
			actionConfig: map[string]any{
				"excludeIp": []any{"10.0.0.0/8", "192.168.1.1"},
			},
			wantExcluded: []string{"10.0.0.0/8 # parameters", "192.168.1.1/32 # parameters"},
		},
		{
			name: "excludeIp composes with include restrictions",
			actionConfig: map[string]any{
				"ip":        []any{"10.0.0.0/8"},
				"excludeIp": []any{"10.1.0.0/16"},
			},
			wantExcluded: []string{"10.1.0.0/16 # parameters"},
		},
		{
			name: "excludeHostname entries are excluded together with excludeIp",
			actionConfig: map[string]any{
				"excludeIp":       []any{"10.0.0.0/8"},
				"excludeHostname": []any{"192.168.1.1"},
			},
			wantExcluded: []string{"10.0.0.0/8 # parameters", "192.168.1.1/32 # parameters"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filter, _, err := mapToNetworkFilter(context.Background(), newMockedRunc(), netfault.SidecarOpts{}, tt.actionConfig, nil)
			require.NoError(t, err)

			var parameterExcludes []string
			for _, e := range filter.Exclude {
				if e.Comment == "parameters" {
					require.Equal(t, network.PortRangeAny, e.PortRange)
					parameterExcludes = append(parameterExcludes, e.String())
				}
			}
			require.Equal(t, tt.wantExcluded, parameterExcludes)

			for _, i := range filter.Include {
				require.Equal(t, "parameters", i.Comment)
			}
		})
	}
}

func extractState(t *testing.T, res *action_kit_api.ActionState, state *NetworkActionState) {
	require.NoError(t, extconversion.Convert(res, state))
}

func newMockedRunc() *MockedRunc {
	bundle := MockBundle{id: "1", path: "/1"}
	bundle.On("EditSpec", mock.Anything, mock.Anything).Return(nil)
	bundle.On("Remove", mock.Anything, mock.Anything).Return(nil)
	bundle.On("CopyFileFromProcess", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	bundle.On("MountFromProcess", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	runcMock := &MockedRunc{}
	runcMock.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(&bundle, nil)
	runcMock.On("Run", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	runcMock.On("Delete", mock.Anything, mock.Anything, mock.Anything).Return(nil)
	//runcMock.On("State", mock.Anything, mock.Anything).Return(&ociRuntime.ContainerState{
	//	Status: "running",
	//}, nil)
	return runcMock
}

type MockedRunc struct {
	mock.Mock
}

func (m *MockedRunc) State(ctx context.Context, id string) (*ociruntime.ContainerState, error) {
	args := m.Called(ctx, id)

	state := args.Get(0).(*ociruntime.ContainerState)
	if state != nil {
		state.ID = id
		state.Pid = hash(id)
		state.Bundle = fmt.Sprintf("/bundle/%d", state.Pid)
		state.Rootfs = "/"
		state.Created = time.Now()
	}

	return state, args.Error(1)
}

func hash(s string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32())
}

func (m *MockedRunc) Create(ctx context.Context, image, id string) (ociruntime.ContainerBundle, error) {
	args := m.Called(ctx, image, id)
	return args.Get(0).(ociruntime.ContainerBundle), args.Error(1)
}

func (m *MockedRunc) Run(ctx context.Context, container ociruntime.ContainerBundle, ioOpts ociruntime.IoOpts) error {
	args := m.Called(ctx, container, ioOpts)
	return args.Error(0)
}

func (m *MockedRunc) Delete(ctx context.Context, id string, force bool) error {
	args := m.Called(ctx, id, force)
	return args.Error(0)
}

func (m *MockedRunc) RunCommand(_ context.Context, _ ociruntime.ContainerBundle) (*exec.Cmd, error) {
	panic("implement me")
}

func (m *MockedRunc) Kill(_ context.Context, _ string, _ syscall.Signal) error {
	panic("implement me")
}

type MockBundle struct {
	mock.Mock
	path string
	id   string
}

func (m *MockBundle) EditSpec(editors ...ociruntime.SpecEditor) error {
	args := m.Called(editors)
	return args.Error(0)
}

func (m *MockBundle) MountFromProcess(ctx context.Context, fromPid int, fromPath, mountpoint string) error {
	args := m.Called(ctx, fromPid, fromPath, mountpoint)
	return args.Error(0)
}

func (m *MockBundle) CopyFileFromProcess(ctx context.Context, pid int, fromPath, toPath string) error {
	args := m.Called(ctx, pid, fromPath, toPath)
	return args.Error(0)
}

func (m *MockBundle) Path() string {
	return m.path
}

func (m *MockBundle) ContainerId() string {
	return m.id
}

func (m *MockBundle) Remove() error {
	args := m.Called()
	return args.Error(0)
}

func newMockedContainerClient() *MockedClient {
	return &MockedClient{}
}

type MockedClient struct {
	c []mockedContainer
}

func (c *MockedClient) addContainer(id string, labels map[string]string) *MockedClient {
	c.c = append(c.c, mockedContainer{id: id, labels: labels})
	return c
}

func (c *MockedClient) List(_ context.Context) ([]types.Container, error) {
	panic("implement me")
}

func (c *MockedClient) Info(_ context.Context, id string) (types.Container, error) {
	for _, container := range c.c {
		if container.id == id {
			return container, nil
		}
	}
	return nil, fmt.Errorf("container not found")
}

func (c *MockedClient) Stop(_ context.Context, _ string, _ bool) error {
	panic("implement me")
}

func (c *MockedClient) Pause(_ context.Context, _ string) error {
	panic("implement me")
}

func (c *MockedClient) Unpause(_ context.Context, _ string) error {
	panic("implement me")
}

func (c *MockedClient) Version(_ context.Context) (string, error) {
	panic("implement me")
}

func (c *MockedClient) GetPid(_ context.Context, _ string) (int, error) {
	panic("implement me")
}

func (c *MockedClient) State(_ context.Context, _ string) (types.ContainerState, error) {
	panic("implement me")
}

func (c *MockedClient) Close() error {
	panic("implement me")
}

func (c *MockedClient) Runtime() types.Runtime {
	panic("implement me")
}

func (c *MockedClient) Socket() string {
	panic("implement me")
}

type mockedContainer struct {
	id     string
	labels map[string]string
}

func (m mockedContainer) Id() string {
	return m.id
}

func (m mockedContainer) Name() string {
	return fmt.Sprintf("mocked-%s", m.id)
}

func (m mockedContainer) ImageName() string {
	return "mocked-image-name"
}

func (m mockedContainer) Labels() map[string]string {
	return m.labels
}

func Test_dependency_portsHaveNoDefault(t *testing.T) {
	// No default, so an attack intercepts every port unless the user narrows it.
	// Holds with and without a TLS interception CA.
	assertNoDefault := func(t *testing.T) {
		for _, spec := range []dependencyFaultSpec{latencyFaultSpec, httpAbortFaultSpec, resetFaultSpec} {
			for _, p := range (&dependencyFaultAction{spec: spec}).Describe().Parameters {
				if p.Name == "port" {
					require.Nil(t, p.DefaultValue, "%s: Dependency Ports must have no default", spec.id)
				}
			}
		}
	}
	assertNoDefault(t)
	withInterceptCA(t)
	assertNoDefault(t)
}

func Test_dependencyFault_hint(t *testing.T) {
	// The HTTP-abort action carries an action-level (global) hint warning that the
	// synthesized status/body applies to cleartext HTTP only.
	httpAbort := (&dependencyFaultAction{spec: httpAbortFaultSpec}).Describe()
	require.NotNil(t, httpAbort.Hint)
	require.Equal(t, action_kit_api.HintWarning, httpAbort.Hint.Type)
	require.Contains(t, httpAbort.Hint.Content, "cleartext HTTP")

	// The latency action has no such restriction, so it carries no hint.
	require.Nil(t, (&dependencyFaultAction{spec: latencyFaultSpec}).Describe().Hint)
}

func mustCIDR(t *testing.T, s string) net.IPNet {
	_, n, err := net.ParseCIDR(s)
	require.NoError(t, err)
	return *n
}

func Test_l7ResetConfig(t *testing.T) {
	in := map[string]interface{}{"port": []interface{}{"80", "8080"}, "hostname": []interface{}{"api.example.com"}}
	out := l7ResetConfig(in)
	require.Equal(t, "80,8080", out["port"])
	require.Equal(t, in["hostname"], out["hostname"])
	require.Equal(t, []interface{}{"80", "8080"}, in["port"], "the caller's config must not be mutated")

	// Empty means all ports, as in packet-level mode — not a hidden 80,443.
	for _, ports := range []interface{}{nil, []interface{}{}} {
		got := l7ResetConfig(map[string]interface{}{"port": ports})["port"]
		require.Equal(t, "", got)
		parsed, err := parsePortsList(got.(string))
		require.NoError(t, err)
		require.Empty(t, parsed)
	}
}

func Test_scopesOverlap(t *testing.T) {
	all := []net.IPNet{mustCIDR(t, "0.0.0.0/0")}
	ten := []net.IPNet{mustCIDR(t, "10.0.0.0/8")}
	priv := []net.IPNet{mustCIDR(t, "192.168.0.0/16")}

	require.True(t, portsOverlap([]uint16{80, 443}, []uint16{443}))
	require.False(t, portsOverlap([]uint16{80}, []uint16{443}))
	// No ports means every port, which overlaps anything.
	require.True(t, portsOverlap(nil, []uint16{443}))
	require.True(t, portsOverlap([]uint16{8080}, nil))
	require.True(t, portsOverlap(nil, nil))
	require.True(t, cidrsOverlap(all, ten))
	require.True(t, cidrsOverlap(ten, all))
	require.False(t, cidrsOverlap(ten, priv))

	// Overlap requires BOTH ports and CIDRs to intersect.
	require.True(t, scopesOverlap(proxyfault.Opts{IncludeCIDRs: all, Ports: []uint16{80, 443}}, all, []uint16{443}))
	require.False(t, scopesOverlap(proxyfault.Opts{IncludeCIDRs: all, Ports: []uint16{80}}, all, []uint16{443}))   // ports disjoint
	require.False(t, scopesOverlap(proxyfault.Opts{IncludeCIDRs: ten, Ports: []uint16{443}}, priv, []uint16{443})) // cidrs disjoint
}

func Test_reserveDependencyFaultHandle_conflict(t *testing.T) {
	dependencyFaultHandlesLock.Lock()
	dependencyFaultHandles = map[string]*proxyHandle{}
	dependencyFaultHandlesLock.Unlock()
	t.Cleanup(func() {
		dependencyFaultHandlesLock.Lock()
		dependencyFaultHandles = map[string]*proxyHandle{}
		dependencyFaultHandlesLock.Unlock()
	})

	all := []net.IPNet{mustCIDR(t, "0.0.0.0/0")}
	ns := func(inode uint64) ociruntime.LinuxProcessInfo {
		return ociruntime.LinuxProcessInfo{Namespaces: []ociruntime.LinuxNamespace{{Type: specs.NetworkNamespace, Inode: inode}}}
	}
	optsFor := func(ports ...uint16) proxyfault.Opts {
		return proxyfault.Opts{IncludeCIDRs: all, Ports: ports}
	}
	// Active fault: netns 100, ports 80+443.
	storeDependencyFaultHandle("exec-A", &proxyHandle{proxy: fakeProxy{}, opts: optsFor(80, 443), sidecar: ns(100)})

	// Same netns + overlapping ports => conflict with exec-A.
	reserved, conflict := reserveDependencyFaultHandle("exec-B", ns(100), optsFor(443))
	require.False(t, reserved)
	require.Equal(t, "exec-A", conflict)

	// Same netns, disjoint ports => reserved, no conflict.
	reserved, conflict = reserveDependencyFaultHandle("exec-C", ns(100), optsFor(8080))
	require.True(t, reserved)
	require.Empty(t, conflict)

	// A pending reservation (recorded scope, not yet filled) still conflicts —
	// this is the TOCTOU the recorded-scope reservation closes.
	reserved, conflict = reserveDependencyFaultHandle("exec-C2", ns(100), optsFor(8080))
	require.False(t, reserved)
	require.Equal(t, "exec-C", conflict)
	removeDependencyFaultHandle("exec-C")

	// Different netns => reserved, no conflict.
	reserved, conflict = reserveDependencyFaultHandle("exec-D", ns(200), optsFor(443))
	require.True(t, reserved)
	require.Empty(t, conflict)
	removeDependencyFaultHandle("exec-D")

	// Same execution id => idempotent: not reserved, not a conflict.
	reserved, conflict = reserveDependencyFaultHandle("exec-A", ns(100), optsFor(443))
	require.False(t, reserved)
	require.Empty(t, conflict)
}

// fakeProxy is a filled (non-reservation) handle marker for the conflict test.
type fakeProxy struct{}

func (fakeProxy) Start() error                         { return nil }
func (fakeProxy) Stop() error                          { return nil }
func (fakeProxy) Exited() (bool, error)                { return false, nil }
func (fakeProxy) Metrics() (proxyfault.Snapshot, bool) { return proxyfault.Snapshot{}, false }

func Test_percentageToProbability(t *testing.T) {
	// 0% must map to never (0.0), not always — the whole point of the fix.
	require.Equal(t, 0.0, percentageToProbability(0))
	require.Equal(t, 0.0, percentageToProbability(int64(0)))
	require.Equal(t, 1.0, percentageToProbability(100))
	require.Equal(t, 0.5, percentageToProbability(50))
	require.Equal(t, 0.25, percentageToProbability(25.0))
	// Numeric strings parse (so an explicit "0" still means never).
	require.Equal(t, 0.0, percentageToProbability("0"))
	require.Equal(t, 0.5, percentageToProbability("50"))
	// Out-of-range clamps; unparseable falls back to the 50% default (not "always").
	require.Equal(t, 1.0, percentageToProbability(150))
	require.Equal(t, 0.0, percentageToProbability(-10))
	require.Equal(t, 0.5, percentageToProbability("nope"))
}

func Test_dependency_hostname_required_and_first(t *testing.T) {
	for _, spec := range []dependencyFaultSpec{latencyFaultSpec, httpAbortFaultSpec, resetFaultSpec} {
		var hostname *action_kit_api.ActionParameter
		for i := range (&dependencyFaultAction{spec: spec}).Describe().Parameters {
			p := (&dependencyFaultAction{spec: spec}).Describe().Parameters[i]
			if p.Name == "hostname" {
				hostname = &p
			}
		}
		require.NotNil(t, hostname, "spec %s missing hostname param", spec.id)
		require.True(t, *hostname.Required, "hostname must be required for %s", spec.id)
		require.Equal(t, 0, *hostname.Order, "hostname must be first (order 0) for %s", spec.id)
	}
}

func Test_httpAbort_Prepare_rejects_https_port(t *testing.T) {
	a := &dependencyFaultAction{spec: httpAbortFaultSpec}

	// 443 present -> user-facing error before any container lookup (so a nil
	// runtime/client is never reached). httpStatus is required and always sent by
	// the platform, so include it.
	for _, ports := range []string{"443", "80,443"} {
		res, err := a.Prepare(context.Background(), &DependencyFaultState{}, action_kit_api.PrepareActionRequestBody{
			Config: map[string]interface{}{"port": ports, "httpStatus": 503, "percentage": 100},
		})
		require.NoError(t, err)
		require.NotNil(t, res)
		require.NotNil(t, res.Error, "ports %q should be rejected", ports)
		require.Equal(t, action_kit_api.Failed, *res.Error.Status)
	}
}

// withInterceptCA points the global config at a CA for the duration of a test.
func withInterceptCA(t *testing.T) {
	t.Helper()
	prevCert, prevKey := config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey
	dir := t.TempDir()
	certPath, keyPath := dir+"/ca.crt", dir+"/ca.key"
	certPEM, keyPEM := testCAPEM(t)
	if err := os.WriteFile(certPath, certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0600); err != nil {
		t.Fatal(err)
	}
	config.Config.TLSInterceptCaCert = certPath
	config.Config.TLSInterceptCaKey = keyPath
	t.Cleanup(func() {
		config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey = prevCert, prevKey
	})
}

func Test_dependencyFault_tlsInterceptCA(t *testing.T) {
	httpAbort := &dependencyFaultAction{spec: httpAbortFaultSpec}
	latency := &dependencyFaultAction{spec: latencyFaultSpec}

	// Unconfigured: HTTPS is never decrypted.
	ca, err := httpAbort.tlsInterceptCA([]uint16{443})
	require.NoError(t, err)
	require.Nil(t, ca)

	withInterceptCA(t)

	ca, err = httpAbort.tlsInterceptCA([]uint16{443})
	require.NoError(t, err)
	require.NotNil(t, ca)
	require.Contains(t, string(ca.CertPEM), "BEGIN CERTIFICATE")
	require.Contains(t, string(ca.KeyPEM), "PRIVATE KEY")

	// Latency decrypts too, to delay every HTTPS request.
	lca, err := latency.tlsInterceptCA([]uint16{443})
	require.NoError(t, err)
	require.NotNil(t, lca)

	// A reset decrypts too, to reset each HTTPS request.
	rca, err := (&dependencyFaultAction{spec: resetFaultSpec}).tlsInterceptCA([]uint16{443})
	require.NoError(t, err)
	require.NotNil(t, rca)
}

func Test_dependencyFault_percentageDescription(t *testing.T) {
	httpAbort := &dependencyFaultAction{spec: httpAbortFaultSpec}
	latency := &dependencyFaultAction{spec: latencyFaultSpec}

	require.NotContains(t, httpAbort.percentageDescription(), "HTTPS")
	require.Contains(t, latency.percentageDescription(), "per connection for HTTPS")
	require.Contains(t, tcpResetPercentageDescription(), "per connection for HTTPS")
	require.Contains(t, tcpResetPercentageDescription(), percentageScope(latencyFaultSpec))

	// With the CA, every attack reads HTTPS requests, so they are decided per
	// request.
	withInterceptCA(t)
	require.Contains(t, httpAbort.percentageDescription(), "HTTPS through the configured interception CA")
	require.Contains(t, latency.percentageDescription(), "HTTPS through the configured interception CA")
	require.Contains(t, tcpResetPercentageDescription(), "HTTPS through the configured interception CA")
	// The reset describes Percentage with the same sentence as the others.
	require.Contains(t, tcpResetPercentageDescription(), percentageScope(latencyFaultSpec))
}

func Test_tcpReset_hint(t *testing.T) {
	// Without a CA, L7 mode never decrypts, so there is nothing to warn about.
	require.Nil(t, NewNetworkTcpResetContainerAction(nil, nil).Describe().Hint)

	withInterceptCA(t)
	hint := NewNetworkTcpResetContainerAction(nil, nil).Describe().Hint
	require.NotNil(t, hint)
	require.Contains(t, hint.Content, "L7 mode")
	require.Contains(t, hint.Content, "every matched HTTPS connection is decrypted")
}

func Test_dependencyFault_hint_withInterceptCA(t *testing.T) {
	withInterceptCA(t)

	// The cleartext-only warning would now be wrong, so it is replaced by the
	// constraint that actually applies: the target must trust the CA.
	hint := (&dependencyFaultAction{spec: httpAbortFaultSpec}).hint()
	require.NotNil(t, hint)
	require.Equal(t, action_kit_api.HintInfo, hint.Type)
	require.Contains(t, hint.Content, "trust the configured CA")
	require.NotContains(t, hint.Content, "cleartext HTTP only")
	// Requests that aren't faulted are forwarded, so the dependency's certificate
	// must verify too.
	require.Contains(t, hint.Content, "can't verify the dependency's certificate")

	// Latency decrypts too, so the same constraint applies.
	require.Equal(t, hint, (&dependencyFaultAction{spec: latencyFaultSpec}).hint())
}

func Test_formatDependencyStatsMarkdown_rejected(t *testing.T) {
	// A rejection is the "CA isn't trusted" diagnosis; without it the operator
	// only sees connections that matched but were never faulted.
	md := formatDependencyStatsMarkdown(proxyfault.Snapshot{
		ConnectionsMatched:   2,
		ConnectionsFaulted:   0,
		TLSInterceptRejected: 2,
	}, proxyfault.Opts{Ports: []uint16{443}})
	require.Contains(t, md, "rejected the injected certificate")
	require.Contains(t, md, "trust the configured CA")

	// Nothing rejected: no scary note.
	md = formatDependencyStatsMarkdown(proxyfault.Snapshot{ConnectionsMatched: 1, ConnectionsFaulted: 1}, proxyfault.Opts{Ports: []uint16{443}})
	require.NotContains(t, md, "rejected the injected certificate")
}

func Test_formatDependencyStatsMarkdown_scope(t *testing.T) {
	snap := proxyfault.Snapshot{
		ConnectionsMatched: 10,
		ConnectionsFaulted: 2,
		PerHost:            map[string]proxyfault.HostStat{"api.example.com": {Matched: 3, Faulted: 2}},
	}
	md := formatDependencyStatsMarkdown(snap, proxyfault.Opts{})
	require.Contains(t, md, "- **Intercepting:** all TCP ports (localhost excluded)")
	require.Contains(t, md, "- **Connections intercepted:** 10")
	require.Contains(t, md, "- **To a dependency hostname:** 3")

	md = formatDependencyStatsMarkdown(snap, proxyfault.Opts{Ports: []uint16{80, 443}})
	require.Contains(t, md, "- **Intercepting:** ports 80, 443 (localhost excluded)")

	md = formatDependencyStatsMarkdown(snap, proxyfault.Opts{Ports: []uint16{80, 443}, InterceptLoopback: true})
	require.Contains(t, md, "- **Intercepting:** ports 80, 443 (localhost included)")

	// Traffic flows but nothing reaches the named dependencies: point at the
	// hostnames, not at the interception.
	md = formatDependencyStatsMarkdown(proxyfault.Snapshot{ConnectionsMatched: 5}, proxyfault.Opts{})
	require.Contains(t, md, "none to the dependency hostnames yet")
}

func Test_formatDependencyStatsMarkdown_requests(t *testing.T) {
	// One keep-alive connection carrying 10 cleartext HTTP requests, 4 faulted:
	// the connection counters say 1/1, only the request counters show 40%.
	md := formatDependencyStatsMarkdown(proxyfault.Snapshot{
		ConnectionsMatched: 1,
		ConnectionsFaulted: 1,
		RequestsMatched:    10,
		RequestsFaulted:    4,
		PerHost: map[string]proxyfault.HostStat{
			"api.example.com": {Matched: 1, Faulted: 1, RequestsMatched: 10, RequestsFaulted: 4},
		},
	}, proxyfault.Opts{Ports: []uint16{443}})
	// The request counters replace the connection ones in the summary.
	require.Contains(t, md, "### Interception\n"+
		"- **Intercepting:** ports 443 (localhost excluded)\n"+
		"- **Requests to a dependency hostname:** 10\n"+
		"- **Requests faulted:** 4 (40.0%)\n\n### What was done\n")
	require.NotContains(t, md, "Connections intercepted")
	require.NotContains(t, md, "Connections faulted")
	require.NotContains(t, md, "cleartext HTTP")
	require.Contains(t, md, "| api.example.com | 1 | 1 | 10 | 4 |")

	// No cleartext HTTP requests (HTTPS or other TCP only): no request section
	// and the table keeps its connection columns.
	md = formatDependencyStatsMarkdown(proxyfault.Snapshot{
		ConnectionsMatched: 1,
		ConnectionsFaulted: 1,
		PerHost:            map[string]proxyfault.HostStat{"api.example.com": {Matched: 1, Faulted: 1}},
	}, proxyfault.Opts{})
	require.NotContains(t, md, "Requests")
	require.Contains(t, md, "- **Connections faulted:** 1")
	require.Contains(t, md, "| api.example.com | 1 | 1 |\n")
}

func Test_interceptionMessages(t *testing.T) {
	hosts := proxyfault.Fault{Hosts: []string{"api.example.com"}}

	msgs := interceptionMessages(proxyfault.Opts{Ports: []uint16{80, 443}, Fault: hosts}, false)
	require.Len(t, msgs, 1)
	require.Equal(t, "Intercepting ports 80, 443 (localhost excluded) of the target; only connections to api.example.com are faulted.", msgs[0].Message)

	msgs = interceptionMessages(proxyfault.Opts{Fault: hosts}, false)
	require.Len(t, msgs, 2)
	require.Contains(t, msgs[0].Message, "Intercepting all TCP ports (localhost excluded)")
	require.Contains(t, msgs[1].Message, "non-HTTP protocols")

	// HTTP response injection without a CA: HTTPS on any port is untouched.
	msgs = interceptionMessages(proxyfault.Opts{Fault: hosts}, true)
	require.Len(t, msgs, 2)
	require.Equal(t, action_kit_api.Warn, *msgs[1].Level)
	require.Contains(t, msgs[1].Message, "HTTPS passes through untouched")

	// With a CA, HTTPS is faulted too.
	msgs = interceptionMessages(proxyfault.Opts{Fault: hosts, TLSInterceptCA: &proxyfault.TLSInterceptCA{}}, true)
	require.Contains(t, msgs[1].Message, "non-HTTP protocols")
}

func Test_interceptionMessages_localhost(t *testing.T) {
	hosts := proxyfault.Fault{Hosts: []string{"api.example.com"}}
	// Same localhost handling with and without ports.
	for _, ports := range [][]uint16{nil, {80, 443}} {
		msgs := interceptionMessages(proxyfault.Opts{Ports: ports, Fault: hosts, InterceptLoopback: true}, false)
		require.Contains(t, msgs[0].Message, "(localhost included)")
		require.Equal(t, action_kit_api.Warn, *msgs[1].Level)
		require.Contains(t, msgs[1].Message, "existing localhost connections may be reset")
	}
}

func Test_dependency_attackLocalhostParameter(t *testing.T) {
	// Off by default, with a warning about the side effects, on every dependency
	// fault — and on the TCP reset, for its L7 mode.
	params := map[string][]action_kit_api.ActionParameter{
		"tcp reset": NewNetworkTcpResetContainerAction(nil, nil).Describe().Parameters,
	}
	for _, spec := range []dependencyFaultSpec{latencyFaultSpec, httpAbortFaultSpec} {
		params[spec.id] = (&dependencyFaultAction{spec: spec}).Describe().Parameters
	}
	for name, ps := range params {
		i := slices.IndexFunc(ps, func(p action_kit_api.ActionParameter) bool { return p.Name == "attackLocalhost" })
		require.NotEqual(t, -1, i, "%s: attackLocalhost missing", name)
		p := ps[i]
		require.Equal(t, "false", *p.DefaultValue, name)
		require.True(t, *p.Advanced, name)
		require.Contains(t, *p.Description, "127.0.0.0/8", name)
		require.Contains(t, *p.Description, "may be reset when the attack starts", name)
	}
}

func Test_dependencyFault_parseOpts_attackLocalhost(t *testing.T) {
	a := &dependencyFaultAction{spec: latencyFaultSpec}
	request := func(cfg map[string]interface{}) action_kit_api.PrepareActionRequestBody {
		cfg["hostname"] = []interface{}{"api.example.com"}
		cfg["delay"] = 500
		cfg["duration"] = 30000
		return action_kit_api.PrepareActionRequestBody{ExecutionId: uuid.New(), Config: cfg}
	}

	for _, ports := range []string{"", "80,443"} {
		opts, err := a.parseOpts(request(map[string]interface{}{"port": ports}))
		require.NoError(t, err)
		require.False(t, opts.InterceptLoopback, "ports %q: localhost is excluded by default", ports)

		opts, err = a.parseOpts(request(map[string]interface{}{"port": ports, "attackLocalhost": true}))
		require.NoError(t, err)
		require.True(t, opts.InterceptLoopback, "ports %q", ports)
	}
}

func Test_ownPorts(t *testing.T) {
	prevPort, prevHealth := config.Config.Port, config.Config.HealthPort
	t.Cleanup(func() { config.Config.Port, config.Config.HealthPort = prevPort, prevHealth })

	config.Config.Port, config.Config.HealthPort = 8086, 8082
	require.Equal(t, []uint16{8086, 8082}, ownPorts())
	config.Config.HealthPort = 8086
	require.Equal(t, []uint16{8086}, ownPorts())
}

// A CA that is configured but unreadable must fail loudly. Falling back to
// "cleartext only" would let HTTPS flow untouched while the operator believes
// it is being faulted — and would report a permissions problem as an
// unsupported-protocol one.
func Test_dependencyFault_tlsInterceptCA_unreadable(t *testing.T) {
	prevCert, prevKey := config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey
	t.Cleanup(func() {
		config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey = prevCert, prevKey
	})
	config.Config.TLSInterceptCaCert = t.TempDir() + "/missing.crt"
	config.Config.TLSInterceptCaKey = t.TempDir() + "/missing.key"

	ca, err := (&dependencyFaultAction{spec: httpAbortFaultSpec}).tlsInterceptCA([]uint16{443})
	require.Error(t, err)
	require.Nil(t, ca)
	require.Contains(t, err.Error(), "cannot read the configured TLS interception CA")
}

// The CA is only needed to decrypt 443. Demanding it for a cleartext-only scope
// would let a broken CA mount break port-80 attacks that never wanted it.
func Test_dependencyFault_tlsInterceptCA_notNeededForCleartextPorts(t *testing.T) {
	withInterceptCA(t)
	ca, err := (&dependencyFaultAction{spec: httpAbortFaultSpec}).tlsInterceptCA([]uint16{80})
	require.NoError(t, err)
	require.Nil(t, ca, "port 80 only must not require the CA")
}

// Capturing every port includes HTTPS on any port, so the CA is needed.
func Test_dependencyFault_tlsInterceptCA_neededForAllPorts(t *testing.T) {
	withInterceptCA(t)
	ca, err := (&dependencyFaultAction{spec: httpAbortFaultSpec}).tlsInterceptCA(nil)
	require.NoError(t, err)
	require.NotNil(t, ca, "all ports must load the CA")
}

func Test_parsePortsList(t *testing.T) {
	ports, err := parsePortsList(" 80, 443 ,")
	require.NoError(t, err)
	require.Equal(t, []uint16{80, 443}, ports)

	ports, err = parsePortsList("")
	require.NoError(t, err)
	require.Empty(t, ports, "empty means every port")

	_, err = parsePortsList("80,http")
	require.Error(t, err)
	_, err = parsePortsList("70000")
	require.Error(t, err)
}

// An empty CA half is dropped silently further down the chain, which would
// leave HTTPS spliced through untouched while the UI claims interception is on.
func Test_dependencyFault_tlsInterceptCA_emptyIsAnError(t *testing.T) {
	prevCert, prevKey := config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey
	t.Cleanup(func() {
		config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey = prevCert, prevKey
	})
	dir := t.TempDir()
	certPath, keyPath := dir+"/empty.crt", dir+"/empty.key"
	require.NoError(t, os.WriteFile(certPath, nil, 0600))
	require.NoError(t, os.WriteFile(keyPath, []byte("KEY"), 0600))
	config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey = certPath, keyPath

	ca, err := (&dependencyFaultAction{spec: httpAbortFaultSpec}).tlsInterceptCA([]uint16{443})
	require.Error(t, err)
	require.Nil(t, ca)
	require.Contains(t, err.Error(), "empty")
}

// With a CA configured the description must not still tell the operator that
// HTTPS is unsupported, directly above a hint saying interception is on.
func Test_dependencyFault_description_withInterceptCA(t *testing.T) {
	withInterceptCA(t)
	d := (&dependencyFaultAction{spec: httpAbortFaultSpec}).description()
	require.NotContains(t, d, "Cleartext HTTP only")
	require.Contains(t, d, "trust")
}

// Readable and non-empty is not enough: the startup check only logs, so a CA
// whose halves do not match reaches the attack path. Catching it here names the
// problem instead of surfacing a bare proxy-startup failure.
func Test_dependencyFault_tlsInterceptCA_mismatchedPairIsAnError(t *testing.T) {
	prevCert, prevKey := config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey
	t.Cleanup(func() {
		config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey = prevCert, prevKey
	})
	dir := t.TempDir()
	certPath, keyPath := dir+"/ca.crt", dir+"/ca.key"
	require.NoError(t, os.WriteFile(certPath, []byte("-----BEGIN CERTIFICATE-----\nnot-a-cert\n-----END CERTIFICATE-----\n"), 0600))
	require.NoError(t, os.WriteFile(keyPath, []byte("-----BEGIN EC PRIVATE KEY-----\nnot-a-key\n-----END EC PRIVATE KEY-----\n"), 0600))
	config.Config.TLSInterceptCaCert, config.Config.TLSInterceptCaKey = certPath, keyPath

	ca, err := (&dependencyFaultAction{spec: httpAbortFaultSpec}).tlsInterceptCA([]uint16{443})
	require.Error(t, err)
	require.Nil(t, ca)
	require.Contains(t, err.Error(), "not a usable certificate/key pair")
}

// testCAPEM builds a genuine, minimal signing CA, since tlsInterceptCA now
// verifies the pair rather than only reading it.
func testCAPEM(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test Intercept CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(crand.Reader, tmpl, tmpl, key.Public(), key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func Test_dependencyFault_upstreamInsecureSkipVerifyParameter(t *testing.T) {
	has := func(spec dependencyFaultSpec) bool {
		return slices.ContainsFunc((&dependencyFaultAction{spec: spec}).Describe().Parameters, func(p action_kit_api.ActionParameter) bool {
			return p.Name == "upstreamInsecureSkipVerify"
		})
	}
	hasTcpReset := func() bool {
		return slices.ContainsFunc(NewNetworkTcpResetContainerAction(nil, nil).Describe().Parameters, func(p action_kit_api.ActionParameter) bool {
			return p.Name == "upstreamInsecureSkipVerify"
		})
	}
	// Without a CA nothing is decrypted, so there is no upstream TLS to verify.
	require.False(t, has(latencyFaultSpec))
	require.False(t, has(httpAbortFaultSpec))
	require.False(t, hasTcpReset())

	withInterceptCA(t)
	require.True(t, has(latencyFaultSpec))
	require.True(t, has(httpAbortFaultSpec))
	require.True(t, hasTcpReset())
}

func Test_dependencyFault_parseOpts_upstreamInsecureSkipVerify(t *testing.T) {
	a := &dependencyFaultAction{spec: latencyFaultSpec}
	request := func(cfg map[string]interface{}) action_kit_api.PrepareActionRequestBody {
		cfg["hostname"] = []interface{}{"api.example.com"}
		cfg["delay"] = 500
		cfg["duration"] = 30000
		return action_kit_api.PrepareActionRequestBody{ExecutionId: uuid.New(), Config: cfg}
	}

	// Without a CA the proxy never opens its own TLS connection.
	opts, err := a.parseOpts(request(map[string]interface{}{"upstreamInsecureSkipVerify": true}))
	require.NoError(t, err)
	require.False(t, opts.UpstreamInsecureSkipVerify)

	withInterceptCA(t)
	opts, err = a.parseOpts(request(map[string]interface{}{}))
	require.NoError(t, err)
	require.False(t, opts.UpstreamInsecureSkipVerify, "verified by default")

	opts, err = a.parseOpts(request(map[string]interface{}{"upstreamInsecureSkipVerify": true}))
	require.NoError(t, err)
	require.True(t, opts.UpstreamInsecureSkipVerify)

	// Strictly per experiment: the extension-wide setting doesn't turn it on.
	t.Setenv("STEADYBIT_EXTENSION_INSECURE_SKIP_VERIFY", "true")
	unset, err := a.parseOpts(request(map[string]interface{}{}))
	require.NoError(t, err)
	require.False(t, unset.UpstreamInsecureSkipVerify)

}

type upstreamErrorsProxy struct {
	fakeProxy
	errors int64
}

func (p upstreamErrorsProxy) Metrics() (proxyfault.Snapshot, bool) {
	return proxyfault.Snapshot{UpstreamErrors: p.errors}, true
}

func Test_dependencyFault_Status_logsUpstreamErrorTipOnce(t *testing.T) {
	executionId := uuid.NewString()
	storeDependencyFaultHandle(executionId, &proxyHandle{
		proxy: upstreamErrorsProxy{errors: 2},
		opts:  proxyfault.Opts{TLSInterceptCA: &proxyfault.TLSInterceptCA{}},
	})
	t.Cleanup(func() { removeDependencyFaultHandle(executionId) })
	a := &dependencyFaultAction{spec: latencyFaultSpec}

	tips := func() int {
		res, err := a.Status(context.Background(), &DependencyFaultState{ExecutionId: executionId})
		require.NoError(t, err)
		n := 0
		for _, m := range *res.Messages {
			if strings.Contains(m.Message, "failed to forward") {
				n++
			}
		}
		return n
	}
	require.Equal(t, 1, tips())
	require.Equal(t, 0, tips(), "the tip is logged once per execution")
}

func Test_formatDependencyStatsMarkdown_upstreamErrors(t *testing.T) {
	md := formatDependencyStatsMarkdown(proxyfault.Snapshot{ConnectionsMatched: 1}, proxyfault.Opts{})
	require.NotContains(t, md, "Forwarding failed")

	md = formatDependencyStatsMarkdown(proxyfault.Snapshot{ConnectionsMatched: 1, UpstreamErrors: 2}, proxyfault.Opts{})
	require.Contains(t, md, "Forwarding failed 2 time(s).** The proxy couldn't connect to the destination._")

	md = formatDependencyStatsMarkdown(proxyfault.Snapshot{ConnectionsMatched: 1, UpstreamErrors: 2}, proxyfault.Opts{TLSInterceptCA: &proxyfault.TLSInterceptCA{}})
	require.Contains(t, md, "or couldn't verify the dependency's certificate")
}

func Test_dependencyFault_upstreamSkipVerifyNotInTrafficFilter(t *testing.T) {
	// The setting only exists with a CA; it doesn't filter traffic, so it stays
	// out of the Traffic Filter group.
	withInterceptCA(t)
	for _, spec := range []dependencyFaultSpec{latencyFaultSpec, httpAbortFaultSpec} {
		params := (&dependencyFaultAction{spec: spec}).Describe().Parameters
		i := slices.IndexFunc(params, func(p action_kit_api.ActionParameter) bool { return p.Name == flags.UpstreamSkipVerifyParameterName })
		require.NotEqual(t, -1, i, spec.id)
		require.Nil(t, params[i].Group, spec.id)
	}
}

func Test_mapToNetworkFilter_excludePort(t *testing.T) {
	tests := []struct {
		name         string
		actionConfig map[string]any
		wantExcluded []string
		wantErr      string
	}{
		{
			name:         "no excludePort yields no port excludes",
			actionConfig: map[string]any{},
			wantExcluded: nil,
		},
		{
			name: "excluded ports and ranges are spared on every address",
			actionConfig: map[string]any{
				"excludePort": []any{"22", "8000-8100", ""},
			},
			wantExcluded: []string{"0.0.0.0/0 22 # parameters", "0.0.0.0/0 8000-8100 # parameters", "::/0 22 # parameters", "::/0 8000-8100 # parameters"},
		},
		{
			name: "excludePort composes with include ports and excludeIp",
			actionConfig: map[string]any{
				"port":        []any{"8000-9000"},
				"excludeIp":   []any{"10.0.0.0/8"},
				"excludePort": []any{"8080"},
			},
			wantExcluded: []string{"0.0.0.0/0 8080 # parameters", "10.0.0.0/8 # parameters", "::/0 8080 # parameters"},
		},
		{
			name: "overlapping, adjacent, duplicate and padded ranges are merged",
			actionConfig: map[string]any{
				"excludePort": []any{"8050-8200", "8000-8100", "8201", "22", " 22 ", "9000 - 9001"},
			},
			wantExcluded: []string{"0.0.0.0/0 22 # parameters", "0.0.0.0/0 8000-8201 # parameters", "0.0.0.0/0 9000-9001 # parameters", "::/0 22 # parameters", "::/0 8000-8201 # parameters", "::/0 9000-9001 # parameters"},
		},
		{
			name:         "several ports in one entry are rejected, not glued into another port",
			actionConfig: map[string]any{"excludePort": []any{"22 80"}},
			wantErr:      "invalid exclude port",
		},
		{
			name:         "ranges adding up to all ports are rejected",
			actionConfig: map[string]any{"excludePort": []any{"1-30000", "30001-65534"}},
			wantErr:      "excluding all ports",
		},
		{
			name:         "invalid excludePort is rejected",
			actionConfig: map[string]any{"excludePort": []any{"not-a-port"}},
			wantErr:      "invalid exclude port: invalid port range",
		},
		{
			name:         "excluding all ports is rejected",
			actionConfig: map[string]any{"excludePort": []any{"*"}},
			wantErr:      "excluding all ports",
		},
		{
			name:         "excluding the full port range is rejected",
			actionConfig: map[string]any{"excludePort": []any{"1-65534"}},
			wantErr:      "excluding all ports",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filter, _, err := mapToNetworkFilter(context.Background(), newMockedRunc(), netfault.SidecarOpts{}, tt.actionConfig, nil)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)

			var parameterExcludes []string
			for _, e := range filter.Exclude {
				if e.Comment == "parameters" {
					parameterExcludes = append(parameterExcludes, e.String())
				}
			}
			require.ElementsMatch(t, tt.wantExcluded, parameterExcludes)
		})
	}
}

func Test_packetLevelOnlyParametersSet(t *testing.T) {
	require.Empty(t, packetLevelOnlyParametersSet(map[string]interface{}{"excludePort": []any{""}, "hostname": []any{"example.com"}}))
	require.Equal(t, []string{"Exclude Hostnames", "Exclude Ports", "Network Interface"}, packetLevelOnlyParametersSet(map[string]interface{}{
		"excludeHostname":  []any{"example.com"},
		"excludePort":      []any{"22"},
		"networkInterface": []any{"eth0"},
	}))
}
