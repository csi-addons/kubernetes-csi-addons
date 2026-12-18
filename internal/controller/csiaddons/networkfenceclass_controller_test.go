/*
Copyright 2024 The Kubernetes-CSI-Addons Authors.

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
	"testing"

	csiaddonsv1alpha1 "github.com/csi-addons/kubernetes-csi-addons/api/csiaddons/v1alpha1"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestRemoveClassFromList(t *testing.T) {
	tests := []struct {
		name      string
		classes   []string
		className string
		expected  []string
	}{
		{
			name:      "Class exists in the middle",
			classes:   []string{"class1", "class2", "class3"},
			className: "class2",
			expected:  []string{"class1", "class3"},
		},
		{
			name:      "Class is the first element",
			classes:   []string{"class1", "class2", "class3"},
			className: "class1",
			expected:  []string{"class2", "class3"},
		},
		{
			name:      "Class is the last element",
			classes:   []string{"class1", "class2", "class3"},
			className: "class3",
			expected:  []string{"class1", "class2"},
		},
		{
			name:      "Class does not exist",
			classes:   []string{"class1", "class2", "class3"},
			className: "class4",
			expected:  []string{"class1", "class2", "class3"},
		},
		{
			name:      "Empty list",
			classes:   []string{},
			className: "class1",
			expected:  []string{},
		},
		{
			name:      "Removing the last class",
			classes:   []string{"class1"},
			className: "class1",
			expected:  []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := removeClassFromList(tt.classes, tt.className)
			assert.Equal(t, tt.expected, result, "classes should be equal")
		})
	}
}

func TestValidatePrefixedParameters(t *testing.T) {
	tests := []struct {
		name    string
		param   map[string]string
		wantErr bool
	}{
		{
			name: "valid parameters",
			param: map[string]string{
				prefixedNetworkFenceSecretNameKey:      "secret1",
				prefixedNetworkFenceSecretNamespaceKey: "namespace1",
			},
			wantErr: false,
		},
		{
			name: "empty secret name",
			param: map[string]string{
				prefixedNetworkFenceSecretNameKey:      "",
				prefixedNetworkFenceSecretNamespaceKey: "namespace1",
			},
			wantErr: true,
		},
		{
			name: "empty secret namespace",
			param: map[string]string{
				prefixedNetworkFenceSecretNameKey:      "secret1",
				prefixedNetworkFenceSecretNamespaceKey: "",
			},
			wantErr: true,
		},
		{
			name:    "unknown parameter key",
			param:   map[string]string{networkFenceParameterPrefix + "/unknownKey": "value"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePrefixedParameters(tt.param)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestNetworkFenceClassReconcileSkipsUntrustedCSIAddonsNodes(t *testing.T) {
	scheme := runtime.NewScheme()
	assert.NoError(t, csiaddonsv1alpha1.AddToScheme(scheme))

	nfc := &csiaddonsv1alpha1.NetworkFenceClass{
		ObjectMeta: metav1.ObjectMeta{Name: "nfc"},
		Spec:       csiaddonsv1alpha1.NetworkFenceClassSpec{Provisioner: "driver"},
	}
	trusted := newTestCSIAddonsNode("pod://sidecar.ns:9070")
	trusted.Status.Capabilities = []string{"network_fence.GET_CLIENTS_TO_FENCE"}
	// The CSIAddonsNode reconciler ignores untrusted objects, so they have
	// no capabilities. That must not make the reconcile fail.
	untrusted := newTestCSIAddonsNode("pod://sidecar.tenant:9070")
	untrusted.Namespace = "tenant"

	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(nfc, trusted, untrusted).
		WithIndex(&csiaddonsv1alpha1.CSIAddonsNode{}, driverName, func(o client.Object) []string {
			return []string{o.(*csiaddonsv1alpha1.CSIAddonsNode).Spec.Driver.Name}
		}).Build()

	r := &NetworkFenceClassReconciler{Client: cl, Scheme: scheme, TrustedNamespaces: newTestTrustedNamespaces(t)}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "nfc"}})
	assert.NoError(t, err)

	got := &csiaddonsv1alpha1.CSIAddonsNode{}
	assert.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(trusted), got))
	assert.Equal(t, `["nfc"]`, got.Annotations[networkFenceClassAnnotationKey])
	assert.NoError(t, cl.Get(context.Background(), client.ObjectKeyFromObject(untrusted), got))
	assert.NotContains(t, got.Annotations, networkFenceClassAnnotationKey)
}
