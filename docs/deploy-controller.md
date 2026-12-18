# Deploying the CSI-Addons Controller

The CSI-Addons Controller can be deployed by different ways:

## Configuration

**Available command-line arguments:**

| Option                             | Default value | Description                                                        |
| ---------------------------------- | ------------- | ------------------------------------------------------------------ |
| `--metrics-bind-address`           | `:8080`       | The address the metric endpoint binds to.                          |
| `--health-probe-bind-address`      | `:8081`       | The address the probe endpoint binds to.                           |
| `--leader-elect`                   | `false`       | Enable leader election for controller manager.                     |
| `--reclaim-space-timeout`          | `3m`          | Timeout for reclaimspace operation                                 |
| `--max-concurrent-reconciles`      | 100           | Maximum number of concurrent reconciles                            |
| `--enable-auth`                    | true          | Enable adding SA tokens to headers and TLS                         |
| `--volume-health-cleanup-interval` | `30m`         | Interval for stale PVC volume health annotation cleanup runs       |
| `--volume-health-stale-threshold`  | `2h`          | Staleness threshold for removing per-node volume health annotation |

> Note: Some of the above configuration options can also be configured using [`"csi-addons-config"` configmap](./csi-addons-config.md).
>
> Note: When `--enable-volume-health-cleanup=false`, the volume health cleanup worker is disabled.

**Available environment variables:**

| Variable                       | Default value | Description                                                                                                                                 |
| ------------------------------ | ------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `CSIADDONS_TRUSTED_NAMESPACES` | `""`          | Comma separated list of namespaces, in addition to the controller namespace (`--namespace`), in which `CSIAddonsNode` objects are accepted. |

### Trusted namespaces

The controller connects to the CSI-Addons sidecar that a `CSIAddonsNode` object refers to, using its
own credentials, and sends the operations for the volumes of the CSI driver to it. `CSIAddonsNode`
objects are therefore only accepted in trusted namespaces: the namespace of the controller, and the
namespaces listed in the `CSIADDONS_TRUSTED_NAMESPACES` environment variable. The sidecar creates the
`CSIAddonsNode` in the namespace of its Pod, so the namespaces where the CSI drivers run must be
trusted. A `CSIAddonsNode` is also only accepted when its endpoint refers to a Pod in its own namespace.

Any user that may create `CSIAddonsNode` objects in a trusted namespace is trusted. Only list
namespaces that are restricted to cluster administrators and CSI drivers.

`CSIAddonsNode` objects in other namespaces are ignored: the controller does not connect to them,
removes its finalizer from them, and reports the reason in their `status.message`. The variable is
read when the controller starts, changing it restarts the controller Pod.

The variable can be set without modifying the deployment manifests:

- for a deployment from the manifests in this repository:

  ```console
  kubectl -n csi-addons-system set env deployment/csi-addons-controller-manager \
      CSIADDONS_TRUSTED_NAMESPACES=<value1,value2>
  ```

- for an installation with OLM, in the `Subscription`:

  ```yaml
  spec:
    config:
      env:
        - name: CSIADDONS_TRUSTED_NAMESPACES
          value: <value1,value2>
  ```

## Installation for latest deployments

The latest CSI-Addons Controller can be installed from the `main` branch:

```console
$ kubectl apply -k "https://github.com/csi-addons/kubernetes-csi-addons/deploy/controller?ref=main"
namespace/csi-addons-system created
...
deployment.apps/csi-addons-controller-manager created
```

`deploy/controller/kustomization.yaml` groups `crds.yaml`, `rbac.yaml`, and `setup-controller.yaml`. Add any new required manifest to that `resources` list in the same change that introduces the file. `csi-addons-config.yaml` is an example ConfigMap and is not part of this install.

Manifests committed on `main` and on Git tags set the controller image to `quay.io/csiaddons/k8s-controller:latest`. Pointing `-k` at a release tag is not a pinned install. Use the release assets in the next section for a version-pinned install.

## Installation for versioned deployments

The versioned deployment of the CSI-Addons Controller can be installed using the specific version's YAML files as shown below:

> Note: set the `RELEASE` variable to the required version.

