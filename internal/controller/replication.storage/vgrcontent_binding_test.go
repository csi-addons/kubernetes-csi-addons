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
	"context"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	replicationv1alpha1 "github.com/csi-addons/kubernetes-csi-addons/api/replication.storage/v1alpha1"
)

const (
	victimNamespace  = "victim-ns"
	victimVGR        = "victim-vgr"
	victimVGRContent = "victim-vgrcontent"
)

// newVictimVGRContent returns a VGRContent that is bound to the VGR
// victim-ns/victim-vgr, as the VGR reconciler creates it.
func newVictimVGRContent() *replicationv1alpha1.VolumeGroupReplicationContent {
	return &replicationv1alpha1.VolumeGroupReplicationContent{
		ObjectMeta: metav1.ObjectMeta{
			Name:              victimVGRContent,
			CreationTimestamp: metav1.Now(),
			Annotations: map[string]string{
				volumeGroupReplicationRef: victimNamespace + "/" + victimVGR,
			},
		},
		Spec: replicationv1alpha1.VolumeGroupReplicationContentSpec{
			VolumeGroupReplicationRef: &corev1.ObjectReference{
				Kind:      volumeGroupReplication,
				Name:      victimVGR,
				Namespace: victimNamespace,
				UID:       "victim-uid",
			},
			Provisioner:                     "test-driver",
			VolumeGroupReplicationClassName: "volume-group-replication-class",
			VolumeGroupReplicationHandle:    "victim-group",
			Source: replicationv1alpha1.VolumeGroupReplicationContentSource{
				VolumeHandles: []string{"victim-volume"},
			},
		},
	}
}

// newAttackerVGR returns a VGR in mockNamespace that names the VGRContent of
// the VGR victim-ns/victim-vgr.
func newAttackerVGR() *replicationv1alpha1.VolumeGroupReplication {
	vgr := &replicationv1alpha1.VolumeGroupReplication{}
	mockVolumeGroupReplicationObj.DeepCopyInto(vgr)
	vgr.Spec.VolumeGroupReplicationContentName = victimVGRContent
	vgr.Spec.ReplicationState = replicationv1alpha1.Primary

	return vgr
}

