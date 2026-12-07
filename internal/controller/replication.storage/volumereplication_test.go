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
	"testing"
	"time"

	"github.com/go-logr/logr/testr"
	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	replicationv1alpha1 "github.com/csi-addons/kubernetes-csi-addons/api/replication.storage/v1alpha1"
)

func TestGetScheduledTime(t *testing.T) {
	t.Parallel()
	const defaultScheduleTime = time.Hour
	logger := testr.New(t)
	testcases := []struct {
		parameters map[string]string
		time       time.Duration
	}{
		{
			parameters: map[string]string{
				"replication.storage.openshift.io/replication-secret-name": "rook-csi-rbd-provisioner",
				"schedulingInterval": "1m",
			},
			time: time.Minute,
		},
		{
			parameters: map[string]string{
				"replication.storage.openshift.io/replication-secret-name": "rook-csi-rbd-provisioner",
			},
			time: defaultScheduleTime,
		},
		{
			parameters: map[string]string{},
			time:       defaultScheduleTime,
		},
		{
			parameters: map[string]string{
				"schedulingInterval": "",
			},
			time: defaultScheduleTime,
		},
		{
			parameters: map[string]string{
				"schedulingInterval": "2mm",
			},
			time: defaultScheduleTime,
		},
		{
			parameters: map[string]string{
				"schedulingInterval": "10s",
			},
			time: 10 * time.Second,
		},
		{
			parameters: map[string]string{
				"schedulingInterval": "4m",
			},
			time: 2 * time.Minute,
		},
		{
			parameters: map[string]string{
				"schedulingInterval": "1h",
			},
			time: 30 * time.Minute,
		},
	}
	for _, tt := range testcases {
		newtt := tt
		t.Run("", func(t *testing.T) {
			t.Parallel()
			if got := getInfoReconcileInterval(newtt.parameters, logger); got != newtt.time {
				t.Errorf("GetSchedluedTime() = %v, want %v", got, newtt.time)
			}
		})
	}
}

func TestRemoveOwnerFromVGRAnnotation(t *testing.T) {
	t.Parallel()
	logger := testr.New(t)

	scheme := runtime.NewScheme()
	err := replicationv1alpha1.AddToScheme(scheme)
	assert.NoError(t, err)

	annotatedVGR := &replicationv1alpha1.VolumeGroupReplication{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-vgr",
			Namespace: "test-ns",
			Annotations: map[string]string{
				replicationv1alpha1.VolumeReplicationNameAnnotation: "test-vr",
			},
		},
	}

	t.Run("nil VGR does not panic and returns nil", func(t *testing.T) {
		t.Parallel()
		client := fake.NewClientBuilder().WithScheme(scheme).Build()
		reconciler := &VolumeReplicationReconciler{Client: client, Scheme: scheme}

		err := reconciler.removeOwnerFromVGRAnnotation(context.TODO(), logger, nil)
		assert.NoError(t, err)
	})

	t.Run("VGR deleted between Get and Update returns nil", func(t *testing.T) {
		t.Parallel()
		vgr := annotatedVGR.DeepCopy()
		fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(vgr).Build()
		reconciler := &VolumeReplicationReconciler{Client: fakeClient, Scheme: scheme}

		err := fakeClient.Delete(context.TODO(), vgr)
		assert.NoError(t, err)

		err = reconciler.removeOwnerFromVGRAnnotation(context.TODO(), logger, vgr)
		assert.NoError(t, err)
	})

	t.Run("annotation is removed from existing VGR", func(t *testing.T) {
		t.Parallel()
		vgr := annotatedVGR.DeepCopy()
		client := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(vgr).Build()
		reconciler := &VolumeReplicationReconciler{Client: client, Scheme: scheme}

		err := reconciler.removeOwnerFromVGRAnnotation(context.TODO(), logger, vgr)
		assert.NoError(t, err)

		updated := &replicationv1alpha1.VolumeGroupReplication{}
		err = client.Get(context.TODO(), types.NamespacedName{Name: "test-vgr", Namespace: "test-ns"}, updated)
		assert.NoError(t, err)
		_, ok := updated.Annotations[replicationv1alpha1.VolumeReplicationNameAnnotation]
		assert.False(t, ok)
	})
}