```console
$ export RELEASE="v0.8.0"

$ kubectl create -f https://github.com/csi-addons/kubernetes-csi-addons/releases/download/${RELEASE}/crds.yaml
...
customresourcedefinition.apiextensions.k8s.io/csiaddonsnodes.csiaddons.openshift.io created
customresourcedefinition.apiextensions.k8s.io/networkfences.csiaddons.openshift.io created
customresourcedefinition.apiextensions.k8s.io/reclaimspacecronjobs.csiaddons.openshift.io created
customresourcedefinition.apiextensions.k8s.io/reclaimspacejobs.csiaddons.openshift.io created

$ kubectl create -f https://github.com/csi-addons/kubernetes-csi-addons/releases/download/${RELEASE}/rbac.yaml
...
serviceaccount/csi-addons-controller-manager created
role.rbac.authorization.k8s.io/csi-addons-leader-election-role created
clusterrole.rbac.authorization.k8s.io/csi-addons-manager-role created
clusterrole.rbac.authorization.k8s.io/csi-addons-metrics-reader created
clusterrole.rbac.authorization.k8s.io/csi-addons-proxy-role created
rolebinding.rbac.authorization.k8s.io/csi-addons-leader-election-rolebinding created
clusterrolebinding.rbac.authorization.k8s.io/csi-addons-manager-rolebinding created
clusterrolebinding.rbac.authorization.k8s.io/csi-addons-proxy-rolebinding created
configmap/csi-addons-manager-config created
service/csi-addons-controller-manager-metrics-service created

$ kubectl create -f https://github.com/csi-addons/kubernetes-csi-addons/releases/download/${RELEASE}/setup-controller.yaml
...
deployment.apps/csi-addons-controller-manager created
```

This is the recommended and easiest way to deploy the controller.

- The "crds.yaml" create the required crds for csi-addons operations.

- The "rbac.yaml" creates the required rbac.

- The "setup-controller.yaml" creates the csi-addons-controller-manager.

## Installation by operator-sdk

A CSI-Addons bundle can be used to install the CSI-Addons Controller with the
following steps:

```console
kubectl create namespace storage-csi-addons
make operator-sdk
./bin/operator-sdk run bundle -n storage-csi-addons quay.io/csiaddons/k8s-bundle:latest
```

In the future, the bundle is expected to become available in the
[OperatorHub](https://operatorhub.io/).

## Installation with `kustomize`

This project uses `kustomize` and a `Makefile` for deploying. By running the
command

```console
$ make deploy
...
customresourcedefinition.apiextensions.k8s.io/csiaddonsnodes.csiaddons.openshift.io created
customresourcedefinition.apiextensions.k8s.io/reclaimspacejobs.csiaddons.openshift.io created
serviceaccount/csi-addons-controller-manager created
role.rbac.authorization.k8s.io/csi-addons-leader-election-role created
clusterrole.rbac.authorization.k8s.io/csi-addons-manager-role created
clusterrole.rbac.authorization.k8s.io/csi-addons-metrics-reader created
clusterrole.rbac.authorization.k8s.io/csi-addons-proxy-role created
rolebinding.rbac.authorization.k8s.io/csi-addons-leader-election-rolebinding created
clusterrolebinding.rbac.authorization.k8s.io/csi-addons-manager-rolebinding created
clusterrolebinding.rbac.authorization.k8s.io/csi-addons-proxy-rolebinding created
configmap/csi-addons-manager-config created
service/csi-addons-controller-manager-metrics-service created
deployment.apps/csi-addons-controller-manager created
```

the different components for the Controller will get deployed in the
`csi-addons-system` Namespace.

```console
$ kubectl -n csi-addons-system get all
NAME                                                 READY   STATUS    RESTARTS   AGE
pod/csi-addons-controller-manager-687d47b8c7-9m56f   2/2     Running   0          49s

NAME                                                    TYPE        CLUSTER-IP      EXTERNAL-IP   PORT(S)    AGE
service/csi-addons-controller-manager-metrics-service   ClusterIP   172.30.153.17   <none>        8443/TCP   49s

NAME                                            READY   UP-TO-DATE   AVAILABLE   AGE
deployment.apps/csi-addons-controller-manager   1/1     1            1           49s

NAME                                                       DESIRED   CURRENT   READY   AGE
replicaset.apps/csi-addons-controller-manager-687d47b8c7   1         1         1       49s
```

## NetworkPolicy

A NetworkPolicy for the controller-manager is included in all generated
manifests by default (`config/networkpolicy/`). The policy denies all
ingress to the controller-manager pod and allows open egress (required for
API server access and gRPC connections to CSI-driver sidecar pods in any
namespace).

## Resource Requirements

The resource requirements for the CSI-Addons Controller depends on the number of
PersistentVolumeClaims, Pods, Nodes and CSI-Addons CRs that are deployed in the
cluster. The resource requirements can be adjusted by the user depending on the
requirements of the cluster after observation. The default resource requirements
for the CSI-Addons Controller are as follows:

```yaml
resources:
  limits:
    cpu: 1000m
    memory: 512Mi
  requests:
    cpu: 10m
    memory: 64Mi
```
