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

package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewTrustedNamespaces(t *testing.T) {
	tests := []struct {
		name                string
		controllerNamespace string
		extra               string
		want                []string
		wantErr             bool
	}{
		{
			name:                "controller namespace only",
			controllerNamespace: "csi-addons-system",
			want:                []string{"csi-addons-system"},
		},
		{
			name:                "extra namespaces are trimmed, sorted and deduplicated",
			controllerNamespace: "openshift-storage",
			extra:               " rook-ceph,, openshift-storage ,ceph-csi-operator-system,rook-ceph",
			want:                []string{"ceph-csi-operator-system", "openshift-storage", "rook-ceph"},
		},
		{
			name:    "empty controller namespace",
			extra:   "rook-ceph",
			wantErr: true,
		},
		{
			name:                "wildcard is not a namespace",
			controllerNamespace: "csi-addons-system",
			extra:               "*",
			wantErr:             true,
		},
		{
			name:                "invalid namespace name",
			controllerNamespace: "csi-addons-system",
			extra:               "rook-ceph,Not_A_Namespace",
			wantErr:             true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewTrustedNamespaces(tt.controllerNamespace, tt.extra)
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, got)

				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got.List())
		})
	}
}

func TestTrustedNamespacesContains(t *testing.T) {
	trusted, err := NewTrustedNamespaces("openshift-storage", "rook-ceph")
	assert.NoError(t, err)

	assert.True(t, trusted.Contains("openshift-storage"))
	assert.True(t, trusted.Contains("rook-ceph"))
	assert.False(t, trusted.Contains("tenant"))
	assert.False(t, trusted.Contains("rook"))
	assert.False(t, trusted.Contains(""))

	// A nil set trusts nothing, so a missing configuration fails closed.
	var unset *TrustedNamespaces
	assert.False(t, unset.Contains("openshift-storage"))
	assert.Nil(t, unset.List())
}

func TestTrustedNamespacesFromEnv(t *testing.T) {
	t.Setenv(TrustedNamespacesEnv, "rook-ceph")
	trusted, err := TrustedNamespacesFromEnv("csi-addons-system")
	assert.NoError(t, err)
	assert.Equal(t, []string{"csi-addons-system", "rook-ceph"}, trusted.List())

	t.Setenv(TrustedNamespacesEnv, "rook-ceph,*")
	_, err = TrustedNamespacesFromEnv("csi-addons-system")
	assert.ErrorContains(t, err, TrustedNamespacesEnv)
}
