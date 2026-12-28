<img src="./logo.svg" height="130" align="right" alt="Container logo">

# Steadybit extension-container

This [Steadybit](https://www.steadybit.com/) extension provides a container discovery and the various actions for container targets.

Learn about the capabilities of this extension in
our [Reliability Hub](https://hub.steadybit.com/extension/com.steadybit.extension_container).

## Configuration

| Environment Variable                                | Helm value                                                   | Meaning                                                                                                                    | Required | Default |
|-----------------------------------------------------|--------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------|----------|---------|
| `STEADYBIT_EXTENSION_CONTAINER_RUNTIME`             | `container.engine`                                           | The container runtime to user either `docker`, `containerd` or `cri-o`. Will be automatically configured if not specified. | yes      | (auto)  |
| `STEADYBIT_EXTENSION_CONTAINER_SOCKET`              | `containerEngines.(docker/containerd/cri-o).socket`          | The socket used to connect to the container runtime. Will be automatically configured if not specified.                    | yes      | (auto)  |
| `STEADYBIT_EXTENSION_OCIRUNTIME_PATH`               | `containerEngines.(docker/containerd/cri-o).ociruntime.path` | The OCI runtime to use (`runc` or `crun`).                                                                                 | yes      | (auto)  |
| `STEADYBIT_EXTENSION_OCIRUNTIME_ROOT`               | `containerEngines.(docker/containerd/cri-o).ociruntime.root` | The OCI runtime root to use.                                                                                               | yes      | (auto)  |
| `STEADYBIT_EXTENSION_OCIRUNTIME_DEBUG`              |                                                              | Activate debug mode for OCI runtime.                                                                                       | yes      | k8s.io  |
| `STEADYBIT_EXTENSION_OCIRUNTIME_ROOTLESS`           |                                                              | Set value for OCI runtime --rootless parameter                                                                             | yes      | k8s.io  |
| `STEADYBIT_EXTENSION_OCIRUNTIME_SYSTEMD_CGROUP`     |                                                              | Set value for OCI runtime --systemd-cgroup parameter                                                                       | yes      | k8s.io  |
| `STEADYBIT_EXTENSION_CONTAINERD_NAMESPACE`          |                                                              | The containerd namespace to use.                                                                                           | yes      | k8s.io  |
| `STEADYBIT_EXTENSION_DISCOVERY_CALL_INTERVAL`       |                                                              | Interval for container discovery                                                                                           | false    | `30s`   |
| `STEADYBIT_EXTENSION_DISABLE_DISCOVERY_EXCLUDES`    | `discovery.disableExcludes`                                  | Ignore discovery excludes specified by `steadybit.com/discovery-disabled`                                                  | false    | `false` |
| `STEADYBIT_EXTENSION_DISCOVERY_ATTRIBUTES_EXCLUDES` | `discovery.attributes.excludes`                              | List of Target Attributes which will be excluded during discovery. Checked by key equality and supporting trailing "*"     | false    |         |
| `STEADYBIT_EXTENSION_HOSTNAME`                      |                                                              | Optional hostname for the targets to be reported. If not given will be read from the UTS namespace of the init process     | false    |         |
| `STEADYBIT_EXTENSION_NETWORK_STRICT_ROOT_QDISC`     |                                                              | When `true`, network attacks refuse interfaces whose root qdisc isn't `noqueue` (e.g. the kernel default `mq` on `hostNetwork` pods of multi-queue cloud nodes). When `false`, the attack replaces kernel-default root qdiscs (`mq`, `pfifo_fast`, `fq_codel`, `fq`) and restores the snapshotted qdisc tree on revert. User- or CNI-installed root qdiscs (e.g. `htb`, `cake`) are always refused. Set via `extraEnv`. | false    | `true`  |
| `STEADYBIT_EXTENSION_TLS_INTERCEPT_CA_CERT`         | `tlsIntercept.existingSecret`                                | PEM CA certificate enabling "Intercept outgoing HTTP request" to synthesize responses for **HTTPS** dependencies, "Slow outgoing HTTP(s) dependency" to delay each HTTPS request, and the L7 mode of "Reset TCP/HTTP(s) connection" to reset each HTTPS request. Test environments only — see below. | no      |         |
| `STEADYBIT_EXTENSION_TLS_INTERCEPT_CA_KEY`          | `tlsIntercept.existingSecret`                                | PEM private key matching the CA certificate.                                                                              | no      |         |

Beyond the settings above, this extension supports the configuration common to all Steadybit
extensions:

- [extension-kit](https://github.com/steadybit/extension-kit#environment-variables) — HTTP and
  health ports, TLS and mutual TLS, unix domain socket, logging, and pprof.
- [Target Filtering](https://github.com/steadybit/discovery-kit/blob/main/docs/target-filtering.md) —
  stop the extension reporting targets you do not want.
- [Group Matching](https://github.com/steadybit/discovery-kit/blob/main/docs/target-enrichment.md#group-matching) —
  tag discovered targets with a group, so enrichment rules only match within it.

When installed as linux package this configuration is in`/etc/steadybit/extension-container`.

## Needed capabilities

The capabilities needed by this extension are: (which are provided by the helm chart)

- `SYS_ADMIN`
- `SYS_CHROOT`
- `SYS_PTRACE`
- `NET_RAW`
- `NET_ADMIN`
- `NET_BIND_SERVICE`
- `BPF`
- `DAC_OVERRIDE`
- `SETUID`
- `SETGID`
- `KILL`
- `AUDIT_WRITE`
- `SETPCAP`
- `MKNOD`

Optional:

- `SYS_RESOURCE`

## Installation

### Kubernetes

Detailed information about agent and extension installation in kubernetes can also be found in
our [documentation](https://docs.steadybit.com/install-and-configure/install-agent/install-on-kubernetes).

#### Recommended (via agent Helm chart)

All extensions provide a helm chart that is also integrated in the
[helm-chart](https://github.com/steadybit/helm-charts/tree/main/charts/steadybit-agent) of the agent.

The extension is installed by default when you install the agent.

You can provide additional values to configure this extension.

```
--set extension-container.container.runtime=containerd \
```

Additional configuration options can be found in
the [helm-chart](https://github.com/steadybit/extension-container/blob/main/charts/steadybit-extension-container/values.yaml)
of the
extension.

#### Alternative (via own Helm chart)

If you need more control, you can install the extension via its
dedicated [helm-chart](https://github.com/steadybit/extension-container/blob/main/charts/steadybit-extension-container).

```bash
helm repo add steadybit-extension-container https://steadybit.github.io/extension-container
helm repo update
helm upgrade steadybit-extension-container \
    --install \
    --wait \
    --timeout 5m0s \
    --create-namespace \
    --namespace steadybit-agent \
    --set container.runtime=docker \
    steadybit-extension-container/steadybit-extension-container
```

#### Restricting access to the extension

The extension executes every request it receives on its port. To only admit the Steadybit agent, enable the
NetworkPolicy of the Helm chart with `--set networkPolicy.create=true` (requires a network plugin that enforces
network policies), or configure mutual TLS. See
[Extension Network Policy](https://github.com/steadybit/helm-charts/blob/main/docs/extension/network-policy.md).

### Linux package

Use
our [agent-linux.sh script](https://docs.steadybit.com/install-and-configure/install-agent/install-on-linux-hosts)
to install the extension on your Linux machine. The script will download the latest version of the extension and install
it using the package manager.

After installing, configure the extension by editing `/etc/steadybit/extension-container` and then restart the service.

## Extension registration

Make sure that the extension is registered with the agent. In most cases this is done automatically. See
the [documentation](https://docs.steadybit.com/install-and-configure/install-agent/extension-registration) for more
information about extension registration and how to verify.

## Security

We try to limit the access needed for the extension to the absolute minimum. So the extension itself can run as a
non-root user on a read-only root file-system and will, by default, if deployed using the provided helm chart.

In order to execute certain actions the extension needs extended capabilities, see details below.

### Discovery / state attacks

For discovery and executing state attacks, such as stop or pause container, the extension needs access to the container
runtime socket.

### Resource attacks

The resource attacks are starting processes in the target containers cgroup/namespaces using [runc (APL2.0)](https://github.com/opencontainers/runc) for this
the following capabilities are needed: `CAP_SYS_CHROOT`, `CAP_SYS_ADMIN`, `CAP_SYS_PTRACE`, `CAP_NET_BIND_SERVICE`, `CAP_DAC_OVERRIDE`, `CAP_SETUID`,
`CAP_SETGID`, `CAP_AUDIT_WRITE`, `CAP_KILL`.
These processes are executed with the root user, but are short-lived and terminated after the attack is finished.

The resource attacks optionally need `CAP_SYS_RESOURCE`. We'd recommend it to be used, otherwise the resource attacks are more likely to be oom-killed by the
kernel and fail to carry out the attack.

Under the hood [stress-ng (GPL2.0)](https://github.com/ColinIanKing/stress-ng) is used to perform the stress attacks.
For the fill disk `dd` or `fallocate`  and [nsmount (MIT)](https://github.com/steadybit/nsmount) is used.
For the fill memory [memfill (MIT)](https://github.com/steadybit/memfill) is used.

All needed binaries are included in the extension container image.

### Network attacks

The network attacks are starting processes in the target containers network namespaces using [runc (APL2.0)](https://github.com/opencontainers/runc) for this
the following capabilities are needed: `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_BPF`, `CAP_SYS_CHROOT`, `CAP_SYS_ADMIN`, `CAP_SYS_PTRACE`, `CAP_NET_BIND_SERVICE`, `CAP_DAC_OVERRIDE`,
`CAP_SETUID`, `CAP_SETGID`, `CAP_AUDIT_WRITE`, `CAP_KILL`.
These processes are executed with the root user, but are short-lived and terminated after the attack is finished.

Under the hood start `ip` or `tc` is used to reconfigure the network stack and `dig` is used in case the hostnames need to be resolved.

All needed binaries are included in the extension container image.

### Mark resources as "do not discover"

to exclude container from discovery you can add the label `LABEL "steadybit.com.discovery-disabled"="true"` to the
container Dockerfile.

## Troubleshooting

Using cgroups v2 on the host and `nsdelegate` to mount the cgroup filesystem will prevent
the action from running processes in other cgroups (e.g. stress cpu/memory, disk fill).
In this case you need to remount the cgroup filesystem without the `nsdelegate` option.

```sh
sudo mount -o remount,rw,nosuid,nodev,noexec,relatime -t cgroup2 none /sys/fs/cgroup
```

## OpenShift >= 4.18 (using crun)

For OpenShift >= 4.18 the extension needs to be configured to use `crun` as the OCI runtime.
By setting the helm value `containerEngines.cri-o.ociRuntime.path=crun` or for non-Kubernetes the environment variable
`STEADYBIT_EXTENSION_OCIRUNTIME_PATH=crun`

## Hardened nodes (`nosuid` root filesystem)

The extension runs non-root and relies on file capabilities on its binary. On hardened nodes
(e.g. CIS/STIG) the container root filesystem is mounted `nosuid`, which makes the kernel ignore
those file capabilities — the extension then starts without effective capabilities and attacks fail
with `fork/exec /usr/bin/nsenter: operation not permitted`.

If the node configuration cannot be changed to drop `nosuid`, set `privileged=true` to run the
extension in privileged mode (this also flips the managed `SecurityContextConstraint` to allow it):

```sh
--set privileged=true
```

## Version and revision

The version and revision of the extension:

- are printed during the startup of the extension
- are added as a Docker label to the image
- are available via the `version.txt`/`revision.txt` files in the root of the image


## HTTPS response injection (opt-in)

`Intercept HTTP Request` normally synthesizes a response for **cleartext HTTP**
only. Supplying a certificate authority lets it do the same for an **HTTPS**
dependency: the proxy terminates the matched TLS connection with a certificate
it mints for that hostname and handles it request by request, over HTTP/1.1 or
HTTP/2. **Percentage** applies to each request, as on cleartext HTTP: a selected
request is answered by the proxy, the others are forwarded to the real
dependency over the proxy's own TLS connection, once the proxy has verified
the dependency's certificate (see *Dependencies with a private CA* below). If
it cannot, the request gets a `502` from the proxy itself: the TLS handshake to
the dependency is aborted, so the dependency never sees the request, and it is
not counted as a fault.

The same CA lets `Slow outgoing HTTP(s) dependency` delay **each** HTTPS
request, with **Percentage** per request. Without it, HTTPS connections are not
decrypted, so the delay is decided once per connection and applies only before
its first request.

It also lets the L7 mode of `Reset TCP/HTTP(s) connection` reset **each** HTTPS
request, with **Percentage** per request: on HTTP/2 the request's stream is
reset and the connection stays open, on HTTP/1.1 the connection is closed.
Most HTTP/1.1 clients silently resend a request whose reused connection closed
without a reply, so the workload may see fewer failures than the
**Percentage**; the statistics count every reset. Without the CA, the reset is
decided once per HTTPS connection, so a keep-alive client is reset only until
one connection is spared, which then carries every later request.

```bash
kubectl -n <ns> create secret generic intercept-ca \
  --from-file=ca.crt=ca.crt --from-file=ca.key=ca.key

helm upgrade ... --set tlsIntercept.existingSecret=intercept-ca
```

**The CA is yours.** You generate it, choose how long it lives, and install it in
the truststores of the workloads you want to fault. For every attack using it, every
matched HTTPS connection is decrypted, whatever the **Percentage**, so a
workload that does not trust the CA, or pins certificates, fails **all** its
requests to the dependency, not only the selected share. That is reported in the attack's
statistics rather than silently doing nothing.

**Mutual TLS cannot be intercepted.** The proxy forwards without the workload's
client certificate, so a dependency that requires one rejects the forwarded
requests, and the workload gets a `502` for them. Do not target such
dependencies with HTTPS interception.

**Dependencies with a private CA.** A forwarded request reaches the dependency
only if the proxy can verify its certificate. Public CAs are built in. For a
dependency whose certificate comes from your own CA, trust that CA the same way
as in every Steadybit extension: mount it and point `SSL_CERT_DIR` at it.
Without it, or with a CA that did not sign the dependency's certificate, the
requests that are not selected get a `502` instead of reaching the dependency.

```shell
kubectl create configmap -n steadybit-agent company-ca --from-file=./company-ca.crt
```

```yaml
extraVolumeMounts:
  - name: extra-certs
    mountPath: /etc/ssl/extra-certs
    readOnly: true
extraVolumes:
  - name: extra-certs
    configMap:
      name: company-ca
extraEnv:
  - name: SSL_CERT_DIR
    value: /etc/ssl/extra-certs:/etc/ssl/certs
```

For test environments, an experiment can forward without verifying the
dependency at all: enable **Skip dependency certificate verification** in the
attack's advanced settings. It applies to that experiment only;
`STEADYBIT_EXTENSION_INSECURE_SKIP_VERIFY` does not affect the proxy.

When the attack starts, the execution log warns if only public CAs verify the
dependencies, or if a path in `SSL_CERT_DIR` / `SSL_CERT_FILE` is missing or
holds no certificate. When forwarding fails during the attack, the statistics
widget shows how often, and the execution log adds a tip on the dependency's
certificate.

> ⚠️ The private key can impersonate **any** HTTPS endpoint to anything that
> trusts it. Keep this to test environments, and treat the Secret accordingly.
