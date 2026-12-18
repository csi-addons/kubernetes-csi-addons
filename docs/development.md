# Development

This document describes how to build, test and run the CSI-Addons components
from source. It is meant for people who want to contribute code to the project.
For the process around Pull-Requests, see the [Contribution
Guidelines](../CONTRIBUTING.md). For deploying a released version, see the
[installation guide](deploy-controller.md).

## Prerequisites

- **Go** - the version required by [`go.mod`](../go.mod) (check with
  `go version`). Newer patch releases of that minor version usually work.
- **make** and **Git**
- **A container runtime** - `podman` (preferred) or `docker`. This is not
  optional: `make test` (through `docker-generate-protobuf`) and all `docker-*`
  targets build a container-image. The Makefile detects `podman` first, and
  falls back to `docker`; set `CONTAINER_CMD` to override the detection.
- **kubectl** - for the deployment targets and for a local cluster
- Optional, but useful:
  - **kind** or **minikube** to create a throwaway cluster for manual testing
  - **golangci-lint** to run the same linter as CI without pushing

None of the build tools (`controller-gen`, `kustomize`, `setup-envtest`,
`operator-sdk`, ...) need to be installed on your system. They are built from
the [`tools/`](../tools) Go module into `./bin` on first use.

## Getting the source

Contributions follow the standard GitHub fork-and-Pull-Request workflow, so
work in a fork of the repository and point a remote at the upstream project:

```console
git clone git@github.com:<your-user>/kubernetes-csi-addons.git
cd kubernetes-csi-addons
git remote add upstream https://github.com/csi-addons/kubernetes-csi-addons.git
```

Keep `main` a mirror of upstream, and work on topic branches:

```console
git fetch upstream
git switch -c my-topic upstream/main
```

## Repository layout

| Path                   | Contents                                                                  |
| ---------------------- | ------------------------------------------------------------------------- |
| `api/`                 | API types for the Custom Resources (CRDs), one package per API group      |
| `cmd/manager/`         | The CSI-Addons controller (manager) binary                                |
| `cmd/csi-addons/`      | The `csi-addons` command-line tool, used for manual and automated testing |
| `sidecar/`             | The CSI-driver side-car binary                                            |
| `internal/controller/` | Reconcilers for the Custom Resources                                      |
| `internal/connection/` | gRPC connection (pool) towards the side-cars                              |
| `internal/proto/`      | Generated protobuf/gRPC stubs for the CSI-Addons spec                     |
| `internal/util/`       | Shared helpers, including the `csi-addons-config` ConfigMap reader        |
| `config/`              | Kubebuilder/kustomize sources for CRDs, RBAC and the manager Deployment   |
| `deploy/controller/`   | Generated YAML that is applied by `make deploy`                           |
| `docs/`                | User and design documentation                                             |
| `test/e2e/`            | End-to-end test suites, one package per feature                           |
| `test/scripts/ceph/`   | Scripts that deploy a Ceph cluster and CSI driver for end-to-end tests    |
| `tools/`               | Separate Go module that pins versions of the build tools                  |

## Building

```console
make build
```

This runs code generation, `go fmt` and `go vet` first, and then builds all
three binaries into `./bin`:

- `bin/csi-addons-manager` - the controller
- `bin/csi-addons-sidecar` - the side-car
- `bin/csi-addons` - the command-line tool

Individual binaries can be built with `make build-manager`, `make
build-sidecar` and `make build-tool`. The first invocation compiles the tools
from `tools/` into `./bin` as well, which takes a while; subsequent builds are
fast.

## Unit tests

```console
make test
```

`make test` is more than `go test`: it first regenerates CRDs and deep-copy
code, regenerates the protobuf stubs in a container, runs `go fmt` and `go
vet`, and only then runs the tests. The `test/e2e` packages are excluded.

The controller tests use [`envtest`][envtest], which starts a real
`kube-apiserver` and `etcd` locally. `make test` downloads those binaries
through `setup-envtest` and points `KUBEBUILDER_ASSETS` at them. To run a
single test without the full pipeline, build `setup-envtest` and export the
same assets yourself:

```console
make envtest
export KUBEBUILDER_ASSETS="$(./bin/setup-envtest use 1.37 -p path)"
go test ./internal/connection/... -run '^TestNewConnection$' -v
```

### Checking for generated drift

Several `make` targets rewrite files in the tree (`config/crd/bases`,
`deploy/controller`, `zz_generated.deepcopy.go`, `internal/proto`). CI fails
when the result differs from what is committed. Reproduce that check locally
before pushing:

```console
make test && make check-all-committed
```

`check-all-committed` fails if `git status --short` is not empty, so the
intended workflow is to run the generators and commit their output as part of
your change.

## Code generation

| Command                  | Output                                                                                                          |
| ------------------------ | --------------------------------------------------------------------------------------------------------------- |
| `make generate`          | `zz_generated.deepcopy.go` in `api/`                                                                            |
| `make manifests`         | CRDs in `config/crd/bases/` and the aggregated YAML in `deploy/controller/`                                     |
| `make generate-protobuf` | gRPC stubs in `internal/proto/` (run through `make docker-generate-protobuf` so `protoc` is not needed locally) |
| `make bundle`            | The OLM bundle in `bundle/` (not committed)                                                                     |