func TestCheckVGRContentBinding(t *testing.T) {
	t.Parallel()
	vgr := &replicationv1alpha1.VolumeGroupReplication{
		ObjectMeta: metav1.ObjectMeta{Name: "vgr", Namespace: "ns", UID: "new-uid"},
	}
	content := func(ref *corev1.ObjectReference, annotation string) *replicationv1alpha1.VolumeGroupReplicationContent {
		c := &replicationv1alpha1.VolumeGroupReplicationContent{ObjectMeta: metav1.ObjectMeta{Name: "content"}}
		c.Spec.VolumeGroupReplicationRef = ref
		if annotation != "" {
			c.Annotations = map[string]string{volumeGroupReplicationRef: annotation}
		}

		return c
	}

	tests := []struct {
		name         string
		content      *replicationv1alpha1.VolumeGroupReplicationContent
		wantRefersTo bool
		wantErr      bool
	}{
		{
			name:         "bound to the VGR",
			content:      content(&corev1.ObjectReference{Name: "vgr", Namespace: "ns", UID: "new-uid"}, "ns/vgr"),
			wantRefersTo: true,
		},
		{
			name:         "bound to a recreated VGR with the same name",
			content:      content(&corev1.ObjectReference{Name: "vgr", Namespace: "ns", UID: "old-uid"}, "ns/vgr"),
			wantRefersTo: true,
		},
		{
			name:    "bound to a VGR in another namespace",
			content: content(&corev1.ObjectReference{Name: "vgr", Namespace: "other", UID: "uid"}, "other/vgr"),
			wantErr: true,
		},
		{
			name:    "bound to another VGR in the namespace",
			content: content(&corev1.ObjectReference{Name: "other", Namespace: "ns", UID: "uid"}, "ns/other"),
			wantErr: true,
		},
		{
			name:    "the reference takes precedence over the annotation",
			content: content(&corev1.ObjectReference{Name: "vgr", Namespace: "other", UID: "uid"}, "ns/vgr"),
			wantErr: true,
		},
		{
			name:         "restored for the VGR",
			content:      content(nil, "ns/vgr"),
			wantRefersTo: true,
		},
		{
			name:    "restored for a VGR in another namespace",
			content: content(nil, "other/vgr"),
			wantErr: true,
		},
		{
			name:    "created by an administrator",
			content: content(nil, ""),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.wantRefersTo, vgrContentRefersTo(tt.content, vgr))
			err := checkVGRContentBinding(tt.content, vgr)
			if tt.wantErr {
				assert.ErrorIs(t, err, errVGRContentNotBound)
				// The error is reported in the status of objects that
				// users can read, it must not name the owner.
				assert.NotContains(t, err.Error(), vgrContentOwner(tt.content))
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestVGRContentOwner(t *testing.T) {
	t.Parallel()

	bound := newVictimVGRContent()
	assert.Equal(t, victimNamespace+"/"+victimVGR, vgrContentOwner(bound))

	// The reference takes precedence over the annotation.
	bound.Annotations[volumeGroupReplicationRef] = "other/vgr"
	assert.Equal(t, victimNamespace+"/"+victimVGR, vgrContentOwner(bound))

	claimed := newVictimVGRContent()
	claimed.Spec.VolumeGroupReplicationRef = nil
	assert.Equal(t, victimNamespace+"/"+victimVGR, vgrContentOwner(claimed))

	unbound := &replicationv1alpha1.VolumeGroupReplicationContent{}
	assert.Empty(t, vgrContentOwner(unbound))
}

func TestVGRDoesNotUseVGRContentOfAnotherVGR(t *testing.T) {
	t.Parallel()

	claimed := newVictimVGRContent()
	claimed.Spec.VolumeGroupReplicationRef = nil

	tests := []struct {
		name    string
		content *replicationv1alpha1.VolumeGroupReplicationContent
	}{
		{name: "bound to a VGR in another namespace", content: newVictimVGRContent()},
		{name: "restored for a VGR in another namespace", content: claimed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vgr := newAttackerVGR()
			pvc := mockVGRPersistentVolumeClaim.DeepCopy()
			pv := mockVGRPersistentVolume.DeepCopy()
			r := createFakeVolumeGroupReplicationReconciler(t, vgr, tt.content.DeepCopy(), pvc, pv,
				mockVolumeGroupReplicationClassObj.DeepCopy(), mockVolumeReplicationClassObj.DeepCopy())

			_, err := r.Reconcile(context.TODO(), reconcile.Request{
				NamespacedName: types.NamespacedName{Namespace: vgr.Namespace, Name: vgr.Name},
			})
			assert.ErrorIs(t, err, errVGRContentNotBound)

			// The status only names the VGRContent from the spec, not the
			// VGR in the other namespace that it belongs to.
			gotVGR := &replicationv1alpha1.VolumeGroupReplication{}
			assert.NoError(t, r.Get(context.TODO(), types.NamespacedName{Namespace: vgr.Namespace, Name: vgr.Name}, gotVGR))
			assert.Contains(t, gotVGR.Status.Message, victimVGRContent)
			assert.NotContains(t, gotVGR.Status.Message, victimNamespace)

			// The VGRContent of the other VGR is left untouched.
			got := &replicationv1alpha1.VolumeGroupReplicationContent{}
			assert.NoError(t, r.Get(context.TODO(), types.NamespacedName{Name: victimVGRContent}, got))
			assert.Equal(t, tt.content.Spec, got.Spec)
			assert.Equal(t, tt.content.Annotations, got.Annotations)

			// No VolumeReplication is created for the group of the other VGR.
			vrs := &replicationv1alpha1.VolumeReplicationList{}
			assert.NoError(t, r.List(context.TODO(), vrs))
			assert.Empty(t, vrs.Items)
		})
	}
}

func TestDeletingVGRDoesNotDeleteVGRContentOfAnotherVGR(t *testing.T) {
	t.Parallel()

	vgr := newAttackerVGR()
	vgr.Finalizers = []string{vgrReplicationFinalizer}
	vgr.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	r := createFakeVolumeGroupReplicationReconciler(t, vgr, newVictimVGRContent(),
		mockVolumeGroupReplicationClassObj.DeepCopy(), mockVolumeReplicationClassObj.DeepCopy())

	_, err := r.Reconcile(context.TODO(), reconcile.Request{
		NamespacedName: types.NamespacedName{Namespace: vgr.Namespace, Name: vgr.Name},
	})
	assert.NoError(t, err)

	got := &replicationv1alpha1.VolumeGroupReplicationContent{}
	assert.NoError(t, r.Get(context.TODO(), types.NamespacedName{Name: victimVGRContent}, got))
	assert.True(t, got.DeletionTimestamp.IsZero())
}

func TestDeletingVGRDeletesItsVGRContent(t *testing.T) {
	t.Parallel()

	vgr := mockVolumeGroupReplicationObj.DeepCopy()
	vgr.Spec.VolumeGroupReplicationContentName = "vgrcontent-testname"
	vgr.Finalizers = []string{vgrReplicationFinalizer}
	vgr.DeletionTimestamp = &metav1.Time{Time: time.Now()}
	content := newVictimVGRContent()
	content.Name = vgr.Spec.VolumeGroupReplicationContentName
	content.Annotations[volumeGroupReplicationRef] = vgr.Namespace + "/" + vgr.Name
	content.Spec.VolumeGroupReplicationRef.Name = vgr.Name
	content.Spec.VolumeGroupReplicationRef.Namespace = vgr.Namespace
	r := createFakeVolumeGroupReplicationReconciler(t, vgr, content,
		mockVolumeGroupReplicationClassObj.DeepCopy(), mockVolumeReplicationClassObj.DeepCopy())

	_, err := r.Reconcile(context.TODO(), reconcile.Request{
		NamespacedName: types.NamespacedName{Namespace: vgr.Namespace, Name: vgr.Name},
	})
	assert.NoError(t, err)

	got := &replicationv1alpha1.VolumeGroupReplicationContent{}
	err = r.Get(context.TODO(), types.NamespacedName{Name: content.Name}, got)
	assert.Error(t, err, "the VGRContent of the VGR should be deleted")
}

func TestVRDoesNotUseVGRContentOfAnotherVGR(t *testing.T) {
	t.Parallel()

	// The VGR was never bound to the VGRContent, but a VR that refers to
	// the VGR must not use the group of the other VGR either.
	vgr := newAttackerVGR()
	r := createFakeVolumeReplicationReconciler(t, vgr, newVictimVGRContent())

	gotVGR, gotContent, err := r.getVolumeGroupReplicationDataSource(logr.Discard(),
		types.NamespacedName{Namespace: vgr.Namespace, Name: vgr.Name})
	assert.ErrorIs(t, err, errVGRContentNotBound)
	assert.NotContains(t, err.Error(), victimNamespace, "the error is reported in the status of the VR")
	assert.NotNil(t, gotVGR, "the VGR is returned to clean up its annotation on deletion")
	assert.Nil(t, gotContent)

	// The VGRContent of the VGR itself is used.
	content := newVictimVGRContent()
	content.Spec.VolumeGroupReplicationRef.Name = vgr.Name
	content.Spec.VolumeGroupReplicationRef.Namespace = vgr.Namespace
	content.Annotations[volumeGroupReplicationRef] = vgr.Namespace + "/" + vgr.Name
	r = createFakeVolumeReplicationReconciler(t, vgr, content)
	_, gotContent, err = r.getVolumeGroupReplicationDataSource(logr.Discard(),
		types.NamespacedName{Namespace: vgr.Namespace, Name: vgr.Name})
	assert.NoError(t, err)
	assert.NotNil(t, gotContent)
}
