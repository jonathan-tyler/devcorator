# Source: Hummingbird go 1.27.3-builder, stream 1.27, linux/amd64 child manifest.
FROM registry.access.redhat.com/hi/go@sha256:e02dc19c8bb988b8a3b04503aa1ae6bdd11e94ac94352fbc3622d3e5d9a82ee6 AS build-base
ENV GOTOOLCHAIN=local GOTELEMETRY=off
USER 0
RUN dnf install -y --setopt=install_weak_deps=False ca-certificates git && dnf clean all

FROM build-base AS development
ENV HOME=/home/nonroot \
    GOPATH=/home/nonroot/go \
    GOTOOLCHAIN=local \
    GOTELEMETRY=off \
    GOMAXPROCS=2 \
    GOFLAGS=-p=2 \
    PATH=/usr/local/bin:/usr/local/go/bin:/usr/bin:/usr/sbin:/bin:/sbin
USER 0
ARG USER_UID=1000
ARG USER_GID=1000

RUN dnf install -y --setopt=install_weak_deps=False \
      podman-remote jq findutils tar gzip \
      curl openssl diffutils ShellCheck util-linux-core && \
    dnf clean all && \
    groupadd --gid "${USER_GID}" nonroot && \
    useradd --uid "${USER_UID}" --gid "${USER_GID}" --create-home \
      --home-dir /home/nonroot --shell /bin/bash nonroot

# Use the upstream Node.js build; the lab's RPM Node builds crash on CLI configuration reads.
RUN curl --fail --silent --show-error --proto '=https' --connect-timeout 15 --max-time 120 \
      https://nodejs.org/dist/v22.24.0/node-v22.24.0-linux-x64.tar.gz \
      --output /tmp/node-linux-x64.tar.gz && \
    printf '%s  %s\n' 041b90ba23e6cdf953295aa9eb437e4eba1e161eb492d52b63c1860ae428a463 \
      /tmp/node-linux-x64.tar.gz | sha256sum --check --strict && \
    tar --extract --gzip --file=/tmp/node-linux-x64.tar.gz --directory=/usr/local --strip-components=1 --no-same-owner && \
    rm /tmp/node-linux-x64.tar.gz

COPY components/overlayprofiles/internal/core/devcontainer-cli-version.txt /tmp/devcontainer-version.txt
RUN npm install --global --ignore-scripts --no-audit --no-fund "@devcontainers/cli@$(tr -d '\n' < /tmp/devcontainer-version.txt)" && \
    npm cache clean --force && \
    GOBIN=/usr/local/bin go install golang.org/x/tools/gopls@v0.24.0 && \
    go clean -modcache -cache && \
    chown -R nonroot:nonroot /home/nonroot

COPY go.mod go.sum /tmp/cli-notice/
COPY components/ /tmp/cli-notice/components/
COPY internal/ /tmp/cli-notice/internal/
COPY .devcontainer/cli-notice/ /tmp/cli-notice/.devcontainer/cli-notice/
RUN cd /tmp/cli-notice && \
    GOCACHE=/tmp/cli-notice-build-cache GOPATH=/tmp/cli-notice-gopath \
    go build -trimpath -o /usr/local/bin/dev-cli-notice ./.devcontainer/cli-notice

COPY .devcontainer/dev-podman.sh /usr/local/bin/dev-podman
COPY .devcontainer/podman-event-args.sh /usr/local/bin/podman-event-args.sh
COPY .devcontainer/check-ready.sh /usr/local/bin/dev-environment-check
RUN chmod 0755 /usr/local/bin/dev-podman /usr/local/bin/dev-environment-check && \
    ln -s /usr/local/bin/dev-podman /usr/local/bin/podman
USER nonroot
WORKDIR /home/nonroot
CMD ["sleep", "infinity"]

FROM build-base AS build
ENV GOMAXPROCS=2 GOFLAGS=-p=2
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download all
COPY components/ ./components/
COPY registry/ ./registry/
COPY internal/ ./internal/
COPY cmd/ ./cmd/
COPY LICENSE.md THIRD_PARTY_NOTICES.md ./
COPY build/compile.sh build/version.sh ./build/

# Builds without release inputs keep the existing local runtime workflow.
ARG DEVCORATOR_VERSION=0.0.0-dev
ARG DEVCORATOR_REVISION=unversioned
RUN mkdir /out && bash build/compile.sh /out/devcorator "$DEVCORATOR_VERSION" "$DEVCORATOR_REVISION"

# Source: Hummingbird static, latest stream/default variant, linux/amd64 child manifest.
FROM registry.access.redhat.com/hi/static@sha256:cd0c0b118b3e34caec574495676b0455f5bd9edc5f2eaa3c76dbcb278d044ecf AS runtime
COPY --from=build --chown=65532:65532 /out/devcorator /usr/local/bin/devcorator
COPY --from=build /usr/share/licenses/golang/ /usr/share/licenses/go/
COPY --from=build /src/LICENSE.md /src/THIRD_PARTY_NOTICES.md /usr/share/licenses/devcorator/
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/devcorator"]
CMD []