After changing anything under `api/`, run `make generate manifests` and commit
the result. The bundle is generated on demand and validated with `make
bundle-validate`.

## Running against a cluster

These targets operate on the cluster referenced by your `KUBECONFIG`:

```console
make install        # install the CRDs
make deploy         # deploy the controller (and CRDs)
make undeploy       # remove the controller
make uninstall      # remove the CRDs
```

`make deploy` uses the image reference from `CONTROLLER_IMG` and `TAG`, which
default to `quay.io/csiaddons/k8s-controller:latest`. For a cluster that
cannot pull from a registry, the common local loop with [kind][kind] is:

```console
kind create cluster
TAG=test make docker-build
kind load docker-image quay.io/csiaddons/k8s-controller:test
make deploy TAG=test
```

This is exactly what the `kind_deploy` CI job does.

To iterate on the controller code without rebuilding an image, `make run`
starts the manager as a normal process on your host and connects it to the
cluster in your `KUBECONFIG`. The CRDs still need to be installed (`make
install`).

## End-to-end tests

The end-to-end suites require a running cluster with a CSI driver that implements the
CSI-Addons operations under test. They are configured through a YAML file:

```console
cp test/e2e/e2e-config-sample.yaml test/e2e/e2e-config.yaml
$EDITOR test/e2e/e2e-config.yaml
make test-e2e
```

The sample file documents every field: the CSI driver name and namespace, the
StorageClasses to use, NetworkFence CIDRs, per-operation timeouts, and which
suites to run. Values can also be overridden with environment variables such
as `CSI_DRIVER_NAME` and `STORAGE_CLASS`.

Individual suites can be run with `make test-e2e-reclaimspace`, `make
test-e2e-volumereplication`, `make test-e2e-encryptionkeyrotation`, `make
test-e2e-networkfence` and `make test-e2e-volumegroupreplication`. A different
configuration file is selected with `E2E_CONFIG=...`.

For Ceph, `make copy-ceph-e2e-config` installs the Ceph-specific configuration
from `test/scripts/ceph/e2e-config.yaml`. The scripts in `test/scripts/ceph/`
provision the cluster and CSI driver that CI uses; the `e2e` workflow runs them
on minikube.

## Continuous integration

Every Pull-Request runs a set of GitHub workflows. Running the equivalent
`make` targets locally catches most failures before pushing:

| Workflow        | What it does                                                            | Local equivalent                                                                                                           |
| --------------- | ----------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `test-golang`   | `make test`, `go mod verify`, `go mod vendor`                           | `make test && go mod verify && go mod vendor && make check-all-committed`                                                  |
| `test-build`    | Validates the bundle, builds the controller, side-car and bundle images | `make bundle bundle-validate docker-build docker-build-sidecar docker-build-bundle`                                        |
| `kind-deploy`   | Deploys to a kind cluster and waits for the pod                         | see [Running against a cluster](#running-against-a-cluster)                                                                |
| `e2e-test`      | Runs the end-to-end suites against Ceph on minikube                     | `make test-e2e`                                                                                                            |
| `golangci-lint` | Static analysis                                                         | `golangci-lint run`                                                                                                        |
| `lint-extras`   | Super Linter (slim) with the per-language linters enabled               | see the workflow file                                                                                                      |
| `yamllint`      | YAML style checks against `.yamllint.yaml`                              | `yamllint .`                                                                                                               |
| `codespell`     | Spelling check                                                          | `codespell --check-filenames --check-hidden --skip=".git,go.mod,go.sum,vendor,*.svg" --ignore-words-list="NotIn,AfterAll"` |

Container-images are built for every platform listed in the `BUILD_PLATFORMS`
repository Variable, both for Pull-Requests and for merged changes. When the
Variable is not set, each image is built for the architecture of the runner
only. See the [CI documentation](ci.md).

## Submitting changes

- Branch off `upstream/main` and rebase rather than merge.
- Sign off your commits (`git commit -s`); this adds a `Signed-off-by` trailer.
- Prefix the commit subject with the component or area that changes, matching
  the existing history: `controller:`, `sidecar:`, `api:`, `docs:`, `build:`,
  `ci:`, `vendor:`.
- Record user-visible changes (features, fixes, breaking changes) in
  [`PendingReleaseNotes.md`](../PendingReleaseNotes.md) under the appropriate
  heading.
- Changes under `api/` get the `api` label added automatically by Mergify, and
  need an approval from both the contributors and the reviewers team.

Pull-Requests are merged by Mergify once they have two approvals and all
required checks pass. If you want to keep a Pull-Request open for discussion,
put `DNM` (do-not-merge) in the title.

[envtest]: https://book.kubebuilder.io/reference/envtest.html
[kind]: https://kind.sigs.k8s.io/
