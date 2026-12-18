/*
Copyright 2022 The Kubernetes-CSI-Addons Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	csiaddonsv1alpha1 "github.com/csi-addons/kubernetes-csi-addons/api/csiaddons/v1alpha1"
	"github.com/csi-addons/kubernetes-csi-addons/internal/connection"
	"github.com/csi-addons/kubernetes-csi-addons/internal/util"
	"github.com/csi-addons/spec/lib/go/identity"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestParseEndpoint(t *testing.T) {
	// test empty namespace
	_, _, _, err := parseEndpoint("pod://pod-name:5678")
	assert.Error(t, err)

	// test empty namespace
	_, _, _, err = parseEndpoint("pod://pod-name.:5678")
	assert.Error(t, err)

	namespace, podname, port, err := parseEndpoint("pod://pod-name.csi-addons:5678")
	assert.NoError(t, err)
	assert.Equal(t, namespace, "csi-addons")
	assert.Equal(t, podname, "pod-name")
	assert.Equal(t, port, "5678")

	namespace, podname, port, err = parseEndpoint("pod://csi.pod.ns-cluster.local:5678")
	assert.NoError(t, err)
	assert.Equal(t, namespace, "local")
	assert.Equal(t, podname, "csi.pod.ns-cluster")
	assert.Equal(t, port, "5678")

	// test empty podname
	_, _, _, err = parseEndpoint("pod://.local:5678")
	assert.Error(t, err)

}

func TestParseCapabilities(t *testing.T) {
	tests := []struct {
		name     string
		caps     []*identity.Capability
		expected []string
	}{
		{
			name:     "Empty capabilities",
			caps:     []*identity.Capability{},
			expected: []string{},
		},
		{
			name: "Single capability",
			caps: []*identity.Capability{
				{
					Type: &identity.Capability_Service_{
						Service: &identity.Capability_Service{
							Type: identity.Capability_Service_NODE_SERVICE,
						},
					},
				},
			},
			expected: []string{"service.NODE_SERVICE"},
		},
		{
			name: "Multiple capabilities",
			caps: []*identity.Capability{
				{
					Type: &identity.Capability_Service_{
						Service: &identity.Capability_Service{
							Type: identity.Capability_Service_NODE_SERVICE,
						},
					},
				},
				{
					Type: &identity.Capability_ReclaimSpace_{
						ReclaimSpace: &identity.Capability_ReclaimSpace{
							Type: identity.Capability_ReclaimSpace_ONLINE,
						},
					},
				},
			},
			expected: []string{"service.NODE_SERVICE", "reclaim_space.ONLINE"},
		},
		{
			name: "Same capability with different types",
			caps: []*identity.Capability{
				{
					Type: &identity.Capability_ReclaimSpace_{
						ReclaimSpace: &identity.Capability_ReclaimSpace{
							Type: identity.Capability_ReclaimSpace_ONLINE,
						},
					},
				},
				{
					Type: &identity.Capability_ReclaimSpace_{
						ReclaimSpace: &identity.Capability_ReclaimSpace{
							Type: identity.Capability_ReclaimSpace_OFFLINE,
						},
					},
				},
			},
			expected: []string{"reclaim_space.ONLINE", "reclaim_space.OFFLINE"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseCapabilities(tt.caps)
			assert.Equal(t, tt.expected, result)
		})
	}
}
func TestGetRetryCountFromReason(t *testing.T) {
	tests := []struct {
		name    string
		reason  string
		want    int
		wantErr bool
	}{
		{
			name:    "empty reason",
			reason:  "",
			want:    0,
			wantErr: false,
		},
		{
			name:    "valid reason",
			reason:  "retry: 2",
			want:    2,
			wantErr: false,
		},
		{
			name:    "valid with extra spaces",
			reason:  "retry:    5",
			want:    5,
			wantErr: false,
		},
		{
			name:    "valid with trailing spaces",
			reason:  "something:  10  ",
			want:    10,
			wantErr: false,
		},
		{
			name:    "no colon",
			reason:  "retry 3",
			want:    0,
			wantErr: true,
		},
		{
			name:    "non-integer value",
			reason:  "retry: abc",
			want:    0,
			wantErr: true,
		},
		{
			name:    "multiple colons",
			reason:  "prefix: 7:extra",
			want:    0,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getRetryCountFromReason(tt.reason)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

// newTestCSIAddonsNode returns CSIAddonsNode "ns/node-1" with the given endpoint.
func newTestCSIAddonsNode(endpoint string) *csiaddonsv1alpha1.CSIAddonsNode {
	return &csiaddonsv1alpha1.CSIAddonsNode{
		ObjectMeta: metav1.ObjectMeta{Name: "node-1", Namespace: "ns"},
		Spec: csiaddonsv1alpha1.CSIAddonsNodeSpec{
			Driver: csiaddonsv1alpha1.CSIAddonsNodeDriver{Name: "driver", NodeID: "node-1", EndPoint: endpoint},
		},
	}
}

// newTestTrustedNamespaces returns the trusted namespaces "csi-addons" (the
// controller namespace) and "ns", the namespace of newTestCSIAddonsNode().
func newTestTrustedNamespaces(t *testing.T) *util.TrustedNamespaces {
	t.Helper()
	trusted, err := util.NewTrustedNamespaces("csi-addons", "ns")
	assert.NoError(t, err)

	return trusted
}

// newTestConnPool returns a pool with a connection of CSIAddonsNode "ns/node-1"
// to each of the given sidecar Pods, stored under the key derived from the Pod
// name like the reconciler does.
func newTestConnPool(podNames ...string) *connection.ConnectionPool {
	pool := connection.NewConnectionPool()
	for _, n := range podNames {
		pool.Put("ns/"+util.NormalizeLeaseName(n), &connection.Connection{Namespace: "ns", Name: "node-1", PodName: n})
	}
	return pool
}

func TestRemoveStaleConnections(t *testing.T) {
	scheme := runtime.NewScheme()
	assert.NoError(t, corev1.AddToScheme(scheme))
	pod := func(name string) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns"}}
	}
	terminating := pod("pod-terminating")
	terminating.Finalizers = []string{"test"}
	terminating.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	cl := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(pod("pod-a"), pod("rbd.csi.ceph.com-nodeplugin-b"), terminating).Build()
	logger := logr.Discard()

	// The current connection is kept although its Pod is not found, and a
	// Pod name is matched before it is normalized into the key.
	pool := newTestConnPool("pod-old", "pod-terminating", "pod-a", "rbd.csi.ceph.com-nodeplugin-b", "pod-new")
	r := &CSIAddonsNodeReconciler{Client: cl, ConnPool: pool}
	r.removeStaleConnections(context.Background(), &logger, newTestCSIAddonsNode("pod://pod-new.ns:9070"), "ns/pod-new", "ns")
	assert.Nil(t, pool.GetByKey("ns/pod-old"))
	assert.Nil(t, pool.GetByKey("ns/pod-terminating"))
	assert.NotNil(t, pool.GetByKey("ns/pod-a"))
	assert.NotNil(t, pool.GetByKey("ns/rbd-csi-ceph-com-nodeplugin-b"))
	assert.NotNil(t, pool.GetByKey("ns/pod-new"))

	// Pods outside the CSIAddonsNode namespace are not fetched, so nothing is removed.
	pool = newTestConnPool("pod-old", "pod-new")
	r = &CSIAddonsNodeReconciler{Client: cl, ConnPool: pool}
	r.removeStaleConnections(context.Background(), &logger, newTestCSIAddonsNode("pod://pod-new.other:9070"), "ns/pod-new", "other")
	assert.NotNil(t, pool.GetByKey("ns/pod-old"))

	// A connection is kept when its Pod cannot be fetched.
	failing := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			return errors.New("unavailable")
		},
	}).Build()
	pool = newTestConnPool("pod-old", "pod-new")
	r = &CSIAddonsNodeReconciler{Client: failing, ConnPool: pool}
	r.removeStaleConnections(context.Background(), &logger, newTestCSIAddonsNode("pod://pod-new.ns:9070"), "ns/pod-new", "ns")
	assert.NotNil(t, pool.GetByKey("ns/pod-old"))
}

func TestReconcileDeletionRemovesAllConnections(t *testing.T) {
	scheme := runtime.NewScheme()
	assert.NoError(t, corev1.AddToScheme(scheme))
	assert.NoError(t, csiaddonsv1alpha1.AddToScheme(scheme))
	node := newTestCSIAddonsNode("pod://pod-new.ns:9070")
	node.Finalizers = []string{csiAddonsNodeFinalizer}
	node.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(node).Build()

	pool := newTestConnPool("pod-old", "pod-new")
	r := &CSIAddonsNodeReconciler{Client: cl, ConnPool: pool, TrustedNamespaces: newTestTrustedNamespaces(t)}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "node-1", Namespace: "ns"}})
	assert.NoError(t, err)
	assert.Empty(t, pool.GetByCSIAddonsNode("ns", "node-1"))
}

// identityServer is a sidecar that reports no capabilities, which is enough
// for the reconciler to connect to it.
type identityServer struct {
	identity.UnimplementedIdentityServer
}

func (identityServer) GetCapabilities(context.Context, *identity.GetCapabilitiesRequest) (*identity.GetCapabilitiesResponse, error) {
	return &identity.GetCapabilitiesResponse{}, nil
}

func TestReconcileRemovesStaleConnections(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	server := grpc.NewServer()
	identity.RegisterIdentityServer(server, identityServer{})
	go func() {
		_ = server.Serve(listener)
	}()
	defer server.Stop()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	assert.NoError(t, err)

	scheme := runtime.NewScheme()
	assert.NoError(t, corev1.AddToScheme(scheme))
	assert.NoError(t, csiaddonsv1alpha1.AddToScheme(scheme))
	node := newTestCSIAddonsNode("pod://pod-new.ns:" + port)
	sidecar := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "pod-new", Namespace: "ns"},
		Status:     corev1.PodStatus{PodIP: "127.0.0.1"},
	}
	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(node, sidecar).WithStatusSubresource(node).Build()

	// The connection of the replaced sidecar Pod "pod-old" is still in the pool.
	pool := newTestConnPool("pod-old")
	r := &CSIAddonsNodeReconciler{Client: cl, ConnPool: pool, TrustedNamespaces: newTestTrustedNamespaces(t)}
	_, err = r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "node-1", Namespace: "ns"}})
	assert.NoError(t, err)
	assert.Nil(t, pool.GetByKey("ns/pod-old"))
	assert.NotNil(t, pool.GetByKey("ns/pod-new"))
}

func TestUntrustedReason(t *testing.T) {
	r := &CSIAddonsNodeReconciler{TrustedNamespaces: newTestTrustedNamespaces(t)}
	node := func(namespace, endpoint string) *csiaddonsv1alpha1.CSIAddonsNode {
		n := newTestCSIAddonsNode(endpoint)
		n.Namespace = namespace

		return n
	}

	assert.Empty(t, r.untrustedReason(node("ns", "pod://sidecar.ns:9070")))
	// Parse errors of the endpoint are reported when resolving it.
	assert.Empty(t, r.untrustedReason(node("ns", "10.0.0.1:9070")))

	// The reason is reported in the status of the CSIAddonsNode, it must not
	// tell how the controller is configured.
	reason := r.untrustedReason(node("tenant", "pod://sidecar.tenant:9070"))
	assert.Equal(t, "the namespace is not trusted by the CSI-Addons controller", reason)
	assert.NotContains(t, reason, util.TrustedNamespacesEnv)

	assert.Equal(t, "the endpoint refers to a Pod outside of the namespace",
		r.untrustedReason(node("ns", "pod://sidecar.csi-addons:9070")))

	// Without trusted namespaces, nothing is trusted.
	r = &CSIAddonsNodeReconciler{}
	assert.NotEmpty(t, r.untrustedReason(node("ns", "pod://sidecar.ns:9070")))
}

func TestReconcileIgnoresUntrustedCSIAddonsNode(t *testing.T) {
	tests := []struct {
		name      string
		namespace string
		endpoint  string
		deleting  bool
		reason    string
	}{
		{
			name:      "untrusted namespace",
			namespace: "tenant",
			endpoint:  "pod://sidecar.tenant:9070",
			reason:    "the namespace is not trusted",
		},
		{
			name:      "endpoint outside of the namespace",
			namespace: "ns",
			endpoint:  "pod://sidecar.tenant:9070",
			reason:    "the endpoint refers to a Pod outside of the namespace",
		},
		{
			name:      "untrusted namespace while deleting",
			namespace: "tenant",
			endpoint:  "pod://sidecar.tenant:9070",
			deleting:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			assert.NoError(t, corev1.AddToScheme(scheme))
			assert.NoError(t, csiaddonsv1alpha1.AddToScheme(scheme))

			// A CSIAddonsNode that was connected before the namespace
			// restriction existed.
			node := newTestCSIAddonsNode(tt.endpoint)
			node.Namespace = tt.namespace
			node.Finalizers = []string{csiAddonsNodeFinalizer}
			node.Status = csiaddonsv1alpha1.CSIAddonsNodeStatus{
				State:        csiaddonsv1alpha1.CSIAddonsNodeStateConnected,
				Capabilities: []string{"service.NODE_SERVICE"},
			}
			if tt.deleting {
				node.DeletionTimestamp = &metav1.Time{Time: time.Now()}
			}
			key := types.NamespacedName{Name: node.Name, Namespace: node.Namespace}

			// The endpoint must never be resolved, so fail any Pod lookup.
			cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(node).WithStatusSubresource(node).
				WithInterceptorFuncs(interceptor.Funcs{
					Get: func(ctx context.Context, c client.WithWatch, k client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
						if _, ok := obj.(*corev1.Pod); ok {
							t.Errorf("unexpected lookup of Pod %s", k)
						}

						return c.Get(ctx, k, obj, opts...)
					},
				}).Build()

			pool := connection.NewConnectionPool()
			pool.Put(tt.namespace+"/sidecar", &connection.Connection{Namespace: tt.namespace, Name: node.Name, PodName: "sidecar"})

			r := &CSIAddonsNodeReconciler{Client: cl, ConnPool: pool, TrustedNamespaces: newTestTrustedNamespaces(t)}
			res, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: key})
			assert.NoError(t, err)
			assert.Equal(t, ctrl.Result{}, res)
			assert.Empty(t, pool.GetByCSIAddonsNode(tt.namespace, node.Name))

			got := &csiaddonsv1alpha1.CSIAddonsNode{}
			err = cl.Get(context.Background(), key, got)
			if tt.deleting {
				// Removing the finalizer lets the object be deleted.
				assert.True(t, apierrors.IsNotFound(err))

				return
			}
			assert.NoError(t, err)
			assert.Empty(t, got.Finalizers)
			assert.Equal(t, csiaddonsv1alpha1.CSIAddonsNodeStateFailed, got.Status.State)
			assert.Contains(t, got.Status.Message, tt.reason)
			assert.NotContains(t, got.Status.Message, util.TrustedNamespacesEnv)
			assert.Empty(t, got.Status.Capabilities)

			// A second reconcile does not update the object again.
			rv := got.ResourceVersion
			_, err = r.Reconcile(context.Background(), ctrl.Request{NamespacedName: key})
			assert.NoError(t, err)
			assert.NoError(t, cl.Get(context.Background(), key, got))
			assert.Equal(t, rv, got.ResourceVersion)
		})
	}
}
