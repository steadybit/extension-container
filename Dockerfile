# syntax=docker/dockerfile:1

##
## Prepare: third-party runtimes and file capabilities. The extension itself is compiled by goreleaser
## (dockers_v2), which puts the binaries into the build context, one directory per platform.
##
FROM --platform=$BUILDPLATFORM debian:13-slim AS prepare

WORKDIR /app

# The CI passes the build date as APT_REFRESH, so the cached packages are refreshed at least once a day.
ARG APT_REFRESH
RUN apt-get -qq update \
    && apt-get -qq install -y --no-install-recommends ca-certificates libcap2-bin gpg gpg-agent curl

ARG TARGETARCH
ARG TARGETPLATFORM
ARG RUNC_VERSION=v1.6.1
ARG CRUN_VERSION=1.30.1

# As of today the runc binary from debian is built using golang 1.19.8 and will be flagged by CVE scanners as vulnerable to several CVEs.
# We are dowonloading the runc binary from the official github release page and will use it instead of the one from the debian package.
# Keys and signatures are downloaded to files, not piped into gpg: curl can only discard a partial download before a retry if it wrote to a file.
RUN curl --proto "=https" --retry 5 --retry-all-errors -sfL -o ./runc https://github.com/opencontainers/runc/releases/download/$RUNC_VERSION/runc.$TARGETARCH \
    && curl --proto "=https" --retry 5 --retry-all-errors -sfL -o ./runc.keyring https://raw.githubusercontent.com/opencontainers/runc/refs/heads/main/runc.keyring \
    && curl --proto "=https" --retry 5 --retry-all-errors -sfL -o ./runc.asc https://github.com/opencontainers/runc/releases/download/$RUNC_VERSION/runc.$TARGETARCH.asc \
    && gpg --import ./runc.keyring \
    && gpg --verify ./runc.asc ./runc \
    && chmod a+x ./runc

RUN curl --proto "=https" --retry 5 --retry-all-errors -sfL -o ./crun https://github.com/containers/crun/releases/download/$CRUN_VERSION/crun-$CRUN_VERSION-linux-$TARGETARCH \
    && curl --proto "=https" --retry 5 --retry-all-errors -sfL -o ./crun.keyring https://github.com/giuseppe.gpg \
    && curl --proto "=https" --retry 5 --retry-all-errors -sfL -o ./crun.asc https://github.com/containers/crun/releases/download/$CRUN_VERSION/crun-$CRUN_VERSION-linux-$TARGETARCH.asc \
    && gpg --import ./crun.keyring \
    && gpg --verify ./crun.asc ./crun \
    && chmod a+x ./crun

COPY $TARGETPLATFORM/extension-container ./extension

#Ambient set of capabilities are not really working, therefore we set the capabilities on the binary directly. More on this: https://github.com/kubernetes/kubernetes/issues/56374
RUN setcap "cap_setuid,cap_sys_chroot,cap_setgid,cap_net_admin,cap_sys_admin,cap_dac_override,cap_sys_ptrace,cap_sys_resource+eip" ./extension

##
## Runtime
##
FROM debian:13-slim

LABEL "steadybit.com.discovery-disabled"="true"

ARG USERNAME=steadybit
ARG USER_UID=10000
ARG USER_GID=$USER_UID
ARG TARGETARCH

ENV STEADYBIT_EXTENSION_NSMOUNT_PATH="/nsmount"
ENV STEADYBIT_EXTENSION_MEMFILL_PATH="/memfill"
ENV STEADYBIT_EXTENSION_DNS_INJECT_PATH="/dns-inject"
ENV STEADYBIT_EXTENSION_TRANSPARENT_PROXY_PATH="/transparent-proxy"

RUN groupadd --gid $USER_GID $USERNAME \
    && useradd --uid $USER_UID --gid $USER_GID -m $USERNAME

# The CI passes the build date as APT_REFRESH, so the cached packages are upgraded at least once a day.
ARG APT_REFRESH
RUN apt-get -qq update \
    && apt-get -qq -y upgrade \
    && apt-get -qq install -y --no-install-recommends procps stress-ng iptables iproute2 bind9-dnsutils libcap2-bin util-linux \
    && apt-get -y autoremove \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /run/systemd/system /sidecar

ARG VERSION=unknown
ARG REVISION=unknown
LABEL "version"="${VERSION}"
LABEL "revision"="${REVISION}"
RUN echo "$VERSION" > /version.txt && echo "$REVISION" > /revision.txt

COPY --from=prepare /app/runc /usr/sbin/runc
COPY --from=prepare /app/crun /usr/bin/crun

USER $USER_UID

WORKDIR /

COPY dist/nsmount.${TARGETARCH} /nsmount
COPY dist/memfill.${TARGETARCH} /memfill
COPY dist/dns-inject.${TARGETARCH} /dns-inject
COPY dist/transparent-proxy.${TARGETARCH} /transparent-proxy
COPY --from=prepare /app/extension /extension
COPY licenses /licenses

EXPOSE 8086 8082

ENTRYPOINT ["/extension"]
