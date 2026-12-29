# Changelog

## Unreleased

- fix: release binaries are no longer built with coverage instrumentation; it was meant for e2e test builds only
- feat(chart): optional NetworkPolicy that only admits the Steadybit agent to the extension port (`networkPolicy.create` or `global.networkPolicy.create`, off by default)

## v1.11.6

### Dependency updates

- Go 1.26.0 → 1.27.0
- github.com/cenkalti/backoff/v5 v5.0.3 (removed)
- github.com/emicklei/go-restful/v3 v3.13.0 (removed)
- github.com/fxamacker/cbor/v2 v2.9.1 → v2.9.4
- github.com/go-openapi/jsonpointer v1.0.1 → v1.0.2
- github.com/go-openapi/jsonreference v1.0.1 → v1.0.2
- github.com/go-openapi/swag/* v0.29.2 (removed) (8 modules)
- github.com/json-iterator/go v1.1.12 (removed)
- github.com/klauspost/compress v1.20.5 → v1.21.0
- github.com/moby/moby/api v1.57.0 → v1.57.1
- github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd (removed)
- github.com/modern-go/reflect2 v1.0.3-0.20250322232337-35a7c28c31ee (removed)
- github.com/steadybit/action-kit/go/action_kit_test v1.4.17 → v1.4.19
- github.com/steadybit/extension-kit v1.13.4 → v1.13.6
- go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.72.0 → v0.73.0
- go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc v1.47.0 → v1.48.0
- go.opentelemetry.io/proto/otlp v1.11.1 → v1.12.0
- golang.org/x/sys v0.50.0 → v0.51.0
- google.golang.org/genproto/* v0.0.0-20261202194610-22e8acf14972 → v0.0.0-20261208174415-ec42e8b014cb (2 modules)
- k8s.io/api v0.37.4 → v0.38.0
- k8s.io/apimachinery v0.37.4 → v0.38.0
- k8s.io/client-go v0.37.3 → v0.38.0
- k8s.io/kube-openapi v0.0.0-20260721132016-d427ff9ee9ad → v0.0.0-20261014044854-ca3452a79603
- k8s.io/streaming v0.37.4 → v0.38.0
- sigs.k8s.io/structured-merge-diff/v6 v6.4.2 (removed)
- sigs.k8s.io/structured-merge-diff/v7 v7.0.1 (added)

## v1.11.5

### Dependency updates

- dns-inject v0.2.13 → v0.2.15
- github.com/steadybit/discovery-kit/go/discovery_kit_api v1.8.0 → v1.9.0
- golang.org/x/net v0.63.0 → v0.64.0
- golang.org/x/oauth2 v0.36.0 → v0.37.0
- google.golang.org/grpc v1.85.0 → v1.86.0
- k8s.io/api v0.37.3 → v0.37.4
- k8s.io/apimachinery v0.37.3 → v0.37.4
- k8s.io/streaming v0.37.3 → v0.37.4
- runc v1.6.0 → v1.6.1
- transparent-proxy v1.3.1 → v1.3.2

## v1.11.4

- chore(deps): bump github.com/getkin/kin-openapi to v0.154.0

## v1.11.3

_Not published: the release build failed the Snyk check on github.com/getkin/kin-openapi v0.153.0. These changes ship with v1.11.4._

- build(deps): bump k8s.io/cri-api from 0.37.3 to 0.37.4
- fix: fail the network attack when too many tc commands are generated, instead of succeeding without applying the fault
- fix: fail the stop container step when the container could not be stopped, instead of succeeding
- fix: "Corrupt outgoing packets" and its "Packet corruption" parameter said "packages"
- fix: sentence case, double quotes and wording fixes in all user-visible texts, following the [wording guide](https://github.com/steadybit/extension-kit/blob/main/docs/wording.md) (#599, #601, #602)

## v1.11.2

- fix: ignore the downloaded runc and crun so the release build sees a clean git tree

## v1.11.1

- build(deps): bump k8s.io/api from 0.37.2 to 0.37.3
- build(deps): bump k8s.io/client-go from 0.37.2 to 0.37.3
- chore(deps): update action_kit_commons to v1.16.4
- chore(deps): update discovery_kit_sdk to v1.6.0
- ci: build the image in parallel with the E2E tests, with a cacheable Dockerfile (#593)
- fix: targets no longer disappear while the extension runs its first discovery after a restart. Until that discovery has finished, the extension tells the agent that it is not ready yet instead of reporting no targets, and the agent keeps the targets it already had. Needs [agent 2.5.1](https://changelog.steadybit.com/#agent-2.5.1) or later.

## v1.11.0

- chore(deps): bump action-kit commons to v1.16.2 and SDK to v1.4.2 (#587)
- chore(deps): bump extension-kit to v1.13.1 and discovery-kit SDK to v1.5.1
- chore(deps): update action_kit_sdk to v1.4.3 and discovery_kit_sdk to v1.5.2
- chore(deps): update discovery_kit_sdk to v1.5.3
- chore: stop passing the unused token to ghcr-cleanup (#586)
- chore: test that every action parameter label and description fits the 255 characters the platform shows, and shorten the `Exclude Ports` descriptions that did not
- feat: add exclude ports parameter to network attacks (#589)
- feat: new `Exclude Ports` (`excludePort`) parameter on the network attacks sharing the hostname/IP/port filters (delay, loss, corruption, bandwidth, blackhole, TCP reset in packet-level mode) — spare traffic to/from the given ports or port ranges (e.g. `22` or `8000-8100`) on every address. Excludes always take precedence over the include restrictions.
- fix: a network attack that needs too many tc rules (e.g. about 500 or more scattered single `Exclude Ports`) now fails at Prepare with a message to use port ranges or CIDRs. Before, it started without any effect and then failed at Stop with "Failed to revert network settings".
- fix: keep parameter tooltips within the 255 characters the platform shows (#591)
- fix: refuse a network attack over the tc rule limit at Prepare (#592)

## v1.10.3

- build(deps): bump github.com/steadybit/extension-kit
- build(deps): bump k8s.io/cri-api from 0.37.2 to 0.37.3
- chore(deps): update runc to v1.6.0
- chore: ignore CVE-2026-39821 for runc until a stable release bumps golang.org/x/net (#582)
- chore: remove invalid artifacthub.io/images annotation

## v1.10.2

- build(deps): bump github.com/KimMachineGun/automemlimit
- build(deps): bump github.com/kataras/iris/v12 from 12.2.11 to 12.2.12
- build(deps): bump github.com/moby/moby/api from 1.56.1 to 1.57.0
- build(deps): bump github.com/moby/moby/client from 0.6.2 to 0.6.3

## v1.10.1

- chore: update runc to v1.5.3 and dns-inject to v0.2.13
- ci: CLA check with a GitHub App token (#572)
- ci: restart test environments without the deployer token (#576)
- ci: stop passing unused secrets to the shared workflow (#575)

## v1.10.0

- **Behaviour change:** Reset TCP Connection in L7 mode with an empty Include Ports now intercepts every port instead of defaulting to 80,443. Resets still apply only to connections to the hostnames, but every outgoing TCP connection of the target passes through the proxy. Set Include Ports to `80,443` to keep the previous scope.
- **Behaviour change:** with an interception CA configured, Slow Outgoing HTTP(s) Dependency now decrypts HTTPS to delay each request instead of the whole connection. Every matched HTTPS connection is decrypted, delayed or not: a workload that doesn't trust the CA fails all its requests to the dependency, a dependency whose certificate the proxy can't verify (only public CAs, unless SSL_CERT_DIR / SSL_CERT_FILE is set) gets a 502, and a dependency requiring mutual TLS can't be reached
- **Behaviour change:** with an interception CA configured, Reset TCP/HTTP(s) Connection in L7 mode now decrypts HTTPS to reset each request instead of once per connection, so Percentage applies per request on keep-alive connections too. Every matched HTTPS connection is decrypted, reset or not: a workload that doesn't trust the CA fails all its requests to the dependency, unreset requests to a dependency whose certificate the proxy can't verify get a 502, and a dependency requiring mutual TLS can't be reached. The attack now shows the CA hint and Skip Dependency Certificate Verification, like the other dependency fault attacks
- feat: network attacks show their traffic filters in a "Traffic Filter" group, Fill Disk its method settings in a "Fill Behavior" group and Intercept Outgoing HTTP Request its optional response fields in a "Response Details" group, on platforms that support parameter groups
- feat: dependency fault attacks show Fail on Host Network instead of hiding it in Additional Settings, like the other network attacks
- feat: dependency fault attacks intercept every port when Dependency Ports is empty; only HTTP(S) connections to the dependency hostnames are faulted, all other traffic is forwarded untouched
- feat: dependency fault attacks report the intercepted ports in the execution log and the statistics widget
- feat: Dependency Ports has no default anymore, so new dependency fault attacks intercept every port. Existing experiments keep the ports they were saved with.
- feat: dependency fault attacks relabel Percentage as Fault Probability and the CIDR filters as IPs/CIDRs, show Skip Dependency Certificate Verification inline next to the other toggles instead of in Traffic Filter, and align their tooltips
- feat: the Helm chart accepts `extraVolumes` / `extraVolumeMounts`, so operators can mount a CA and point `SSL_CERT_DIR` at it for the transparent-proxy to verify dependencies
- feat: add 'Attack Localhost Traffic' to the proxy-based dependency attacks
- fix: Percentage in the dependency fault attacks applies per request wherever the proxy reads the requests: on cleartext HTTP, also on keep-alive connections, and, with an interception CA configured, on HTTPS for Intercept Outgoing HTTP Request and Slow Outgoing HTTP(s) Dependency; per connection otherwise. The Dependency Fault Statistics widget then shows the requests to the dependency and the share faulted. With the CA, every matched HTTPS connection is decrypted, so a workload that doesn't trust it fails all its requests to the dependency, and dependencies requiring mutual TLS can't be reached
- fix: with HTTPS decrypted, an experiment can turn on Skip Dependency Certificate Verification for a dependency whose certificate the proxy can't verify; it is unsafe, and the setting and the execution log say so. Otherwise the execution log warns when only public CAs verify the dependencies, when a custom CA path in SSL_CERT_DIR / SSL_CERT_FILE is missing or holds no certificate, and when forwarding to a dependency fails
- fix: with an interception CA configured, the dependency fault attacks' hint says that every matched HTTPS connection is decrypted whatever the Percentage, that workloads not trusting the CA fail, that unfaulted requests get a 502 if the dependency's certificate can't be verified, and that mutual TLS isn't supported
- fix: free the fill disk space when the extension is terminated
- fix: report attacks lost by an extension restart as errored
- refa: rename the fill memory Megabytes unit label to MiB
- chore(deps): bump transparent-proxy to v1.3.0-beta.1 and action_kit_commons to v1.15.0
- chore(deps): bump transparent-proxy to v1.3.0
- chore(deps): bump transparent-proxy to v1.3.1
- chore(deps): update dns-inject to v0.2.12, crun to 1.30.1, golang.org/x/net to v0.62.0

## v1.9.2

- chore(deps): update runc to v1.5.2

## v1.9.1

- chore(deps): bump dns-inject to v0.2.11 and transparent-proxy to v1.1.2 (CVE-2026-111943)

## v1.9.0

- build(deps): bump github.com/moby/moby/client from 0.6.1 to 0.6.2
- chore(deps): bump action_kit_commons to v1.14.0 (#533)
- feat: block localhost traffic option for Block Traffic attack (#535)
- fix: always revert network attacks through netfault (#536)

## v1.8.3

- build(deps): bump github.com/containerd/containerd from 1.7.35 to 1.7.36
- build(deps): bump github.com/moby/moby/api from 1.56.0 to 1.56.1
- build(deps): bump github.com/moby/moby/client from 0.6.0 to 0.6.1
- build(deps): bump github.com/steadybit/action-kit/go/action_kit_test
- build(deps): bump google.golang.org/grpc from 1.83.2 to 1.84.0
- build(deps): bump k8s.io/client-go from 0.37.0 to 0.37.1
- build(deps): bump k8s.io/cri-api from 0.37.0 to 0.37.1
- chore(deps): bump dns-inject to v0.2.10 and transparent-proxy to v1.1.1
- chore(deps): bump golang.org/x/net to v0.61.0
- chore: add go stdlib CVEs to trivyignore for runc
- chore: ignore unfixed debian libexpat1 CVE-2026-77214
- fix: pause attack completes early with a warning summary when the container is no longer paused
- fix: pause attack detects when the container is no longer paused
- fix: pause attack detects when the container is no longer paused instead of failing the rollback. The attack then completes early with a warning summary.

## v1.8.2

- chore(deps): bump extensionlib to ^1.5.5
- feat: initialize OpenTelemetry tracing (#517)
- fix(linuxpkg): require iptables/iproute by name, not by sbin path (#520)
- fix: stop action reported messages as null while still stopping (#518)

## v1.8.1

- build(deps): bump golang.org/x/sync from 0.22.0 to 0.23.0
- chore: add CVE-2026-74860 to the ignores
- fix: refuse to start when a required parameter is set but empty

## v1.8.0

- feat: new `Fault Dependency Traffic` action (transparent-proxy) — transparently proxy a
  target container's outgoing traffic to a dependency and inject a fault (latency,
  connection reset, or an HTTP error status), selected by hostname/SNI or HTTP Host header.
- feat: `Intercept Outgoing HTTP Request` can now synthesize responses for **HTTPS**
  dependencies, not only cleartext HTTP, when an interception CA is configured via
  `tlsIntercept.existingSecret`. Off by default; HTTPS is left untouched without it. The
  statistics widget surfaces `tls_intercept_rejected` so an untrusted CA is visible rather
  than a silent no-op.
- fix: verify the interception CA is a usable certificate/key pair before handing it to the
  proxy, so a corrupt or mismatched pair fails `Prepare` with a named error instead of a
  bare "transparent-proxy failed".
- chore: refresh the trivy ignore list (systemd, attr, util-linux, zlib; drop fixed CVEs)
- Update dependencies

## v1.7.8

- build(deps): bump github.com/steadybit/action-kit/go/action_kit_test
- build(deps): bump github.com/steadybit/discovery-kit/go/discovery_kit_test
- build(deps): bump github.com/stretchr/testify from 1.12.0 to 1.12.1
- build(deps): bump golang from 1.26-trixie to 1.27-trixie
- build(deps): bump k8s.io/client-go from 0.36.3 to 0.36.4
- chore: bump runc to v1.5.1 and crun to 1.29.1 (#493)
- fix(linuxpkg): add missing iptables/fallocate rpm deps, drop unused ps (#494)
- fix: extract dns-inject straight to its arch-suffixed path (#495)

## v1.7.7

- build(deps): bump github.com/stretchr/testify from 1.11.1 to 1.12.0
- chore(deps): bump dns-inject to v0.2.6
- chore(deps): bump steadybit kits and drop Go patch pin (#490)
- chore(deps): pin action_kit_commons to the released v1.11.0
- chore: drop the cgexec dependency from fill memory

## v1.7.7

- chore: the fill memory attack no longer needs `cgexec`. memfill (>= v1.5.0) now joins the target's memory cgroup and PID namespace itself, so `cgroup-tools` / `libcgroup-tools` is dropped from the package dependencies and the container image. That package has no Enterprise Linux 9 build and never supported cgroup v2, so this also unblocks installing on RHEL 9 / Rocky 9 / Alma 9.

## v1.7.6

- chore(deps): update dns-inject to 0.2.5
- chore: bump action_kit_commons to v1.10.5

## v1.7.6

- fix: show repeated tc batch errors only once in the action error details (action_kit_commons v1.10.5)

## v1.7.5

- build(deps): bump github.com/moby/moby/client from 0.5.0 to 0.5.1
- build(deps): bump google.golang.org/grpc from 1.82.1 to 1.83.0
- build(deps): bump k8s.io/client-go from 0.36.2 to 0.36.3
- chore(deps): update dns-inject
- feat: support filtering targets out of discovery
- fix: use gcp.zone instead of google.zone as availability zone fallback attribute (#489)

## v1.7.4

- chore(deps): update dependencies

## v1.7.3

- fix: network attacks now also affect protocols without ports (e.g. ICMP) when no port is specified. Previously an unset port implied the port range 1-65534, so only port-bearing protocols (TCP/UDP/SCTP) were blocked and ICMP traffic slipped through the blackhole attack.

## v1.7.2

- build(deps): bump github.com/containerd/containerd from 1.7.33 to 1.7.34
- chore: run e2e tests on free ubuntu-latest runner (#479)
- ci: skip build on .trivyignore.yml-only changes [skip ci]

## v1.7.1

- build(deps): bump golang.org/x/sync from 0.21.0 to 0.22.0
- chore: update dns-inject to v0.2.3 (#475)
- refactor: register extension index via exthttp.RegisterRevisionedHandler (#474)

## v1.7.0

- feat: new `Exclude Hostnames` (`excludeHostname`) and `Exclude IPs/CIDRs` (`excludeIp`) parameters on all network attacks sharing the hostname/IP/port filters (delay, loss, corruption, bandwidth, blackhole, TCP reset) — affect all traffic except the given hosts or IPs/CIDRs. Excludes always take precedence over the include restrictions. The existing filter parameters are relabeled to `Include Hostnames`, `Include IPs/CIDRs` and `Include Ports` to make the distinction explicit.
- fix: dedupe network attacks across containers that share a pod's network namespace. In Kubernetes every container in a pod shares the pod's netns, so an experiment targeting multiple containers in the same pod fired multiple `tc` applies against the same netns — the second apply then collided at the kernel level (e.g. `htb.change` rejected because the first apply had installed active classes at handle `1:`). The first Start on a netns now applies the attack ("primary"), later Starts on the same netns no-op ("shadow"), and Stop mirrors the same split.
- fix: strip the per-target `TargetExecutionId` nonce from the serialized opts before the multi-container dedup comparison. Steadybit fires one action per container target, so sibling containers of the same pod running the same experiment had different `state.NetworkOpts` bytes — the previous byte-identical comparison never matched siblings and every one of them fell through to `Passthrough`, reproducing the `Change operation not supported` collision the dedup was supposed to prevent. `ExperimentExecutionId` is deliberately kept in the comparison so two unrelated experiments running the same attack on the same pod stay independent (otherwise one experiment's Stop would tear down the other's still-active tc state).
- Update Go to 1.26.5
- Update dependencies

## v1.6.10

- feat: opt-in qdisc snapshot/restore for network attacks. Set `STEADYBIT_EXTENSION_NETWORK_STRICT_ROOT_QDISC=false` (e.g. via `extraEnv`) to make Apply capture the root qdisc tree (qdiscs + filters) of every target interface and Revert replay it after the attack's `tc del`. Preserves cloud-tuned root qdiscs (e.g. GKE's `mq + fq` with `buckets=32768 horizon=2s`) that would otherwise revert to kernel defaults after `tc qdisc del root` and leave the host network degraded until reboot. Off by default; Linux only.
- The pre-attack qdisc snapshot lives in the action's per-execution state instead of an in-memory map in the extension process. An extension pod restart between Start and Stop no longer loses the snapshot, so Stop still restores the cloud-tuned root tree.
- Update dependencies

## v1.6.9

- build(deps): bump actions/checkout from 6 to 7
- chore(deps): runc 1.4.3 and dns-inject to v0.2.2
- chore(deps): update dependencies
- feat: lower oom_score_adj on startup via extension-kit (#456)
- fix: switch back to use strict root qdisc checks

## v1.6.8

- Network attacks (delay, loss, corruption, bandwidth) on `hostNetwork: true` pods or on containers whose `eth0` already has a kernel-default root qdisc no longer fail with `NLM_F_REPLACE needed to override`. The root qdisc is now installed via `tc qdisc replace`; on revert the kernel restores its default (`mq`, `noqueue`, `fq_codel`, `pfifo_fast`, `fq`).
- If the target interface carries a user- or CNI-installed root qdisc (e.g. `htb`, `cake`) that cannot be restored afterwards, the attack now fails fast in the prepare step with a clear error instead of silently replacing it.
- Optional fallback: set `STEADYBIT_EXTENSION_NETWORK_STRICT_ROOT_QDISC=true` (e.g. via `extraEnv`) to make network attacks refuse any interface whose root qdisc is not `noqueue` — including the kernel default `mq` — instead of replacing it. Off by default.
- New `privileged` chart value (default `false`): runs the extension in privileged mode and switches the managed `SecurityContextConstraint` to allow it. Needed on hardened nodes (e.g. CIS/STIG) where the container root filesystem is mounted `nosuid`, which voids the binary's file capabilities and breaks fault injection (`nsenter: operation not permitted`).
- Stress CPU with "All cores" on uncapped containers now uses every online CPU on hosts with more than 32 cores (previously capped at 32 due to a `Cpus_allowed` mask parsing bug).

## v1.6.7

- build(deps): bump golang.org/x/sync from 0.20.0 to 0.21.0
- chore: update dns-inject v0.2.1
- chore: update to go 1.26.4
- feat: add weekly auto patch-release workflow

## v1.6.6

- DNS Error Injection: new `hostname` parameter to restrict injection to DNS queries with matching query names (exact, case-insensitive, IDN-aware); also exposes the new `hostname_filtered` metric in the live statistics widget
- DNS Error Injection: clarify labels and descriptions for the `port` and `cidr` parameters — they apply to the DNS server, not to the queried domain
- Bump bundled `dns-inject` to v0.2.0
- Update dependencies

## v1.6.5

- Update dependencies

## v1.6.4

- Support discovery group attribute via `STEADYBIT_EXTENSION_DISCOVERY_GROUP` env var (or `discovery.group` Helm value) — when set, the extension adds `steadybit.group=<value>` to every discovered target
- Update dependencies

## v1.6.3

- Bump bundled `nsmount` to v1.1.1 — lowers the GLIBC requirement from 2.30 to 2.28, restoring `.deb`/`.rpm` installation on RHEL 8 / Debian 10
- Bump bundled `memfill` to v1.3.1

## v1.6.2

- Fix Linux package: `STEADYBIT_EXTENSION_DNS_INJECT_PATH` was unset, causing DNS error injection attacks to fail on `.deb`/`.rpm` installations
- Update dependencies

## v1.6.1

- Bump Go to 1.26.3
- Update dependencies

## v1.6.0

- Bump Go to 1.26.2
- add tcp reset attack
- add dns error inject attack

## v1.5.12

- Support if-none-match for the extension list endpoint
- feat(chart): split image.name into image.registry + image.name
- Support global.priorityClassName
- Update dependencies

## v1.5.11

- Fill Disk: validate permissions of target directory

## v1.5.10

- Handle OOMs in fill disk attack
- Show summary message when container is stopped during stress and fill actions
- Await fill disk attack duration before removing the created file
- Don't fail resource attacks if target container is gone
- Fix flaky schedule utils test
- Update dependencies

## v1.5.9

- Update dependencies

## v1.5.8

- Update dependencies

## v1.5.7

- Update dependencies (runc and crun)

## v1.5.6

- Update dependencies

## v1.5.5

## v1.5.4

- feat: Network Delay - add option "TCP Data Packets Only" (PSH heuristic). Uses iptables marks + tc fwmark to delay only TCP data packets; UDP is not delayed. Honors ports/hosts/CIDRs via iptables filtering.
- chore: debug logging prints prepared iptables-restore scripts and tc/ip batch commands (for add and delete)

## v1.5.3

- Correctly reference named network namespace in ip netns exec calls
- Update dependencies

## v1.5.2

 - Update dependencies

## v1.5.1

 - Add STEADYBIT_EXTENSTION_DIG_TIMEOUT
 - Treat dns answers case insensitive

## v1.5.0

 - Run steadybit sidecar containers using crun
 - Support crun on openshift >= 4.18
 - Use stressng --iomix (instead of --io) to stress io

## v1.4.12

- If stress/diskfill/memfill exits unexpetedly report this as error and not as failure

## v1.4.11

- Improve perfomance when starting resource/network attacks

## v1.4.10

- safe defaults for stress-attacks
- action name inconsistencies
- update depdendencies

## v1.4.8

- add more prefill-queries
- remove dependency to lsns
- update depdendencies
- require iproute-tc and libcap instead of /usr/sbin/tc and /usr/sbin/capsh

## v1.4.7

- Update dependencies
- fix: fill disk fails when file permissions disallow write
- fix: stress io fails when file permissions disallow write

## v1.4.6

- Correctly handle missing network namespaces during stop action
- Update dependencies

## v1.4.5

- Stress cpu attack uses all configured CPUs not all CPUs available for the target container

## v1.4.4

- Update dependencies (CVE-2024-11187 & CVE-2024-12705)

## v1.4.3

- Rename some network actions to explicitly contain the term "outgoing"
- Use runc binary from the opencontainers/runc project

## v1.4.2

- Improve container id to be unique by adding the execution id

## v1.4.1

- Respect the container memory limit for stress-ng based actions
- Add option to disallow containers in certain namespaces
- Update dependencies

## v1.4.0

- Remove host network usage
- Drop all unneeded capabilities
- Make CAP_SYS_RESOURCE optional

## v1.3.30

- Use uid instead of name for user statement in Dockerfile

## v1.3.29

- Update dependencies

## v1.3.28

- fix: Network attack cannot be executed, after a previous attack skipped cleanup for missing container
- chore: update dependencies

## v1.3.27

- chore: use new signal handle mechanism from extension-kit
- chore: update dependencies

## v1.3.26

- chore: update dependencies
- fix: network actions if runc debug is enabled

## v1.3.25

- chore: update dependencies

## v1.3.24

- fix: only create network excludes which are necessary for the given includes
- fix: aggregate excludes to ip ranges if there are too many
- fix: fail early when too many tc rules are generated for a network attack

## v1.3.23

- chore: update action_kit_sdk dependency

## v1.3.22

- feat: change default value for "jitter" in "Network Delay" attack to false
- feat: add memfill attack

## v1.3.21

- fixed ip rule v6 support check
- chore: update dependencies

## v1.3.20

- chore: update dependencies

## v1.3.19

- fix: Don't use the priomap defaults for network attacks, this might lead to unexpected behavior when TOS is set in packets

## v1.3.18

- fix: Race condition in network attacks reporting attack for namespace still active, when it isn't

## v1.3.17

- feat: remove the restriction on cgroup2 mounts using nsdelegate

## v1.3.16

- fixed fallback attributes of AWS availability zones to not include Azure region

## v1.3.15

- fail actions early when cgroup2 nsdelegation is causing problems
- support cidrs filters for the network attacks

## v1.3.14

- Update dependencies (go 1.22)
- Added noop mode for diskfill attack to avoid errors when the disk is already full enough

## v1.3.13

- Update dependencies

## v1.3.12

- Update dependencies

## v1.3.11

- Update dependencies
- feat: add `host.domainname` attribute containing the host FQDN

## v1.3.10

- Update dependencies

## v1.3.9

- Update dependencies
- Pause container: action will stop if container is restarted

## v1.3.8

- Update dependencies
- Automatically set the `GOMEMLIMIT` (90% of cgroup limit) and `GOMAXPROCS`
- Disallow running mutliple tc configs on the same container

## v1.3.7


- by default ignore labels for buildpack build and lifecycle metadata
- update depencendies

## v1.3.6

- update depencendies

## v1.3.5

- update depencendies

## v1.3.4

- update depencendies

## v1.3.3

- update depencendies

## v1.3.2

- update depencendies

## v1.3.1

- Fix: don't use ipv6 when kernel module was disabled

## v1.3.0

- Stress CPU attack: cpu load percentage is based on the container limit

## v1.2.0

- Add disk fill attack
- Add timeout and recovery for container discovery
- Rework stress-io "Disk Usage" parameter to "MBytes written"

## v1.1.30

- Update dependencies

## v1.1.29

- don't follow symlinks when checking for namespace existence

## v1.1.28

- reduce discovery interval and decouple listing containers from http request

## v1.1.27

- fix: possible failed rollback of attacks for restarted containers

## v1.1.26

- fix: possible failed rollback of attacks for restarted containers

## v1.1.25

- performance improvements

## v1.1.24

- update dependencies
- added tracing for stress and network attacks
## v1.1.24

- update dependencies
- added tracing for stress and network attacks

## v1.1.23

- add pprof-endpoints

## v1.1.22

- added `DiscoveryAttributeExcludes`

## v1.1.21

- fix invalid character 'i' in literal in runc State func. Do not combine stdout and stderr for json parsing

## v1.1.20

- fix concurrent map writes in action stop

## v1.1.19

- Use overlayfs for the sidecar containers reducing cpu consumptions drastically by avoiding to extract the sidecar container over and over again

## v1.1.18

- Add canonical host.hostname attributes

## v1.1.17

- Fix regression: use separate UTS namespace when setting hostname on sidecars

## v1.1.16

- Prevent ip/tc commands being executed for the same net ns concurrently

## v1.1.15

- Add more trace logs for debugging purposes

## v1.1.14

- Only generate exclude ip/tc rules for network interfaces that are up

## v1.1.13

- avoid duplicate tc/ip rules

## v1.1.12

- update dependencies

## v1.1.10

- fix: reverting network attacks was mistakenly skipped after pid rollover happened

## v1.1.9

- ignore container with label `steadybit.com.discovery-disabled"="true"` during discovery

## v1.1.8

- update dependencies
- ignore marked containers during discovery
- migration to new unified steadybit actionIds and targetTypes

## v1.1.7

- Add mode for stress io attack to choose between read/write and/or flush stress

## v1.1.6

- update dependencies

## v1.1.5

- Don't spam the log with missing container warnings on containerd

## v1.1.4

- Exclude not-running containerd container from discovery

## v1.1.3

- Exclude pause containers from Kubernetes and ECS in discovery
- Fix error for runc inspecting containers using the systemd cgroup manager

## v1.1.2

- fix rpm dependencies

## v1.1.1

- add support for unix domain sockets
- build linux packages

## v1.1.0

 - prefix container labels with `container.`

## v1.0.3

 - Bugfix: Blackhole and DNS container isn't reverted properly when container failed (and not the pod)

## v1.0.2

 - New: new container.image attributes for registry, repository, and tag
 - Improvement: Logging improved when container couldn't stop because it wasn't found
 - Improvement: Error message for failures when starting stress-ng attacks
 - Bugfix: Fixed unique container ids for sidecar containers in same pod
 - Bugfix: Removing trailing / in container.name
 - Bugfix: Datatype for stop-container's `graceful` parameter
 - Bugfix: Blackhole container isn't reverted properly when container failed (and not the pod)

## v1.0.1

 - Bugfixes
 - Conflicting ports when using with extension-host

## v1.0.0

 - Initial release
