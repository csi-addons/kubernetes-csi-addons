/*
Copyright 2026 The Kubernetes-CSI-Addons Authors.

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
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/go-logr/logr/testr"

	replicationv1alpha1 "github.com/csi-addons/kubernetes-csi-addons/api/replication.storage/v1alpha1"
)

func TestRemoveFinalizerFromVGRContent(t *testing.T) {
	t.Parallel()
	logger := testr.New(t)

	scheme := runtime.NewScheme()
	err := replicationv1alpha1.AddToScheme(scheme)
	assert.NoError(t, err)

	newVGRC := func() *replicationv1alpha1.VolumeGroupReplicationContent {
		return &replicationv1alpha1.VolumeGroupReplicationContent{
			ObjectMeta: metav1.ObjectMeta{
				Name:       "test-vgrc",
				Finalizers: []string{volumeReplicationFinalizer},
			},
		}
	}

	t.Run("VGRC absent from the apiserver returns nil", func(t *testing.T) {
		t.Parallel()
		vgrc := newVGRC()
		fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()

		err := removeFinalizerFromVGRContent(fakeClient, logger, vgrc, volumeReplicationFinalizer)
		assert.NoError(t, err)
	})

	t.Run("finalizer is removed from existing VGRC", func(t *testing.T) {
		t.Parallel()
		vgrc := newVGRC()
		fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(vgrc).Build()

		err := removeFinalizerFromVGRContent(fakeClient, logger, vgrc, volumeReplicationFinalizer)
		assert.NoError(t, err)

		updated := &replicationv1alpha1.VolumeGroupReplicationContent{}
		err = fakeClient.Get(t.Context(), client.ObjectKey{Name: "test-vgrc"}, updated)
		assert.NoError(t, err)
		assert.NotContains(t, updated.Finalizers, volumeReplicationFinalizer)
	})
}
