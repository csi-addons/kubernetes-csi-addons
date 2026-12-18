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
	"errors"
	"fmt"

	replicationv1alpha1 "github.com/csi-addons/kubernetes-csi-addons/api/replication.storage/v1alpha1"
)

// errVGRContentNotBound is returned when a VolumeGroupReplicationContent is
// bound to, or claimed by, another VolumeGroupReplication.
var errVGRContentNotBound = errors.New("it belongs to another VolumeGroupReplication")

// The VolumeGroupReplicationContent is cluster scoped, while the
// VolumeGroupReplication that refers to it by name is namespaced. Users that
// may write VolumeGroupReplication objects in one namespace must not be able
// to use the VolumeGroupReplicationContent of a VolumeGroupReplication in
// another namespace by naming it in spec.volumeGroupReplicationContentName.
//
// A VolumeGroupReplicationContent refers to the VolumeGroupReplication it is
// bound to in spec.volumeGroupReplicationRef and in the volumeGroupReplicationRef
// annotation, both are set when it is bound.

// vgrContentRefersTo returns true if the VolumeGroupReplicationContent is
// bound to the VolumeGroupReplication, or if it is not bound and its
// volumeGroupReplicationRef annotation refers to the VolumeGroupReplication.
func vgrContentRefersTo(
	vgrContent *replicationv1alpha1.VolumeGroupReplicationContent,
	vgr *replicationv1alpha1.VolumeGroupReplication) bool {
	ref := vgrContent.Spec.VolumeGroupReplicationRef
	if ref != nil {
		return ref.Namespace == vgr.Namespace && ref.Name == vgr.Name
	}

	return vgrContent.Annotations[volumeGroupReplicationRef] == vgr.Namespace+"/"+vgr.Name
}

// vgrContentOwner returns the namespace/name of the VolumeGroupReplication
// that the VolumeGroupReplicationContent is bound to or claimed by, or an
// empty string when it is neither.
func vgrContentOwner(vgrContent *replicationv1alpha1.VolumeGroupReplicationContent) string {
	if ref := vgrContent.Spec.VolumeGroupReplicationRef; ref != nil {
		return ref.Namespace + "/" + ref.Name
	}

	return vgrContent.Annotations[volumeGroupReplicationRef]
}

// checkVGRContentBinding returns an error that wraps errVGRContentNotBound
// when the VolumeGroupReplication may not use the VolumeGroupReplicationContent.
//
// It may be used when it refers to the VolumeGroupReplication, or when it is
// not bound and does not refer to any VolumeGroupReplication, like a
// VolumeGroupReplicationContent that was created by an administrator.
func checkVGRContentBinding(
	vgrContent *replicationv1alpha1.VolumeGroupReplicationContent,
	vgr *replicationv1alpha1.VolumeGroupReplication) error {
	if vgrContentRefersTo(vgrContent, vgr) || vgrContentOwner(vgrContent) == "" {
		return nil
	}

	return fmt.Errorf("cannot use VolumeGroupReplicationContent %q: %w", vgrContent.Name, errVGRContentNotBound)
}
