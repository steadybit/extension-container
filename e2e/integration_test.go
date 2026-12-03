// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package e2e

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math"
	"math/big"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_commons/diskfill"
	"github.com/steadybit/action-kit/go/action_kit_test/client"
	"github.com/steadybit/action-kit/go/action_kit_test/e2e"
	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	"github.com/steadybit/discovery-kit/go/discovery_kit_test/validate"
	"github.com/steadybit/extension-container/extcontainer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	acorev1 "k8s.io/client-go/applyconfigurations/core/v1"
)

var (
	steadybitCIDRs = getCIDRsFor("steadybit.com", 16)
)

func TestWithMinikube(t *testing.T) {
	extFactory := e2e.HelmExtensionFactory{
		Name: "extension-container",
		Port: 8086,
		ExtraArgs: func(m *e2e.Minikube) []string {
			args := []string{
				"--set", fmt.Sprintf("container.engine=%s", m.Runtime),
				"--set", "logging.level=debug",
				"--set", "discovery.attributes.excludes={container.label.*}",
			}
			// Published before install so the chart can mount it; this is what
			// enables the HTTPS path of 'Intercept HTTP Request'. A failure here is
			// not fatal to the suite — ExtraArgs runs outside a test, so panicking
			// would kill the whole run; leaving the CA unset instead makes only the
			// HTTPS case fail, with a readable assertion.
			if err := createInterceptCASecret(m); err != nil {
				log.Warn().Err(err).Msg("failed to publish the interception CA secret")
			} else {
				args = append(args, "--set", "tlsIntercept.existingSecret="+tlsInterceptSecretName)
			}
			//on cri-o runtimes, we need to set the ociRuntime to crun for minikube > 1.38
			if m.Runtime == "cri-o" {
				args = append(args,
					"--set", "containerEngines.cri-o.ociRuntime.path=crun",
					"--set", "containerEngines.cri-o.ociRuntime.root=/run/crun",
				)
			}
			return args
		},
	}

	e2e.WithMinikube(t, getMinikubeOptions(), &extFactory, []e2e.WithMinikubeTestCase{
		{
			Name: "validate discovery",
			Test: validateDiscovery,
		},
		{
			Name: "target discovery",
			Test: testDiscovery,
		},
		{
			Name: "stop container",
			Test: testStopContainer,
		},
		{
			Name: "pause container",
			Test: testPauseContainer,
		},
		{
			Name: "stress cpu",
			Test: testStressCpu,
		},
		{
			Name: "stress memory",
			Test: testStressMemory,
		},
		{
			Name: "stress io",
			Test: testStressIo,
		},
		{
			Name: "stress combine cpu and memory on same container",
			Test: testStressCombined,
		},
		{
			Name: "network blackhole",
			Test: testNetworkBlackhole,
		},
		{
			Name: "network blackhole (3 containers in one pod)",
			Test: testNetworkBlackhole3Containers,
		},
		{
			Name: "network blackhole localhost",
			Test: testNetworkBlackholeLocalhost,
		},
		{
			Name: "network tcp reset",
			Test: testNetworkTcpReset,
		},
		{
			Name: "network dependency faults (proxy: slow / intercept / L7 reset)",
			Test: testNetworkDependencyFault,
		},
		{
			Name: "network dependency fault attack localhost",
			Test: testNetworkDependencyFaultAttackLocalhost,
		},
		{
			Name: "network dependency fault over HTTPS (proxy: TLS interception)",
			Test: testNetworkDependencyFaultHTTPS,
		},
		{
			Name: "network dependency fault percentage per request (HTTP and HTTPS, intercept and L7 reset)",
			Test: testNetworkDependencyFaultPercentage,
		},
		{
			Name: "network delay",
			Test: testNetworkDelay,
		},
		{
			Name: "network delay (TCP PSH)",
			Test: testNetworkDelayTcpPsh,
		},
		{
			Name: "network delay with too many exclude ports",
			Test: testNetworkDelayTooManyExcludePorts,
		},
		{
			Name: "network block dns",
			Test: testNetworkBlockDns,
		},
		{
			Name: "network dns error injection",
			Test: testNetworkDNSErrorInjection,
		},
		{
			Name: "network dns error injection on two containers",
			Test: testNetworkDNSErrorInjectionTwoContainers,
		},
		{
			Name: "network dns error injection host network",
			Test: testNetworkDNSErrorInjectionHostNetwork,
		},
		{
			Name: "network limit bandwidth",
			Test: testNetworkLimitBandwidth,
		},
		{
			Name: "network package loss",
			Test: testNetworkPackageLoss,
		},
		{
			Name: "network package corruption",
			Test: testNetworkPackageCorruption,
		},
		{
			Name: "host network detection",
			Test: testHostNetwork,
		},
		{
			Name: "network tcp reset two containers on the same network",
			Test: testNetworkTcpResetOnTwoContainers,
		},
		{
			Name: "network delay two containers on the same network",
			Test: testNetworkDelayOnTwoContainers,
		},
		{
			Name: "network delay and bandwidth on the same container should error",
			Test: testNetworkDelayAndBandwidthOnSameContainer,
		},
		{
			Name: "network delay on a container that exits",
			Test: testNetworkDelayOnExitedContainer,
		},
		{
			Name: "fill disk",
			Test: testFillDisk,
		},
		{
			Name: "fill disk invalid path",
			Test: testFillDiskInvalidPath,
		},
		{
			Name: "fill disk oom kill",
			Test: testFillDiskOomKill,
		},
		{
			Name: "fill disk is freed when the extension is killed",
			Test: testFillDiskFreedWhenExtensionKilled,
		},
		{
			Name: "fill memory",
			Test: testFillMemory,
		},
		{
			Name: "fill memory with container stop",
			Test: testFillMemoryWithContainerStop,
		},
	})
}

func getMinikubeOptions() e2e.MinikubeOpts {
	var runtimes []e2e.Runtime
	if rawRuntimes, _ := os.LookupEnv("E2E_RUNTIMES"); rawRuntimes != "" {
		runtimes = []e2e.Runtime{}
	OUTER:
		for rawRuntime := range strings.SplitSeq(rawRuntimes, ",") {
			lower := strings.ToLower(strings.TrimSpace(rawRuntime))
			for _, runtime := range e2e.AllRuntimes {
				if lower == string(runtime) {
					runtimes = append(runtimes, runtime)
					continue OUTER
				}
			}
			log.Info().Msgf("Ignoring unknown runtime %s", rawRuntime)
		}
	} else {
		runtimes = e2e.AllRuntimes
	}

	mOpts := e2e.DefaultMinikubeOpts().WithRuntimes(runtimes...)

	if exec.Command("kvm-ok").Run() != nil {
		log.Info().Msg("KVM is not available, using docker driver")
		mOpts = mOpts.WithDriver("docker")
	} else {
		log.Info().Msg("KVM is available, using kvm driver")
		mOpts = mOpts.WithDriver("kvm2")
	}

	return mOpts
}

func testNetworkDelay(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	netperf := e2e.Netperf{Minikube: m}
	err := netperf.Deploy("delay")
	defer func() { _ = netperf.Delete() }()
	require.NoError(t, err)

	target, err := netperf.Target()
	require.NoError(t, err)

	tests := []struct {
		name                string
		ip                  []string
		hostname            []string
		port                []string
		excludeIp           []string
		excludePort         []string
		interfaces          []string
		restrictedEndpoints []action_kit_api.RestrictedEndpoint
		wantedDelay         bool
	}{
		{
			name:                "should delay all traffic",
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         true,
		},
		{
			name:                "should delay only port 5000 traffic",
			port:                []string{"5000"},
			interfaces:          []string{"eth0"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         true,
		},
		{
			name:                "should delay only port 80 traffic",
			port:                []string{"80"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         false,
		},
		{
			name:                "should delay only traffic for netperf",
			ip:                  []string{netperf.ServerIp},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         true,
		},
		{
			name:                "should delay only traffic for netperf using cidr",
			ip:                  []string{fmt.Sprintf("%s/32", netperf.ServerIp)},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         true,
		},
		{
			name:                "should not delay traffic for excluded cidr",
			excludeIp:           []string{fmt.Sprintf("%s/32", netperf.ServerIp)},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         false,
		},
		{
			name:                "should not delay traffic for excluded port",
			excludePort:         []string{"5000"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         false,
		},
		{
			name:                "should not delay traffic for excluded port range",
			excludePort:         []string{"4999-5001"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         false,
		},
		{
			name:                "should delay traffic when another port is excluded",
			excludePort:         []string{"1"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         true,
		},
		{
			name:                "should not delay included port when it is excluded, too",
			port:                []string{"5000"},
			excludePort:         []string{"5000"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			wantedDelay:         false,
		},
	}

	unaffectedLatency, err := netperf.MeasureLatency()
	require.NoError(t, err)

	for _, tt := range tests {
		delay := 200
		config := map[string]any{
			"duration":           20000,
			"networkDelay":       delay,
			"networkDelayJitter": false,
			"ip":                 tt.ip,
			"hostname":           tt.hostname,
			"port":               tt.port,
			"excludeIp":          tt.excludeIp,
			"excludePort":        tt.excludePort,
			"networkInterface":   tt.interfaces,
		}

		t.Run(tt.name, func(t *testing.T) {
			executionContext := &action_kit_api.ExecutionContext{RestrictedEndpoints: &tt.restrictedEndpoints}

			action, err := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target, config, executionContext)
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			if tt.wantedDelay {
				netperf.AssertLatency(t, unaffectedLatency+time.Duration(delay)*time.Millisecond*90/100, unaffectedLatency+time.Duration(delay)*time.Millisecond*350/100)
			} else {
				netperf.AssertLatency(t, 0, unaffectedLatency+40*time.Millisecond)
			}
			require.NoError(t, action.Cancel())

			netperf.AssertLatency(t, 0, unaffectedLatency+40*time.Millisecond)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

// 1000 scattered single exclude ports need about 4000 tc commands, more than an
// interface supports: the attack must be refused at Prepare, before it touches the
// container, instead of starting without effect and failing at Stop.
func testNetworkDelayTooManyExcludePorts(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-delay-too-many-ports")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	var ports []string
	for i := 0; i < 1000; i++ {
		ports = append(ports, strconv.Itoa(20001+2*i)) // not adjacent, so they cannot merge into ranges
	}
	config := map[string]any{
		"duration":     10000,
		"networkDelay": 200,
		"excludePort":  ports,
	}

	action, err := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	defer func() { _ = action.Cancel() }()
	require.ErrorContains(t, err, "tc commands per network interface")
	require.ErrorContains(t, err, "use port ranges")

	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkDelayTcpPsh(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-delay")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	pod, err := m.GetPod(nginx.Pod)
	require.NoError(t, err)

	tests := []struct {
		name                string
		ip                  []string
		hostname            []string
		port                []string
		interfaces          []string
		restrictedEndpoints []action_kit_api.RestrictedEndpoint
		wantedDelay         bool
		tcpPshOnly          bool
	}{
		{
			name:                "should delay all traffic",
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			tcpPshOnly:          true,
			wantedDelay:         true,
		},
		{
			name:                "should delay only port 5000 traffic",
			port:                []string{"5000"},
			interfaces:          []string{"eth0"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			tcpPshOnly:          true,
			wantedDelay:         false,
		},
		{
			name:                "should delay only port 80 traffic",
			port:                []string{"80"},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			tcpPshOnly:          true,
			wantedDelay:         true,
		},
		{
			name:                "should delay only traffic for nginx",
			ip:                  []string{pod.Status.PodIP},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			tcpPshOnly:          true,
			wantedDelay:         true,
		},
		{
			name:                "should delay only traffic for nginx using cidr",
			ip:                  []string{fmt.Sprintf("%s/32", pod.Status.PodIP)},
			restrictedEndpoints: generateRestrictedEndpoints(1500),
			tcpPshOnly:          true,
			wantedDelay:         true,
		},
	}

	nginx.AssertIsReachable(t, true)

	unaffectedLatency, err := nginx.MeasureHttpLatency()
	require.NoError(t, err)

	for _, tt := range tests {
		delay := 500
		config := map[string]any{
			"duration":           20000,
			"networkDelay":       delay,
			"networkDelayJitter": false,
			"ip":                 tt.ip,
			"hostname":           tt.hostname,
			"port":               tt.port,
			"networkInterface":   tt.interfaces,
			"tcpDataPacketsOnly": tt.tcpPshOnly,
		}

		t.Run(tt.name, func(t *testing.T) {
			executionContext := &action_kit_api.ExecutionContext{RestrictedEndpoints: &tt.restrictedEndpoints}

			action, err := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target, config, executionContext)
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			if tt.wantedDelay {
				nginx.AssertHttpLatency(t, unaffectedLatency+time.Duration(delay)*time.Millisecond*90/100, unaffectedLatency+time.Duration(delay)*time.Millisecond*110/100)
			} else {
				nginx.AssertHttpLatency(t, 0, unaffectedLatency+40*time.Millisecond)
			}
			require.NoError(t, action.Cancel())

			nginx.AssertHttpLatency(t, 0, unaffectedLatency+40*time.Millisecond)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func generateRestrictedEndpoints(count int) []action_kit_api.RestrictedEndpoint {
	address := net.IPv4(192, 168, 0, 1)
	result := make([]action_kit_api.RestrictedEndpoint, 0, count)

	for range count {
		result = append(result, action_kit_api.RestrictedEndpoint{
			Cidr:    fmt.Sprintf("%s/32", address.String()),
			PortMin: 8085,
			PortMax: 8086,
		})
		incrementIP(address, len(address)-1)
	}

	return result
}

func incrementIP(a net.IP, idx int) {
	if idx < 0 || idx >= len(a) {
		return
	}

	if idx == len(a)-1 && a[idx] >= 254 {
		a[idx] = 1
		incrementIP(a, idx-1)
	} else if a[idx] == 255 {
		a[idx] = 0
		incrementIP(a, idx-1)
	} else {
		a[idx]++
	}
}

func testNetworkPackageLoss(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	iperf := e2e.Iperf{Minikube: m}
	err := iperf.Deploy("loss")
	defer func() { _ = iperf.Delete() }()
	require.NoError(t, err)

	target, err := iperf.Target()
	require.NoError(t, err)

	tests := []struct {
		name        string
		ip          []string
		hostname    []string
		port        []string
		excludePort []string
		interfaces  []string
		wantedLoss  bool
	}{
		{
			name:       "should loose packages on all traffic",
			wantedLoss: true,
		},
		{
			name:       "should loose packages only on port 5001 traffic",
			port:       []string{"5001"},
			interfaces: []string{"eth0"},
			wantedLoss: true,
		},
		{
			name:       "should loose packages only on port 80 traffic",
			port:       []string{"80"},
			wantedLoss: false,
		},
		{
			name:        "should not loose packages on excluded port 5001 traffic",
			excludePort: []string{"5001"},
			wantedLoss:  false,
		},
	}

	for _, tt := range tests {
		loss := 10
		config := map[string]any{
			"duration":         20000,
			"networkLoss":      loss,
			"ip":               tt.ip,
			"hostname":         tt.hostname,
			"port":             tt.port,
			"excludePort":      tt.excludePort,
			"networkInterface": tt.interfaces,
		}

		t.Run(tt.name, func(t *testing.T) {
			action, err := e.RunAction(fmt.Sprintf("%s.network_package_loss", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			if tt.wantedLoss {
				iperf.AssertPackageLoss(t, float64(loss)*0.8, float64(loss)*1.2)
			} else {
				iperf.AssertPackageLoss(t, 0, 5)
			}
			require.NoError(t, action.Cancel())

			iperf.AssertPackageLoss(t, 0, 5)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkPackageCorruption(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	iperf := e2e.Iperf{Minikube: m}
	err := iperf.Deploy("corruption")
	defer func() { _ = iperf.Delete() }()
	require.NoError(t, err)

	target, err := iperf.Target()
	require.NoError(t, err)

	tests := []struct {
		name             string
		ip               []string
		hostname         []string
		port             []string
		excludePort      []string
		interfaces       []string
		wantedCorruption bool
	}{
		{
			name:             "should corrupt packages on all traffic",
			wantedCorruption: true,
		},
		{
			name:             "should corrupt packages only on port 5001 traffic",
			port:             []string{"5001"},
			interfaces:       []string{"eth0"},
			wantedCorruption: true,
		},
		{
			name:             "should corrupt packages only on port 80 traffic",
			port:             []string{"80"},
			wantedCorruption: false,
		},
		{
			name:             "should not corrupt packages on excluded port 5001 traffic",
			excludePort:      []string{"5001"},
			wantedCorruption: false,
		},
	}

	for _, tt := range tests {
		corruption := 10
		config := map[string]any{
			"duration":          20000,
			"networkCorruption": corruption,
			"ip":                tt.ip,
			"hostname":          tt.hostname,
			"port":              tt.port,
			"excludePort":       tt.excludePort,
			"networkInterface":  tt.interfaces,
		}

		t.Run(tt.name, func(t *testing.T) {
			action, err := e.RunAction(fmt.Sprintf("%s.network_package_corruption", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			if tt.wantedCorruption {
				iperf.AssertPackageLoss(t, float64(corruption)*0.8, float64(corruption)*1.2)
			} else {
				iperf.AssertPackageLoss(t, 0, 5)
			}
			require.NoError(t, action.Cancel())

			iperf.AssertPackageLoss(t, 0, 5)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkLimitBandwidth(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	iperf := e2e.Iperf{Minikube: m}

	err := iperf.Deploy("bandwidth")
	defer func() { _ = iperf.Delete() }()
	require.NoError(t, err)

	target, err := iperf.Target()
	require.NoError(t, err)

	tests := []struct {
		name        string
		ip          []string
		hostname    []string
		port        []string
		excludePort []string
		interfaces  []string
		wantedLimit bool
	}{
		{
			name:        "should limit bandwidth on all traffic",
			wantedLimit: true,
		},
		{
			name:        "should limit bandwidth only on port 5001 traffic",
			port:        []string{"5001"},
			interfaces:  []string{"eth0"},
			wantedLimit: true,
		},
		{
			name:        "should limit bandwidth only on port 80 traffic",
			port:        []string{"80"},
			wantedLimit: false,
		},
		{
			name:        "should not limit bandwidth on excluded port 5001 traffic",
			excludePort: []string{"5001"},
			wantedLimit: false,
		},
	}

	unlimited, err := iperf.MeasureBandwidth()
	require.NoError(t, err)
	limited := unlimited / 3

	for _, tt := range tests {
		config := map[string]any{
			"duration":         20000,
			"bandwidth":        fmt.Sprintf("%dmbit", int(limited)),
			"ip":               tt.ip,
			"hostname":         tt.hostname,
			"port":             tt.port,
			"excludePort":      tt.excludePort,
			"networkInterface": tt.interfaces,
		}

		t.Run(tt.name, func(t *testing.T) {
			action, err := e.RunAction(fmt.Sprintf("%s.network_bandwidth", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			if tt.wantedLimit {
				iperf.AssertBandwidth(t, limited*0.50, limited*1.20)
			} else {
				iperf.AssertBandwidth(t, unlimited*0.50, unlimited*1.20)
			}
			require.NoError(t, action.Cancel())
			iperf.AssertBandwidth(t, unlimited*0.50, unlimited*1.20)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkBlackhole(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-blackhole")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	gateway := nginxDefaultGateway(t, &nginx)

	tests := []struct {
		name             string
		ip               []string
		hostname         []string
		port             []string
		excludePort      []string
		wantedReachable  bool
		wantedReachesUrl bool
		wantedCanPing    bool
	}{
		{
			name:             "should blackhole all traffic",
			wantedReachable:  false,
			wantedReachesUrl: false,
			wantedCanPing:    false,
		},
		{
			name:             "should blackhole only port 8080 traffic",
			port:             []string{"8080"},
			wantedReachable:  true,
			wantedReachesUrl: true,
			wantedCanPing:    true,
		},
		{
			name:             "should blackhole only port 80, 443 traffic",
			port:             []string{"80", "443"},
			wantedReachable:  false,
			wantedReachesUrl: false,
			wantedCanPing:    true,
		},
		{
			name:             "should blackhole only traffic for steadybit.com",
			hostname:         []string{"steadybit.com"},
			wantedReachable:  true,
			wantedReachesUrl: false,
			wantedCanPing:    true,
		},
		{
			name:             "should blackhole only traffic for steadybit.com using CIDRs",
			ip:               steadybitCIDRs,
			wantedReachable:  true,
			wantedReachesUrl: false,
			wantedCanPing:    true,
		},
		{
			name:             "should blackhole all traffic but the excluded port 80",
			excludePort:      []string{"80"},
			wantedReachable:  true,
			wantedReachesUrl: false,
			wantedCanPing:    false,
		},
	}

	for _, tt := range tests {
		config := map[string]any{
			"duration":    10000,
			"ip":          tt.ip,
			"hostname":    tt.hostname,
			"port":        tt.port,
			"excludePort": tt.excludePort,
		}

		hostnameBefore, err := m.PodExec(nginx.Pod, "nginx", "hostname")
		require.NoError(t, err)

		t.Run(tt.name, func(t *testing.T) {
			nginx.AssertIsReachable(t, true)
			nginx.AssertCanReach(t, "https://steadybit.com", true)
			assertNginxCanPing(t, &nginx, gateway, true)

			action, err := e.RunAction(fmt.Sprintf("%s.network_blackhole", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			nginx.AssertIsReachable(t, tt.wantedReachable)
			nginx.AssertCanReach(t, "https://steadybit.com", tt.wantedReachesUrl)
			assertNginxCanPing(t, &nginx, gateway, tt.wantedCanPing)

			require.NoError(t, action.Cancel())
			nginx.AssertIsReachable(t, true)
			nginx.AssertCanReach(t, "https://steadybit.com", true)
			assertNginxCanPing(t, &nginx, gateway, true)
		})

		hostnameAfter, err := m.PodExec(nginx.Pod, "nginx", "hostname")
		require.NoError(t, err)

		require.Equal(t, hostnameBefore, hostnameAfter, "must not alter the hostname")
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

// nginxDefaultGateway returns the nginx pod's default-route gateway, used as an
// in-cluster ICMP target. It reliably answers ping when reachable and is still
// covered by a blackhole spanning 0.0.0.0/0, unlike a public host whose ICMP
// egress is unreliable on CI networks.
func nginxDefaultGateway(t *testing.T, nginx *e2e.Nginx) string {
	t.Helper()
	out, err := nginx.Minikube.PodExec(nginx.Pod, "nginx", "ip", "-4", "route", "show", "default")
	require.NoError(t, err)
	fields := strings.Fields(out)
	for i, f := range fields {
		if f == "via" && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	require.Failf(t, "default gateway not found", "could not parse default gateway from %q", out)
	return ""
}

// assertNginxCanPing runs a single ICMP echo from the nginx container to host
// and asserts whether it succeeds. It exercises a protocol without ports, which
// a port-scoped blackhole must leave untouched while a portless one must block.
func assertNginxCanPing(t *testing.T, nginx *e2e.Nginx, host string, expected bool) {
	t.Helper()
	e2e.Retry(t, 8, 500*time.Millisecond, func(r *e2e.R) {
		out, err := nginx.Minikube.PodExec(nginx.Pod, "nginx", "ping", "-c", "1", "-W", "2", host)
		if expected && err != nil {
			r.Failed = true
			_, _ = fmt.Fprintf(r.Log, "expected %s to be pingable from nginx, but was not: %s: %s", host, err, out)
		} else if !expected && err == nil {
			r.Failed = true
			_, _ = fmt.Fprintf(r.Log, "expected %s not to be pingable from nginx, but was", host)
		}
	})
}

func testNetworkBlackholeLocalhost(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-blackhole-localhost")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	// nginx listens on port 80 on all interfaces, including the container's loopback
	localhostUrl := "http://127.0.0.1:80/"

	tests := []struct {
		name                     string
		blockLocalhost           bool
		excludeIp                []string
		wantedLocalhostReachable bool
	}{
		{
			name:                     "should not blackhole localhost traffic by default",
			blockLocalhost:           false,
			wantedLocalhostReachable: true,
		},
		{
			name:                     "should blackhole localhost traffic when enabled",
			blockLocalhost:           true,
			wantedLocalhostReachable: false,
		},
		{
			name:                     "should not blackhole excluded localhost traffic",
			blockLocalhost:           true,
			excludeIp:                []string{"127.0.0.1"},
			wantedLocalhostReachable: true,
		},
	}

	for _, tt := range tests {
		config := map[string]any{
			"duration":       10000,
			"port":           []string{"80"},
			"excludeIp":      tt.excludeIp,
			"blockLocalhost": tt.blockLocalhost,
		}

		t.Run(tt.name, func(t *testing.T) {
			nginx.AssertCanReach(t, localhostUrl, true)
			nginx.AssertCanReach(t, "https://steadybit.com", true)

			action, err := e.RunAction(fmt.Sprintf("%s.network_blackhole", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			nginx.AssertCanReach(t, localhostUrl, tt.wantedLocalhostReachable)
			// non-matching traffic must stay untouched
			nginx.AssertCanReach(t, "https://steadybit.com", true)

			require.NoError(t, action.Cancel())
			nginx.AssertCanReach(t, localhostUrl, true)
			assertContainerHasDefaultLocalRule(t, m, &nginx)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

// assertContainerHasDefaultLocalRule checks the container's routing rules are
// back to the kernel default after the attack was reverted: exactly one local
// table lookup, the `0: from all lookup local` rule.
func assertContainerHasDefaultLocalRule(t *testing.T, m *e2e.Minikube, nginx *e2e.Nginx) {
	t.Helper()
	out, err := m.PodExec(nginx.Pod, "nginx", "ip", "rule", "show")
	require.NoError(t, err, out)

	var localRules []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "lookup local") {
			localRules = append(localRules, strings.Join(strings.Fields(line), " "))
		}
	}
	assert.Equal(t, []string{"0: from all lookup local"}, localRules, "ip rules not restored:\n%s", out)
}

func testNetworkBlackhole3Containers(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	additionalContainers := 5

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-blackhole", func(pod *acorev1.PodApplyConfiguration) {
		for i := range additionalContainers {
			pod.Spec.Containers = append(pod.Spec.Containers, acorev1.ContainerApplyConfiguration{
				Name:    new(fmt.Sprintf("bb-%d", i)),
				Image:   new("busybox"),
				Command: []string{"sleep", "300"},
			})
		}
	})

	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	targetNginx, err := nginx.Target()
	require.NoError(t, err)
	targets := []*action_kit_api.Target{targetNginx}

	for i := range additionalContainers {
		target, err := e2e.NewContainerTarget(m, nginx.Pod, fmt.Sprintf("bb-%d", i))
		require.NoError(t, err)
		targets = append(targets, target)
	}

	config := map[string]any{
		"duration": 10000,
	}

	nginx.AssertIsReachable(t, true)
	nginx.AssertCanReach(t, "https://steadybit.com", true)

	executionContext := &action_kit_api.ExecutionContext{
		AgentAwsAccountId: nil,
		RestrictedEndpoints: new([]action_kit_api.RestrictedEndpoint{
			{Cidr: "192.168.2.1/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.2/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.3/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.4/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.5/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.6/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.7/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.8/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.9/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.10/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.11/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.12/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.13/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.14/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.15/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "192.168.2.16/32", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a7e/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a7f/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a80/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a81/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a82/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a83/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a84/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a85/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a86/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a87/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a88/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a89/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a8a/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a8b/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a8c/128", PortMin: 8086, PortMax: 8088},
			{Cidr: "fe80::70c4:51ff:fe20:3a8e/128", PortMin: 8086, PortMax: 8088},
		}),
	}

	chActions := make(chan client.ActionExecution, len(targets))
	chErrors := make(chan error, len(targets))
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(target *action_kit_api.Target) {
			defer wg.Done()
			action, err := e.RunAction(fmt.Sprintf("%s.network_blackhole", extcontainer.BaseActionID), target, config, executionContext)
			chActions <- action
			if err != nil {
				chErrors <- err
			}
		}(t)
	}
	wg.Wait()
	close(chActions)

	var actions []client.ActionExecution
	for a := range chActions {
		actions = append(actions, a)
	}
	defer func(actions []client.ActionExecution) {
		for _, a := range actions {
			_ = a.Cancel()
		}
	}(actions)

	require.Empty(t, chErrors)

	nginx.AssertIsReachable(t, false)
	nginx.AssertCanReach(t, "https://steadybit.com", false)

	wg = sync.WaitGroup{}
	for _, a := range actions {
		wg.Add(1)
		go func(action client.ActionExecution) {
			defer wg.Done()
			if err := action.Cancel(); err != nil {
				chErrors <- err
			}
		}(a)
	}

	wg.Wait()
	require.Empty(t, chErrors)

	nginx.AssertIsReachable(t, true)
	nginx.AssertCanReach(t, "https://steadybit.com", true)
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkTcpReset(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-tcp-reset")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	tests := []struct {
		name             string
		ip               []string
		hostname         []string
		port             []string
		excludePort      []string
		interfaces       []string
		wantedReachable  bool
		wantedReachesUrl bool
	}{
		{
			name:             "should reset all traffic",
			wantedReachable:  false,
			wantedReachesUrl: false,
		},
		{
			name:             "should reset only port 8080 traffic",
			port:             []string{"8080"},
			wantedReachable:  true,
			wantedReachesUrl: true,
		},
		{
			name:             "should reset only port 80, 443 traffic",
			port:             []string{"80", "443"},
			wantedReachable:  false,
			wantedReachesUrl: false,
		},
		{
			name:             "should reset only traffic for steadybit.com",
			hostname:         []string{"steadybit.com"},
			wantedReachable:  true,
			wantedReachesUrl: false,
		},
		{
			name:             "should reset only traffic for steadybit.com using CIDRs",
			ip:               steadybitCIDRs,
			wantedReachable:  true,
			wantedReachesUrl: false,
		},
		{
			name:             "should not reset traffic for non-matching ip",
			ip:               []string{"8.8.0.0/16"},
			wantedReachable:  true,
			wantedReachesUrl: true,
		},
		{
			name:             "should reset only port 80, 443 traffic on eth0",
			port:             []string{"80", "443"},
			interfaces:       []string{"eth0"},
			wantedReachable:  false,
			wantedReachesUrl: false,
		},
		{
			name:             "should reset all traffic but the excluded port 80",
			excludePort:      []string{"80"},
			wantedReachable:  true,
			wantedReachesUrl: false,
		},
		{
			name:             "should reset port 443 traffic only, as port 80 is excluded",
			port:             []string{"80", "443"},
			excludePort:      []string{"80"},
			wantedReachable:  true,
			wantedReachesUrl: false,
		},
	}

	for _, tt := range tests {
		config := map[string]any{
			"duration":         10000,
			"ip":               tt.ip,
			"hostname":         tt.hostname,
			"port":             tt.port,
			"excludePort":      tt.excludePort,
			"networkInterface": tt.interfaces,
		}

		hostnameBefore, err := m.PodExec(nginx.Pod, "nginx", "hostname")
		require.NoError(t, err)

		t.Run(tt.name, func(t *testing.T) {
			nginx.AssertIsReachable(t, true)
			nginx.AssertCanReach(t, "https://steadybit.com", true)

			action, err := e.RunAction(fmt.Sprintf("%s.network_tcp_reset", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			nginx.AssertIsReachable(t, tt.wantedReachable)
			nginx.AssertCanReach(t, "https://steadybit.com", tt.wantedReachesUrl)

			require.NoError(t, action.Cancel())
			nginx.AssertIsReachable(t, true)
			nginx.AssertCanReach(t, "https://steadybit.com", true)
		})

		hostnameAfter, err := m.PodExec(nginx.Pod, "nginx", "hostname")
		require.NoError(t, err)

		require.Equal(t, hostnameBefore, hostnameAfter, "must not alter the hostname")
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

// testNetworkDependencyFault exercises the three transparent-proxy attacks on a
// container. The proxy runs in the target container's own netns and hooks its
// OUTPUT chain, so the container's own outbound traffic (nginx curl) is what gets
// intercepted.
func testNetworkDependencyFault(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	require.NoError(t, nginx.Deploy("nginx-dependency-fault"), "failed to create pod")
	defer func() { _ = nginx.Delete() }()
	target, err := nginx.Target()
	require.NoError(t, err)

	const host = "steadybit.com"

	t.Run("L7 reset drops the container's connections to the dependency", func(t *testing.T) {
		nginx.AssertCanReach(t, "https://"+host, true)
		config := map[string]any{
			"duration": 60000, "l7": true, "hostname": []string{host},
			"percentage": 100, "port": []string{"443"},
		}
		action, err := e.RunAction(fmt.Sprintf("%s.network_tcp_reset", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
		require.NoError(t, err)
		defer func() { _ = action.Cancel() }()

		nginx.AssertCanReach(t, "https://"+host, false)
		require.NoError(t, action.Cancel())
		nginx.AssertCanReach(t, "https://"+host, true)
	})

	t.Run("L7 reset with no ports intercepts every port", func(t *testing.T) {
		nginx.AssertCanReach(t, "https://"+host, true)
		config := map[string]any{
			"duration": 60000, "l7": true, "hostname": []string{host},
			"percentage": 100, "port": []string{},
		}
		action, err := e.RunAction(fmt.Sprintf("%s.network_tcp_reset", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
		require.NoError(t, err)
		defer func() { _ = action.Cancel() }()

		nginx.AssertCanReach(t, "https://"+host, false)
		require.NoError(t, action.Cancel())
		nginx.AssertCanReach(t, "https://"+host, true)
	})

	t.Run("intercept returns a synthesized status for cleartext HTTP", func(t *testing.T) {
		config := map[string]any{
			"duration": 60000, "hostname": []string{host},
			"percentage": 100, "port": "80", "httpStatus": 503,
		}
		action, err := e.RunAction(fmt.Sprintf("%s.network_dependency_http_response", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
		require.NoError(t, err)
		defer func() { _ = action.Cancel() }()

		e2e.Retry(t, 10, 500*time.Millisecond, func(r *e2e.R) {
			out, _ := m.PodExec(nginx.Pod, "nginx", "curl", "--max-time", "5", "-s", "-o", "/dev/null", "-w", "%{http_code}", "http://"+host)
			if code := strings.TrimSpace(out); code != "503" {
				r.Failed = true
				_, _ = fmt.Fprintf(r.Log, "expected synthesized 503, got %q", code)
			}
		})
		require.NoError(t, action.Cancel())
	})

	t.Run("slow dependency adds latency to the container's calls", func(t *testing.T) {
		// The suite configures an interception CA, so the attack decrypts HTTPS
		// to delay each request: the workload has to trust the CA, as a
		// customer's would.
		_, err := m.PodExec(nginx.Pod, "nginx", "sh", "-c",
			fmt.Sprintf("cat > /tmp/intercept-ca.crt <<'PEMEOF'\n%s\nPEMEOF", string(interceptCA.certPEM)))
		require.NoError(t, err, "failed to place the CA in the target")

		config := map[string]any{
			"duration": 60000, "hostname": []string{host},
			"percentage": 100, "port": "443", "delay": 2000,
		}
		action, err := e.RunAction(fmt.Sprintf("%s.network_dependency_latency", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
		require.NoError(t, err)
		defer func() { _ = action.Cancel() }()

		e2e.Retry(t, 10, 1*time.Second, func(r *e2e.R) {
			out, err := m.PodExec(nginx.Pod, "nginx", "curl", "--max-time", "10", "-s", "-o", "/dev/null", "-w", "%{time_total}",
				"--cacert", "/tmp/intercept-ca.crt", "https://"+host)
			if err != nil {
				r.Failed = true
				_, _ = fmt.Fprintf(r.Log, "request failed: %v", err)
				return
			}
			secs, _ := strconv.ParseFloat(strings.TrimSpace(out), 64)
			if secs < 1.5 {
				r.Failed = true
				_, _ = fmt.Fprintf(r.Log, "expected the 2s injected latency, but the call took only %.2fs", secs)
			}
		})
		require.NoError(t, action.Cancel())
	})

	requireAllSidecarsCleanedUp(t, m, e)
}

// testNetworkDependencyFaultAttackLocalhost checks that localhost traffic is
// only intercepted with Attack Localhost Traffic enabled. The localhost call
// mimics a sidecar proxying to its app: it goes to 127.0.0.1 with a Host
// header naming the dependency. The call to steadybit.com shows the proxy is
// active in every case.
func testNetworkDependencyFaultAttackLocalhost(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	require.NoError(t, nginx.Deploy("nginx-dependency-fault-localhost"), "failed to create pod")
	defer func() { _ = nginx.Delete() }()
	target, err := nginx.Target()
	require.NoError(t, err)

	const localDependency = "local-dependency"
	const remoteDependency = "steadybit.com"
	// nginx listens on port 80 on all interfaces, including the container's loopback
	localhostCall := []string{"-H", "Host: " + localDependency, "http://127.0.0.1:80/"}
	remoteCall := []string{"http://" + remoteDependency}

	tests := []struct {
		name            string
		attackLocalhost bool
		port            []string
		wantedLocalCode string
	}{
		{
			name:            "should not intercept localhost traffic by default",
			attackLocalhost: false,
			port:            []string{"80"},
			wantedLocalCode: "200",
		},
		{
			name:            "should intercept localhost traffic when enabled",
			attackLocalhost: true,
			port:            []string{"80"},
			wantedLocalCode: "503",
		},
		{
			name:            "should intercept localhost traffic on all ports when enabled",
			attackLocalhost: true,
			port:            []string{},
			wantedLocalCode: "503",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertHttpCode(t, m, &nginx, localhostCall, "200")

			config := map[string]any{
				"duration": 60000, "hostname": []string{localDependency, remoteDependency},
				"percentage": 100, "port": tt.port, "httpStatus": 503,
				"attackLocalhost": tt.attackLocalhost,
			}
			action, err := e.RunAction(fmt.Sprintf("%s.network_dependency_http_response", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			require.NoError(t, err)
			defer func() { _ = action.Cancel() }()

			assertHttpCode(t, m, &nginx, remoteCall, "503")
			assertHttpCode(t, m, &nginx, localhostCall, tt.wantedLocalCode)

			require.NoError(t, action.Cancel())
			assertHttpCode(t, m, &nginx, localhostCall, "200")
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

// assertHttpCode retries a curl from the nginx container until it returns the
// wanted status code.
func assertHttpCode(t *testing.T, m *e2e.Minikube, nginx *e2e.Nginx, curlArgs []string, wanted string) {
	t.Helper()
	args := append([]string{"curl", "--max-time", "5", "-s", "-o", "/dev/null", "-w", "%{http_code}"}, curlArgs...)
	e2e.Retry(t, 10, 500*time.Millisecond, func(r *e2e.R) {
		out, _ := m.PodExec(nginx.Pod, "nginx", args...)
		if code := strings.TrimSpace(out); code != wanted {
			r.Failed = true
			_, _ = fmt.Fprintf(r.Log, "%v: expected %s, got %q", curlArgs, wanted, code)
		}
	})
}

func testNetworkTcpResetOnTwoContainers(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-tcp-reset-double", func(pod *acorev1.PodApplyConfiguration) {
		pod.Spec.Containers = append(pod.Spec.Containers, acorev1.ContainerApplyConfiguration{
			Name:    new("sleeper"),
			Image:   new("alpine:latest"),
			Command: []string{"sleep", "10000"},
		})
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)
	target2, err := e2e.NewContainerTarget(m, nginx.Pod, "sleeper")
	require.NoError(t, err)

	config := map[string]any{
		"duration": 10000,
	}

	nginx.AssertIsReachable(t, true)

	action, err := e.RunAction(fmt.Sprintf("%s.network_tcp_reset", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{
		ExperimentKey: new("TEST-1"),
		ExecutionId:   new(12345),
	})
	defer func() { _ = action.Cancel() }()
	require.NoError(t, err)

	nginx.AssertIsReachable(t, false)

	action2, err2 := e.RunAction(fmt.Sprintf("%s.network_tcp_reset", extcontainer.BaseActionID), target2, config, &action_kit_api.ExecutionContext{
		ExperimentKey: new("TEST-2"),
		ExecutionId:   new(6789),
	})
	defer func() { _ = action2.Cancel() }()
	require.NoError(t, err2)

	nginx.AssertIsReachable(t, false)

	require.NoError(t, action.Cancel())
	require.NoError(t, action2.Cancel())

	nginx.AssertIsReachable(t, true)

	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkBlockDns(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-block-dns")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	tests := []struct {
		name             string
		ip               []string
		hostname         []string
		dnsPort          uint
		wantedReachable  bool
		wantedReachesUrl bool
	}{
		{
			name:             "should block dns traffic",
			dnsPort:          53,
			wantedReachable:  true,
			wantedReachesUrl: false,
		},
		{
			name:             "should block dns traffic on port 5353",
			dnsPort:          5353,
			wantedReachable:  true,
			wantedReachesUrl: true,
		},
	}

	for _, tt := range tests {
		config := map[string]any{
			"duration": 10000,
			"dnsPort":  tt.dnsPort,
		}

		t.Run(tt.name, func(t *testing.T) {
			nginx.AssertIsReachable(t, true)
			nginx.AssertCanReach(t, "https://steadybit.com", true)

			action, err := e.RunAction(fmt.Sprintf("%s.network_block_dns", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			nginx.AssertIsReachable(t, tt.wantedReachable)
			if tt.wantedReachesUrl {
				nginx.AssertCanReach(t, "https://steadybit.com", true)
			} else {
				nginx.AssertCannotReach(t, "https://steadybit.com", "Could not resolve host: steadybit.com")
			}
			require.NoError(t, action.Cancel())
			nginx.AssertIsReachable(t, true)
			nginx.AssertCanReach(t, "https://steadybit.com", true)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkDNSErrorInjection(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-dns-inject")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	tests := []struct {
		name              string
		dnsErrorType      []string
		port              string
		hostname          []string
		wantResolution    bool
		unmatchedHostname string
	}{
		{
			name:           "should inject NXDOMAIN",
			dnsErrorType:   []string{"NXDOMAIN"},
			wantResolution: false,
		},
		{
			name:           "should inject SERVFAIL",
			dnsErrorType:   []string{"SERVFAIL"},
			wantResolution: false,
		},
		{
			name:           "should inject TIMEOUT",
			dnsErrorType:   []string{"TIMEOUT"},
			wantResolution: false,
		},
		{
			name:           "should not affect non-matching port range",
			dnsErrorType:   []string{"NXDOMAIN"},
			port:           "8888-9999",
			wantResolution: true,
		},
		{
			name:              "should only inject for matching hostname",
			dnsErrorType:      []string{"NXDOMAIN"},
			hostname:          []string{"steadybit.com"},
			wantResolution:    false,
			unmatchedHostname: "kubernetes.io",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := map[string]any{
				"duration":     10000,
				"dnsErrorType": tt.dnsErrorType,
			}
			if tt.port != "" {
				config["port"] = tt.port
			}
			if tt.hostname != nil {
				config["hostname"] = tt.hostname
			}

			action, err := e.RunAction(fmt.Sprintf("%s.network_dns_error_injection", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			e2e.Retry(t, 8, 500*time.Millisecond, func(r *e2e.R) {
				out, err := m.PodExec(nginx.Pod, "nginx", "nslookup", "steadybit.com")
				combined := out
				if err != nil {
					combined = fmt.Sprintf("%s %v", out, err)
				}
				if tt.wantResolution && err != nil {
					r.Failed = true
					_, _ = fmt.Fprintf(r.Log, "expected nslookup to succeed, but got: %s", combined)
				} else if !tt.wantResolution && err == nil {
					r.Failed = true
					_, _ = fmt.Fprintf(r.Log, "expected nslookup to fail, but succeeded: %s", combined)
				}
			})

			if tt.unmatchedHostname != "" {
				e2e.Retry(t, 8, 500*time.Millisecond, func(r *e2e.R) {
					out, err := m.PodExec(nginx.Pod, "nginx", "nslookup", tt.unmatchedHostname)
					if err != nil {
						r.Failed = true
						_, _ = fmt.Fprintf(r.Log, "expected nslookup of unmatched host %q to succeed, but got: %s %v", tt.unmatchedHostname, out, err)
					}
				})
			}

			require.NoError(t, action.Cancel())
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkDNSErrorInjectionTwoContainers(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-dns-inject-two", func(pod *acorev1.PodApplyConfiguration) {
		pod.Spec.Containers = append(pod.Spec.Containers, acorev1.ContainerApplyConfiguration{
			Name:    new("sleeper"),
			Image:   new("alpine:latest"),
			Command: []string{"sleep", "10000"},
		})
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target1, err := nginx.Target()
	require.NoError(t, err)
	target2, err := e2e.NewContainerTarget(m, nginx.Pod, "sleeper")
	require.NoError(t, err)

	action1, err := e.RunAction(fmt.Sprintf("%s.network_dns_error_injection", extcontainer.BaseActionID), target1, map[string]any{
		"duration":     10000,
		"dnsErrorType": []string{"NXDOMAIN"},
	}, &action_kit_api.ExecutionContext{
		ExperimentKey: new("TEST-1"),
		ExecutionId:   new(12345),
	})
	defer func() { _ = action1.Cancel() }()
	require.NoError(t, err)

	action2, err := e.RunAction(fmt.Sprintf("%s.network_dns_error_injection", extcontainer.BaseActionID), target2, map[string]any{
		"duration":     10000,
		"dnsErrorType": []string{"SERVFAIL"},
	}, &action_kit_api.ExecutionContext{
		ExperimentKey: new("TEST-2"),
		ExecutionId:   new(6789),
	})
	defer func() { _ = action2.Cancel() }()
	require.NoError(t, err)

	nginx.AssertCannotReach(t, "https://steadybit.com", "Could not resolve host")

	require.NoError(t, action1.Cancel())
	require.NoError(t, action2.Cancel())
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkDNSErrorInjectionHostNetwork(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-dns-inject-hostnet", func(pod *acorev1.PodApplyConfiguration) {
		pod.Spec.HostNetwork = new(true)
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	tests := []struct {
		name              string
		failOnHostNetwork bool
		wantedError       bool
	}{
		{
			name:              "should fail with host network",
			failOnHostNetwork: true,
			wantedError:       true,
		},
		{
			name:              "should allow host network",
			failOnHostNetwork: false,
			wantedError:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := map[string]any{
				"duration":          10000,
				"dnsErrorType":      []string{"NXDOMAIN"},
				"failOnHostNetwork": tt.failOnHostNetwork,
			}

			action, err := e.RunAction(fmt.Sprintf("%s.network_dns_error_injection", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()

			if tt.wantedError {
				require.ErrorContains(t, err, "Container is using host network")
			} else {
				require.NoError(t, err)
				require.NoError(t, action.Cancel())
			}
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testStressCpu(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-stress-cpu", func(p *acorev1.PodApplyConfiguration) {
		p.Spec.Containers[0].Resources = &acorev1.ResourceRequirementsApplyConfiguration{
			Limits: &corev1.ResourceList{
				"cpu": resource.MustParse("200m"),
			},
		}
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	config := map[string]any{
		"duration": 5000,
		"cpuLoad":  50,
		"workers":  0,
	}

	hostnameBefore, err := m.PodExec(nginx.Pod, "nginx", "hostname")
	require.NoError(t, err)

	action, err := e.RunAction(fmt.Sprintf("%s.stress_cpu", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	defer func() { _ = action.Cancel() }()
	require.NoError(t, err)
	e2e.AssertProcessRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng", false)
	e2e.AssertLogContains(t, m, e.Pod, "container cpu limit is 200m")
	require.NoError(t, action.Cancel())
	e2e.AssertProcessNOTRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng")

	hostnameAfter, err := m.PodExec(nginx.Pod, "nginx", "hostname")
	require.NoError(t, err)

	require.Equal(t, hostnameBefore, hostnameAfter, "must not alter the hostname")
	requireAllSidecarsCleanedUp(t, m, e)
}

func testStressMemory(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	tests := []struct {
		name          string
		failOnOomKill bool
		performKill   bool
		wantedErr     *string
	}{
		{
			name:          "should perform successfully",
			failOnOomKill: false,
			performKill:   false,
			wantedErr:     nil,
		}, {
			name:          "should fail on oom kill",
			failOnOomKill: true,
			performKill:   true,
			wantedErr:     new("exit status 137"),
		}, {
			name:          "should not fail on oom kill",
			failOnOomKill: false,
			performKill:   true,
			wantedErr:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nginx := e2e.Nginx{Minikube: m}
			err := nginx.Deploy("nginx-stress-mem", func(p *acorev1.PodApplyConfiguration) {
				p.Spec.Containers[0].Resources = &acorev1.ResourceRequirementsApplyConfiguration{
					Limits: &corev1.ResourceList{
						"memory": resource.MustParse("500Mi"),
					},
				}
			})
			require.NoError(t, err, "failed to create pod")
			defer func() { _ = nginx.Delete() }()

			target, err := nginx.Target()
			require.NoError(t, err)

			config := map[string]any{
				"duration":      10000,
				"percentage":    1,
				"failOnOomKill": tt.failOnOomKill,
			}

			action, err := e.RunAction(fmt.Sprintf("%s.stress_mem", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			e2e.AssertProcessRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng", false)

			if tt.performKill {
				println("performing kill")
				require.NoError(t, m.SshExec("sudo pkill -9 stress-ng").Run())
			}

			if tt.wantedErr == nil {
				require.NoError(t, action.Cancel())
			} else {
				err := action.Wait()
				require.ErrorContains(t, err, *tt.wantedErr)
			}
			e2e.AssertProcessNOTRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng")
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testStressIo(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-stress-io", func(c *acorev1.PodApplyConfiguration) {
		c.Spec.Containers[0].VolumeMounts = []acorev1.VolumeMountApplyConfiguration{
			{
				Name:      new("host-tmp"),
				MountPath: new("/host-tmp"),
			},
		}
		c.Spec.Volumes = []acorev1.VolumeApplyConfiguration{
			{
				Name: new("host-tmp"),
				VolumeSourceApplyConfiguration: acorev1.VolumeSourceApplyConfiguration{
					HostPath: &acorev1.HostPathVolumeSourceApplyConfiguration{
						Path: new("/tmp"),
					},
				},
			},
		}
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	_, err = m.PodExec(nginx.Pod, "nginx", "mkdir", "-p", "/host-tmp/stressng")
	require.NoError(t, err)

	target, err := nginx.Target()
	require.NoError(t, err)

	for _, mode := range []string{"read_write_and_flush", "read_write", "flush"} {
		t.Run(mode, func(t *testing.T) {
			config := map[string]any{
				"duration":          20000,
				"path":              "/host-tmp/stressng",
				"mbytes_per_worker": 50,
				"workers":           1,
				"mode":              mode,
			}

			action, err := e.RunAction(fmt.Sprintf("%s.stress_io", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)
			e2e.AssertProcessRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng", false)
			require.NoError(t, action.Cancel())
			e2e.AssertProcessNOTRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng")

			out, err := m.PodExec(nginx.Pod, "nginx", "ls", "/host-tmp/stressng")
			require.NoError(t, err)
			space := strings.TrimSpace(out)
			require.Empty(t, space, "no stress-ng directories must be present")
		})
	}

	requireAllSidecarsCleanedUp(t, m, e)
}

func testFillDisk(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-fill-disk", func(c *acorev1.PodApplyConfiguration) {
		c.Spec.Containers[0].VolumeMounts = []acorev1.VolumeMountApplyConfiguration{
			{
				Name:      new("host-tmp"),
				MountPath: new("/host-tmp"),
			},
		}
		c.Spec.Volumes = []acorev1.VolumeApplyConfiguration{
			{
				Name: new("host-tmp"),
				VolumeSourceApplyConfiguration: acorev1.VolumeSourceApplyConfiguration{
					HostPath: &acorev1.HostPathVolumeSourceApplyConfiguration{
						Path: new("/tmp"),
					},
				},
			},
		}
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	pathToFill := "/host-tmp/filldisk"
	_, err = m.PodExec(nginx.Pod, "nginx", "mkdir", "-p", pathToFill)
	require.NoError(t, err)
	_, err = m.PodExec(nginx.Pod, "nginx", "chmod", "a-w", pathToFill)
	require.NoError(t, err)

	target, err := nginx.Target()
	require.NoError(t, err)

	var getDiskSpace = func(m *e2e.Minikube) diskfill.DiskUsage {
		dfOutput, err := m.PodExec(nginx.Pod, "nginx", "df", "-Pk", pathToFill)
		require.NoError(t, err)

		diskSpace, err := diskfill.CalculateDiskUsage(bytes.NewReader([]byte(dfOutput)))
		require.NoError(t, err)

		log.Debug().Msgf("Disk usage on Host: %+v", diskSpace)
		return diskSpace
	}

	type testCase struct {
		name           string
		mode           diskfill.Mode
		size           int
		blockSize      int
		method         diskfill.Method
		wantedFileSize func(m *e2e.Minikube) int
		wantedDelta    int
		wantedLog      *string
	}
	testCases := []testCase{
		{
			name:      "fill disk with percentage (fallocate)",
			mode:      diskfill.Percentage,
			size:      80,
			blockSize: 0,
			method:    diskfill.AtOnce,
			wantedFileSize: func(m *e2e.Minikube) int {
				diskSpace := getDiskSpace(m)
				return int(((diskSpace.Capacity * 80 / 100) - diskSpace.Used) / 1024)
			},
			wantedDelta: 512,
		},
		{
			name:      "fill disk with megabytes to fill (fallocate)",
			mode:      diskfill.MBToFill,
			size:      1 * 1024, // 1GB
			blockSize: 0,
			method:    diskfill.AtOnce,
			wantedFileSize: func(_ *e2e.Minikube) int {
				return 1 * 1024
			},
			wantedDelta: 0,
		},
		{
			name:      "fill disk with megabytes left (fallocate)",
			mode:      diskfill.MBLeft,
			size:      2 * 1024, // 2GB
			blockSize: 0,
			method:    diskfill.AtOnce,
			wantedFileSize: func(m *e2e.Minikube) int {
				diskSpace := getDiskSpace(m)
				return int(diskSpace.Available-(int64(2*1024*1024))) / 1024
			},
			wantedDelta: 512,
		},
		{
			name:      "fill disk with percentage (dd)",
			mode:      diskfill.Percentage,
			size:      80,
			blockSize: 5,
			method:    diskfill.OverTime,
			wantedFileSize: func(m *e2e.Minikube) int {
				diskSpace := getDiskSpace(m)
				return int(((diskSpace.Capacity * 80 / 100) - diskSpace.Used) / 1024)
			},
			wantedDelta: 512,
		},
		{
			name:      "fill disk with megabytes to fill (dd)",
			mode:      diskfill.MBToFill,
			size:      3 * 1024, // 1GB
			blockSize: 1,
			method:    diskfill.OverTime,
			wantedFileSize: func(_ *e2e.Minikube) int {
				return 3 * 1024
			},
			wantedDelta: 0,
		},
		{
			name:      "fill disk with megabytes left (dd)",
			mode:      diskfill.MBLeft,
			size:      1 * 1024,
			blockSize: 5,
			method:    diskfill.OverTime,
			wantedFileSize: func(m *e2e.Minikube) int {
				diskSpace := getDiskSpace(m)
				return int(diskSpace.Available-(int64(1*1024*1024))) / 1024
			},
			wantedDelta: 512,
		},
		{
			name:      "fill disk with bigger blocksize (dd)",
			mode:      diskfill.MBToFill,
			size:      3 * 1024, // 3GB
			blockSize: 2 * 1024, // 2GB
			method:    diskfill.OverTime,
			wantedFileSize: func(_ *e2e.Minikube) int {
				return 3 * 1024 // 4GB
			},
			wantedDelta: 512,
		},
		{
			name:      "fill disk with noop because disk is already full (dd)",
			mode:      diskfill.Percentage,
			size:      0,
			blockSize: 1,
			method:    diskfill.OverTime,
			wantedFileSize: func(_ *e2e.Minikube) int {
				return 4 * 1024 // 4GB
			},
			wantedDelta: -1,
			wantedLog:   new("disk is already filled up to"),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			config := map[string]any{
				"duration":  60000,
				"path":      pathToFill,
				"size":      testCase.size,
				"mode":      string(testCase.mode),
				"blocksize": testCase.blockSize,
				"method":    string(testCase.method),
			}
			wantedFileSize := testCase.wantedFileSize(m)
			action, err := e.RunAction(fmt.Sprintf("%s.fill_disk", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			if testCase.wantedDelta >= 0 {
				assertHeldFillSize(t, m, wantedFileSize, testCase.wantedDelta)
			}

			if testCase.wantedLog != nil {
				e2e.AssertLogContains(t, m, e.Pod, *testCase.wantedLog)
			}

			require.NoError(t, action.Cancel())

			if testCase.method == diskfill.OverTime {
				e2e.AssertProcessNOTRunningInContainer(t, m, nginx.Pod, "nginx", "dd")
			} else {
				e2e.AssertProcessNOTRunningInContainer(t, m, nginx.Pod, "nginx", "fallocate")
			}

			requireNoHeldFill(t, m)
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testFillDiskInvalidPath(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	t.Run("non-existent path", func(t *testing.T) {
		nginx := e2e.Nginx{Minikube: m}
		err := nginx.Deploy("nginx-fill-disk-invalid")
		require.NoError(t, err, "failed to create pod")
		defer func() { _ = nginx.Delete() }()

		target, err := nginx.Target()
		require.NoError(t, err)

		config := map[string]any{
			"duration":  30000,
			"path":      "/non-existent-path",
			"size":      100,
			"mode":      string(diskfill.MBToFill),
			"blocksize": 5,
			"method":    string(diskfill.AtOnce),
		}

		_, err = e.RunAction(fmt.Sprintf("%s.fill_disk", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
		require.Error(t, err)
		require.ErrorContains(t, err, "is not accessible")
	})

	t.Run("read-only filesystem", func(t *testing.T) {
		nginx := e2e.Nginx{Minikube: m}
		err := nginx.Deploy("nginx-fill-disk-ro", func(c *acorev1.PodApplyConfiguration) {
			readOnly := true
			c.Spec.Containers[0].VolumeMounts = []acorev1.VolumeMountApplyConfiguration{
				{
					Name:      new("readonly-vol"),
					MountPath: new("/readonly-vol"),
					ReadOnly:  &readOnly,
				},
			}
			c.Spec.Volumes = []acorev1.VolumeApplyConfiguration{
				{
					Name: new("readonly-vol"),
					VolumeSourceApplyConfiguration: acorev1.VolumeSourceApplyConfiguration{
						EmptyDir: &acorev1.EmptyDirVolumeSourceApplyConfiguration{},
					},
				},
			}
		})
		require.NoError(t, err, "failed to create pod")
		defer func() { _ = nginx.Delete() }()

		target, err := nginx.Target()
		require.NoError(t, err)

		config := map[string]any{
			"duration":  30000,
			"path":      "/readonly-vol",
			"size":      100,
			"mode":      string(diskfill.MBToFill),
			"blocksize": 5,
			"method":    string(diskfill.AtOnce),
		}

		_, err = e.RunAction(fmt.Sprintf("%s.fill_disk", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
		require.Error(t, err)
		require.ErrorContains(t, err, "does not exist or is not writable")
	})

	requireAllSidecarsCleanedUp(t, m, e)
}

func testFillDiskOomKill(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	tests := []struct {
		name          string
		failOnOomKill bool
		wantedErr     *string
	}{
		{
			name:          "should fail on oom kill",
			failOnOomKill: true,
			wantedErr:     new("exit status 137"),
		},
		{
			name:          "should not fail on oom kill",
			failOnOomKill: false,
			wantedErr:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nginx := e2e.Nginx{Minikube: m}
			medium := corev1.StorageMediumMemory
			err := nginx.Deploy("nginx-fill-disk-oom", func(c *acorev1.PodApplyConfiguration) {
				c.Spec.Containers[0].Resources = &acorev1.ResourceRequirementsApplyConfiguration{
					Limits: &corev1.ResourceList{
						"memory": resource.MustParse("100Mi"),
					},
				}
				c.Spec.Containers[0].VolumeMounts = []acorev1.VolumeMountApplyConfiguration{
					{
						Name:      new("memory-disk"),
						MountPath: new("/memory-disk"),
					},
				}
				c.Spec.Volumes = []acorev1.VolumeApplyConfiguration{
					{
						Name: new("memory-disk"),
						VolumeSourceApplyConfiguration: acorev1.VolumeSourceApplyConfiguration{
							EmptyDir: &acorev1.EmptyDirVolumeSourceApplyConfiguration{
								Medium: &medium,
							},
						},
					},
				}
			})
			require.NoError(t, err, "failed to create pod")
			defer func() { _ = nginx.Delete() }()

			target, err := nginx.Target()
			require.NoError(t, err)

			config := map[string]any{
				"duration":      60000,
				"path":          "/memory-disk",
				"size":          200,
				"mode":          string(diskfill.MBToFill),
				"blocksize":     5,
				"method":        string(diskfill.OverTime),
				"failOnOomKill": tt.failOnOomKill,
			}

			action, err := e.RunAction(fmt.Sprintf("%s.fill_disk", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			require.NoError(t, err)

			// Await status endpoint call
			time.Sleep(5 * time.Second)

			if tt.wantedErr == nil {
				require.NoError(t, action.Cancel())
			} else {
				err = action.Wait()
				require.ErrorContains(t, err, *tt.wantedErr)
			}
		})
	}

	requireAllSidecarsCleanedUp(t, m, e)
}

func testPauseContainer(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" {
		t.Skip("pause is not supported in cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-pause")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	status, err := nginx.ContainerStatus()
	require.NoError(t, err)
	require.NotNil(t, status)

	ts := make(chan time.Time, 10)
	go func() {
		require.NoError(t, e2e.WaitForContainerStatusUsingContainerEngine(m, status.ContainerID, "paused"))
		ts <- time.Now()
		require.NoError(t, e2e.WaitForContainerStatusUsingContainerEngine(m, status.ContainerID, "running"))
		ts <- time.Now()
	}()

	config := map[string]any{
		"duration": 5000,
	}
	action, err := e.RunAction(fmt.Sprintf("%s.pause", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	defer func() { _ = action.Cancel() }()
	require.NoError(t, err)
	err = action.Wait()
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var start, end time.Time
	select {
	case <-ctx.Done():
		require.Failf(t, "timeout", "container was not paused")
	case start = <-ts:
	}
	select {
	case <-ctx.Done():
		require.Failf(t, "timeout", "container was not resumed")
	case end = <-ts:
	}
	duration := end.Sub(start)
	assert.True(t, duration >= 4*time.Second && duration < 5500*time.Millisecond, "container expected to be paused for ~5s but was paused for %s", duration)
}

func testStopContainer(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	// The nginx image runs /docker-entrypoint.sh as PID 1 for several hundred
	// milliseconds before it exec's nginx. Kubelet reports the pod Running as soon
	// as that shell is spawned, and a shell running as PID 1 silently drops
	// SIGTERM/SIGQUIT. A graceful stop issued in that window is lost and the
	// runtime escalates to SIGKILL after its 10s grace period (exit 137, pod
	// Failed). Add a readiness probe and wait for Ready so nginx is the one
	// receiving the signal.
	withReadinessProbe := func(pod *acorev1.PodApplyConfiguration) {
		pod.Spec.Containers[0].ReadinessProbe = acorev1.Probe().
			WithHTTPGet(acorev1.HTTPGetAction().WithPort(intstr.FromInt32(80))).
			WithPeriodSeconds(1)
	}

	nginx := e2e.Nginx{Minikube: m}
	nginx2 := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-stop", withReadinessProbe)
	require.NoError(t, err, "failed to create pod")
	err = nginx2.Deploy("nginx-stop-2", withReadinessProbe)
	require.NoError(t, err, "failed to create pod 2")
	defer func() { _ = nginx.Delete() }()
	defer func() { _ = nginx2.Delete() }()
	require.NoError(t, m.WaitForPodReady(nginx.Pod, 30*time.Second))
	require.NoError(t, m.WaitForPodReady(nginx2.Pod, 30*time.Second))

	target, err := nginx.Target()
	require.NoError(t, err)
	target2, err := nginx2.Target()
	require.NoError(t, err)

	config := map[string]any{
		"graceful": true,
	}
	go func() {
		action, err := e.RunAction(fmt.Sprintf("%s.stop", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
		defer func() { _ = action.Cancel() }()
		require.NoError(t, err)
		require.NoError(t, action.Wait())
	}()
	action2, err2 := e.RunAction(fmt.Sprintf("%s.stop", extcontainer.BaseActionID), target2, config, &action_kit_api.ExecutionContext{})

	defer func() { _ = action2.Cancel() }()
	require.NoError(t, err2)
	require.NoError(t, action2.Wait())

	require.NoError(t, m.WaitForPodPhase(nginx.Pod, corev1.PodSucceeded, 30*time.Second))
	require.NoError(t, m.WaitForPodPhase(nginx2.Pod, corev1.PodSucceeded, 30*time.Second))

	status, err := nginx.ContainerStatus()
	require.NoError(t, err)
	require.NotNil(t, status)
	assert.NotNil(t, status.State.Terminated, "container should be terminated")

	status2, err := nginx2.ContainerStatus()
	require.NoError(t, err)
	require.NotNil(t, status2)
	assert.NotNil(t, status2.State.Terminated, "container should be terminated")
}

func validateDiscovery(t *testing.T, _ *e2e.Minikube, e *e2e.Extension) {
	assert.NoError(t, validate.ValidateEndpointReferences("/", e.Client))
}

func testDiscovery(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-discovery")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	target, err := e2e.PollForTarget(ctx, e, "com.steadybit.extension_container.container", func(target discovery_kit_api.Target) bool {
		return e2e.HasAttribute(target, "k8s.pod.name", "nginx-discovery")
	})
	require.NoError(t, err)
	assert.Equal(t, target.TargetType, "com.steadybit.extension_container.container")
	assert.NotContains(t, target.Attributes, "container.label.maintainer")
	assert.Equal(t, []string{m.Profile}, target.Attributes["host.hostname"])
	assert.Equal(t, []string{m.Profile}, target.Attributes["host.domainname"])

	targets, err := e.DiscoverTargets("com.steadybit.extension_container.container")
	require.NoError(t, err)
	for _, target := range targets {
		for _, img := range target.Attributes["container.image"] {
			assert.NotContains(t, img, "pause", "pause container should not be discovered")
		}
	}
}

func testHostNetwork(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-network-host", func(pod *acorev1.PodApplyConfiguration) {
		pod.Spec.HostNetwork = new(true)
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	tests := []struct {
		name              string
		failOnHostNetwork bool
		wantedError       bool
	}{
		{
			name:              "should fail with host network",
			failOnHostNetwork: true,
			wantedError:       true,
		},
		{
			name:              "should allow host network",
			failOnHostNetwork: false,
			wantedError:       false,
		},
	}

	for _, tt := range tests {
		config := map[string]any{
			"duration":          10000,
			"port":              []string{"80"},
			"failOnHostNetwork": tt.failOnHostNetwork,
		}

		t.Run(tt.name, func(t *testing.T) {
			action, err := e.RunAction(fmt.Sprintf("%s.network_blackhole", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()

			if tt.wantedError {
				require.ErrorContains(t, err, "Container is using host network")
			} else {
				require.NoError(t, err)
				require.NoError(t, action.Cancel())
			}
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkDelayOnTwoContainers(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-double", func(pod *acorev1.PodApplyConfiguration) {
		pod.Spec.Containers = append(pod.Spec.Containers, acorev1.ContainerApplyConfiguration{
			Name:    new("sleeper"),
			Image:   new("alpine:latest"),
			Command: []string{"sleep", "10000"},
		},
		)
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)
	target2, err := e2e.NewContainerTarget(m, nginx.Pod, "sleeper")
	require.NoError(t, err)

	config := map[string]any{
		"duration":     10000,
		"networkDelay": 200,
	}

	action, err := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{
		ExperimentKey: new("TEST-1"),
		ExecutionId:   new(12345),
	})
	defer func() { _ = action.Cancel() }()
	require.NoError(t, err)

	action2, err2 := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target2, config, &action_kit_api.ExecutionContext{
		ExperimentKey: new("TEST-2"),
		ExecutionId:   new(6789),
	})
	defer func() { _ = action2.Cancel() }()
	require.NoError(t, err2)

	requireAllSidecarsCleanedUp(t, m, e)
}

func testNetworkDelayAndBandwidthOnSameContainer(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx")
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	configDelay := map[string]any{
		"duration":     10000,
		"networkDelay": 200,
	}
	actionDelay, err := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target, configDelay, &action_kit_api.ExecutionContext{})
	defer func() { _ = actionDelay.Cancel() }()
	require.NoError(t, err)

	configLimit := map[string]any{
		"duration":  10000,
		"bandwidth": "200mbit",
	}
	actionLimit, err2 := e.RunAction(fmt.Sprintf("%s.network_bandwidth", extcontainer.BaseActionID), target, configLimit, &action_kit_api.ExecutionContext{})
	defer func() { _ = actionLimit.Cancel() }()
	require.ErrorContains(t, err2, "running multiple network attacks at the same time on the same network namespace is not supported")

	requireAllSidecarsCleanedUp(t, m, e)
}

// The stop of an attack whose container exited must reach netfault.Revert, which
// stops tracking the attack as active: the kernel may reuse the namespace id for
// another pod, whose first attack would otherwise be rejected.
func testNetworkDelayOnExitedContainer(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	config := map[string]any{
		"duration":     60000,
		"networkDelay": 200,
	}

	nginx := e2e.Nginx{Minikube: m}
	require.NoError(t, nginx.Deploy("nginx-net-exited"), "failed to create pod")
	netNs, err := m.PodExec(nginx.Pod, "nginx", "readlink", "/proc/self/ns/net")
	require.NoError(t, err)
	target, err := nginx.Target()
	require.NoError(t, err)

	action, err := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	defer func() { _ = action.Cancel() }()
	require.NoError(t, err)

	require.NoError(t, nginx.Delete())
	require.Eventually(t, func() bool {
		_, err := m.GetClient().CoreV1().Pods(nginx.Pod.GetNamespace()).Get(context.Background(), nginx.Pod.GetName(), metav1.GetOptions{})
		return errors.IsNotFound(err)
	}, 30*time.Second, 500*time.Millisecond, "pod was not deleted")
	// the pod object is gone before its containers, wait for the network namespace to be released
	require.Eventually(t, func() bool {
		cmd := m.SshExec("sudo sh -c 'for p in /proc/[0-9]*; do readlink $p/ns/net; done 2>/dev/null; true'")
		// SshExec presets stdout/stderr, which Output refuses to overwrite
		cmd.Stdout, cmd.Stderr = nil, nil
		out, err := cmd.Output()
		return err == nil && strings.Contains(string(out), "net:[") && !strings.Contains(string(out), strings.TrimSpace(netNs))
	}, 60*time.Second, time.Second, "network namespace was not released")

	require.NoError(t, action.Cancel(), "stop must succeed when the network namespace is gone")
	e2e.AssertLogContains(t, m, e.Pod, "skipping revert of a network attack, its network namespace is gone")

	next := e2e.Nginx{Minikube: m}
	require.NoError(t, next.Deploy("nginx-net-exited"), "failed to create pod")
	defer func() { _ = next.Delete() }()
	target, err = next.Target()
	require.NoError(t, err)

	nextAction, err := e.RunAction(fmt.Sprintf("%s.network_delay", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	defer func() { _ = nextAction.Cancel() }()
	require.NoError(t, err)
	require.NoError(t, nextAction.Cancel())

	requireAllSidecarsCleanedUp(t, m, e)
}

func testStressCombined(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-stress-combined", func(p *acorev1.PodApplyConfiguration) {
		p.Spec.Containers[0].Resources = &acorev1.ResourceRequirementsApplyConfiguration{
			Limits: &corev1.ResourceList{
				"memory": resource.MustParse("1Gi"),
			},
		}
	})
	require.NoError(t, err, "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	memConfig := map[string]any{
		"duration":   10_000,
		"percentage": 1,
	}
	memAction, err := e.RunAction(fmt.Sprintf("%s.stress_mem", extcontainer.BaseActionID), target, memConfig, &action_kit_api.ExecutionContext{})
	defer func() { _ = memAction.Cancel() }()
	require.NoError(t, err)

	cpuConfig := map[string]any{
		"duration": 10_000,
		"cpuLoad":  10,
		"workers":  1,
	}
	cpuAction, err := e.RunAction(fmt.Sprintf("%s.stress_cpu", extcontainer.BaseActionID), target, cpuConfig, &action_kit_api.ExecutionContext{})
	defer func() { _ = cpuAction.Cancel() }()
	require.NoError(t, err)

	e2e.AssertProcessRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng", false)

	require.NoError(t, memAction.Wait())
	require.NoError(t, cpuAction.Wait())

	e2e.AssertProcessNOTRunningInContainer(t, m, nginx.Pod, "nginx", "stress-ng")

	requireAllSidecarsCleanedUp(t, m, e)
}

func testFillMemory(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	tests := []struct {
		name          string
		failOnOomKill bool
		performKill   bool
		wantedErr     *string
	}{
		{
			name:          "should perform successfully",
			failOnOomKill: false,
			performKill:   false,
			wantedErr:     nil,
		}, {
			name:          "should fail on oom kill",
			failOnOomKill: true,
			performKill:   true,
			wantedErr:     new("signal: killed"),
		}, {
			name:          "should not fail on oom kill",
			failOnOomKill: false,
			performKill:   true,
			wantedErr:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nginx := e2e.Nginx{Minikube: m}
			err := nginx.Deploy("nginx-stress-mem", func(p *acorev1.PodApplyConfiguration) {
				p.Spec.Containers[0].Resources = &acorev1.ResourceRequirementsApplyConfiguration{
					Limits: &corev1.ResourceList{
						"memory": resource.MustParse("100Mi"),
					},
				}
			})
			require.NoError(t, err, "failed to create pod")
			defer func() { _ = nginx.Delete() }()

			target, err := nginx.Target()
			require.NoError(t, err)

			config := map[string]any{
				"duration":      10000,
				"size":          80,
				"unit":          "%",
				"mode":          "usage",
				"failOnOomKill": tt.failOnOomKill,
			}

			action, err := e.RunAction(fmt.Sprintf("%s.fill_mem", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
			defer func() { _ = action.Cancel() }()
			require.NoError(t, err)

			e2e.AssertProcessRunningInContainer(t, m, nginx.Pod, "nginx", "memfill", false)

			if tt.performKill {
				println("performing kill")
				require.NoError(t, m.SshExec("sudo pkill -9 memfill").Run())
			}

			if tt.wantedErr == nil {
				require.NoError(t, action.Cancel())
			} else {
				err := action.Wait()
				require.ErrorContains(t, err, *tt.wantedErr)
			}
			e2e.AssertProcessNOTRunningInContainer(t, m, nginx.Pod, "nginx", "memfill")
		})
	}
	requireAllSidecarsCleanedUp(t, m, e)
}

func testFillMemoryWithContainerStop(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	err := nginx.Deploy("nginx-fill-mem-stop", func(p *acorev1.PodApplyConfiguration) {
		p.Spec.Containers[0].Resources = &acorev1.ResourceRequirementsApplyConfiguration{
			Limits: &corev1.ResourceList{
				"memory": resource.MustParse("100Mi"),
			},
		}
	})
	require.NoError(t, err, "failed to create pod")

	target, err := nginx.Target()
	require.NoError(t, err)

	config := map[string]any{
		"duration":      60000,
		"size":          50,
		"unit":          "%",
		"mode":          "usage",
		"failOnOomKill": false,
	}

	action, err := e.RunAction(fmt.Sprintf("%s.fill_mem", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	require.NoError(t, err)

	e2e.AssertProcessRunningInContainer(t, m, nginx.Pod, "nginx", "memfill", false)

	status, err := nginx.ContainerStatus()
	require.NoError(t, err)
	require.NotNil(t, status)

	// Delete the pod while the attack is running
	_ = nginx.Delete()

	// Await status endpoint call
	time.Sleep(5 * time.Second)

	// The action stop should handle the missing container gracefully
	err = action.Cancel()
	require.NoError(t, err)

	requireAllSidecarsCleanedUp(t, m, e)
}

func requireAllSidecarsCleanedUp(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	t.Helper()
	out, err := m.PodExec(e.Pod, "extension", "ls", "/tmp/steadybit/containers")
	if strings.Contains(out, "No such file or directory") {
		return
	}
	require.NoError(t, err)
	space := strings.TrimSpace(out)
	require.Empty(t, space, "no sidecar directories must be present")
}

func testFillDiskFreedWhenExtensionKilled(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	nginx := e2e.Nginx{Minikube: m}
	require.NoError(t, nginx.Deploy("nginx-fill-disk-killed"), "failed to create pod")
	defer func() { _ = nginx.Delete() }()

	target, err := nginx.Target()
	require.NoError(t, err)

	config := map[string]any{
		"duration":  600_000,
		"path":      "/tmp",
		"size":      512,
		"mode":      string(diskfill.MBToFill),
		"blocksize": 0,
		"method":    string(diskfill.AtOnce),
	}
	action, err := e.RunAction(fmt.Sprintf("%s.fill_disk", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	require.NoError(t, err)
	defer func() {
		require.NoError(t, e.ResetConfig())
		_ = action.Cancel()
		// The killed extension could not delete the sidecar's bundle, and /tmp is an emptyDir that survives the restart.
		out, err := m.PodExec(e.Pod, "extension", "sh", "-c", "rm -rf /tmp/steadybit/containers/*")
		require.NoError(t, err, out)
	}()
	assertHeldFillSize(t, m, 512, 0)

	// the kill drops the extension's in-memory coverage counters, collect them first
	e2e.CollectCoverage(m, e)
	out, err := runInMinikube(m, "sudo pkill -9 -x extension")
	require.NoError(t, err, string(out))

	requireNoHeldFill(t, m)
}

func runInMinikube(m *e2e.Minikube, arg ...string) ([]byte, error) {
	cmd := m.SshExec(arg...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.CombinedOutput()
}

// heldFillSizes returns the sizes of the unlinked disk-fill files held open on the node.
func heldFillSizes(m *e2e.Minikube) ([]int, error) {
	out, err := runInMinikube(m, `sudo find /proc/[0-9]*/fd -lname "*/disk-fill (deleted)" -exec stat -L -c %s {} + 2>/dev/null; true`)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, out)
	}
	var sizes []int
	for _, field := range strings.Fields(string(out)) {
		size, err := strconv.Atoi(field)
		if err != nil {
			return nil, fmt.Errorf("unexpected output: %s", out)
		}
		sizes = append(sizes, size)
	}
	return sizes, nil
}

func requireNoHeldFill(t *testing.T, m *e2e.Minikube) {
	t.Helper()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		sizes, err := heldFillSizes(m)
		require.NoError(c, err)
		assert.Empty(c, sizes, "disk-fill file still held open")
	}, 30*time.Second, 500*time.Millisecond)
}

func assertHeldFillSize(t *testing.T, m *e2e.Minikube, wantedSizeInMb int, wantedDeltaInMb int) {
	t.Helper()
	wantedSizeInBytes := wantedSizeInMb * 1024 * 1024
	wantedDeltaInBytes := wantedDeltaInMb * 1024 * 1024

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	message := ""

	for {
		select {
		case <-ctx.Done():
			assert.Fail(t, "file has not the expected size", message)
			return

		case <-time.After(200 * time.Millisecond):
			if sizes, err := heldFillSizes(m); err != nil {
				message = err.Error()
			} else if len(sizes) == 0 {
				message = "no disk-fill file held open"
			} else {
				fileSize := slices.Max(sizes)
				actualDelta := int(math.Abs(float64(fileSize - wantedSizeInBytes)))
				if actualDelta <= wantedDeltaInBytes {
					return
				} else {
					message = fmt.Sprintf("file size is %d, wanted %d, delta of %d exceeds allowed delta of %d", fileSize, wantedSizeInBytes, actualDelta, wantedDeltaInBytes)
				}
			}
		}
	}
}

func getCIDRsFor(s string, maskLen int) (cidrs []string) {
	ips, _ := net.LookupIP(s)
	for _, p := range ips {
		cidr := net.IPNet{IP: p.To4(), Mask: net.CIDRMask(maskLen, 32)}
		cidrs = append(cidrs, cidr.String())
	}
	return
}

// --- HTTPS response injection ---

const tlsInterceptSecretName = "e2e-intercept-ca"

// interceptCA is generated once per run and shared by the extension (which
// signs with it) and the target container (which is asked to trust it).
var interceptCA struct {
	certPEM []byte
	keyPEM  []byte
}

func init() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Steadybit E2E Intercept CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		panic(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		panic(err)
	}
	interceptCA.certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	interceptCA.keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

// createInterceptCASecret publishes the CA before the extension is installed,
// so the chart can mount it. Idempotent across repeated local runs.
func createInterceptCASecret(m *e2e.Minikube) error {
	client := m.GetClient()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Get-or-update rather than delete/create: ExtraArgs runs on every helm
	// upgrade the harness performs, and churning a Secret underneath a live
	// DaemonSet mount (or racing a still-propagating delete) would be a
	// self-inflicted flake.
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: tlsInterceptSecretName, Namespace: "default"},
		Data:       map[string][]byte{"ca.crt": interceptCA.certPEM, "ca.key": interceptCA.keyPEM},
	}
	_, err := client.CoreV1().Secrets("default").Create(ctx, secret, metav1.CreateOptions{})
	if errors.IsAlreadyExists(err) {
		_, err = client.CoreV1().Secrets("default").Update(ctx, secret, metav1.UpdateOptions{})
	}
	return err
}

// testNetworkDependencyFaultHTTPS covers the opt-in HTTPS path: with a CA the
// proxy terminates a matched TLS connection and answers it itself.
//
// The assertions are deliberately three-sided, because "the client got a 503"
// alone would not prove interception is working as designed:
//   - a client trusting the CA receives the synthesized status;
//   - a client that does not trust it fails, rather than silently reaching the
//     real dependency;
//   - both recover once the attack stops.
func testNetworkDependencyFaultHTTPS(t *testing.T, m *e2e.Minikube, e *e2e.Extension) {
	if m.Runtime == "cri-o" && m.Driver == "docker" {
		t.Skip("Due to https://github.com/kubernetes/minikube/issues/16371 this test is skipped for cri-o")
	}

	nginx := e2e.Nginx{Minikube: m}
	require.NoError(t, nginx.Deploy("nginx-dependency-tls"), "failed to create pod")
	defer func() { _ = nginx.Delete() }()
	target, err := nginx.Target()
	require.NoError(t, err)

	const host = "steadybit.com"

	// Hand the CA to the target so it can opt into trusting the interception,
	// the way a customer installs it into a workload's truststore.
	_, err = m.PodExec(nginx.Pod, "nginx", "sh", "-c",
		fmt.Sprintf("cat > /tmp/intercept-ca.crt <<'PEMEOF'\n%s\nPEMEOF", string(interceptCA.certPEM)))
	require.NoError(t, err, "failed to place the CA in the target")

	// curl with --cacert trusts ONLY our CA, so it is the "workload that trusts
	// the interception"; plain curl uses the system store and stands in for one
	// that does not.
	curlTrusting := func() string {
		out, _ := m.PodExec(nginx.Pod, "nginx", "curl", "--max-time", "10", "-s", "-o", "/dev/null",
			"-w", "%{http_code}", "--cacert", "/tmp/intercept-ca.crt", "https://"+host)
		return strings.TrimSpace(out)
	}
	curlSystemTrust := func() string {
		out, _ := m.PodExec(nginx.Pod, "nginx", "curl", "--max-time", "10", "-s", "-o", "/dev/null",
			"-w", "%{http_code}", "https://"+host)
		return strings.TrimSpace(out)
	}

	// Baseline: the real dependency answers, and our CA is not involved.
	e2e.Retry(t, 8, 500*time.Millisecond, func(r *e2e.R) {
		if code := curlSystemTrust(); code == "000" || code == "" {
			r.Failed = true
			_, _ = fmt.Fprintf(r.Log, "dependency unreachable before the attack (got %q)", code)
		}
	})

	config := map[string]any{
		"duration": 60000, "hostname": []string{host},
		"percentage": 100, "port": "443", "httpStatus": 503,
		"responseBody": "e2e-injected",
	}
	action, err := e.RunAction(fmt.Sprintf("%s.network_dependency_http_response", extcontainer.BaseActionID), target, config, &action_kit_api.ExecutionContext{})
	require.NoError(t, err)
	defer func() { _ = action.Cancel() }()

	// A workload trusting the CA gets the synthesized status over HTTPS — the
	// capability this whole path exists for.
	e2e.Retry(t, 15, 1*time.Second, func(r *e2e.R) {
		if code := curlTrusting(); code != "503" {
			r.Failed = true
			_, _ = fmt.Fprintf(r.Log, "expected a synthesized 503 over HTTPS, got %q", code)
		}
	})

	// A workload that does not trust the CA must fail closed. If this returned
	// 200 the connection would have reached the real dependency, meaning the
	// attack silently did nothing.
	e2e.Retry(t, 15, 1*time.Second, func(r *e2e.R) {
		if code := curlSystemTrust(); code != "000" {
			r.Failed = true
			_, _ = fmt.Fprintf(r.Log, "a client not trusting the CA should fail the handshake, got %q", code)
		}
	})

	require.NoError(t, action.Cancel())

	// Teardown restores the real dependency for both clients.
	e2e.Retry(t, 15, 1*time.Second, func(r *e2e.R) {
		if code := curlSystemTrust(); code == "000" || code == "" {
			r.Failed = true
			_, _ = fmt.Fprintf(r.Log, "dependency still unreachable after cancel (got %q)", code)
		}
	})

	// The TLS-interception teardown path is the newest here, so assert it like
	// every other network test: a leaked proxy sidecar would otherwise go
	// unnoticed and poison whichever test runs next.
	requireAllSidecarsCleanedUp(t, m, e)
}
