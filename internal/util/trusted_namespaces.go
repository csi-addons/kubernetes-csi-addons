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
	"fmt"
	"os"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// TrustedNamespacesEnv is the environment variable that lists, comma
// separated, the namespaces in addition to the controller namespace in which
// CSIAddonsNode objects are accepted.
//
// It is read from the environment rather than from a flag or the
// csi-addons-config ConfigMap so that it can be set without editing the
// deployment manifests, e.g. through the spec.config.env field of an OLM
// Subscription.
const TrustedNamespacesEnv = "CSIADDONS_TRUSTED_NAMESPACES"

// TrustedNamespaces is the immutable set of namespaces in which the
// controller accepts CSIAddonsNode objects. A CSIAddonsNode makes the
// controller connect, with its own credentials, to the sidecar endpoint the
// object refers to, so it must only be honored when it was created by a
// trusted CSI driver. Every user that may write CSIAddonsNode objects in a
// trusted namespace is trusted.
//
// The set must only be built from the deployment configuration, never from
// the contents of a custom resource.
type TrustedNamespaces struct {
	namespaces []string
}

// NewTrustedNamespaces returns the set of trusted namespaces: the controller
// namespace and the comma separated namespaces in extra. An error is returned
// when the controller namespace is empty or when a namespace is not a valid
// namespace name.
func NewTrustedNamespaces(controllerNamespace, extra string) (*TrustedNamespaces, error) {
	if controllerNamespace == "" {
		return nil, fmt.Errorf("the controller namespace must be set to determine the trusted namespaces")
	}

	namespaces := []string{controllerNamespace}
	for ns := range strings.SplitSeq(extra, ",") {
		if ns = strings.TrimSpace(ns); ns != "" {
			namespaces = append(namespaces, ns)
		}
	}

	for _, ns := range namespaces {
		if errs := validation.IsDNS1123Label(ns); len(errs) != 0 {
			return nil, fmt.Errorf("invalid trusted namespace %q: %s", ns, strings.Join(errs, ", "))
		}
	}

	slices.Sort(namespaces)

	return &TrustedNamespaces{namespaces: slices.Compact(namespaces)}, nil
}

// TrustedNamespacesFromEnv returns the set of trusted namespaces: the
// controller namespace and the namespaces listed in the TrustedNamespacesEnv
// environment variable.
func TrustedNamespacesFromEnv(controllerNamespace string) (*TrustedNamespaces, error) {
	trusted, err := NewTrustedNamespaces(controllerNamespace, os.Getenv(TrustedNamespacesEnv))
	if err != nil {
		return nil, fmt.Errorf("failed to parse the %s environment variable: %w", TrustedNamespacesEnv, err)
	}

	return trusted, nil
}

// Contains returns true if the namespace is trusted. A nil set trusts no
// namespace.
func (t *TrustedNamespaces) Contains(namespace string) bool {
	if t == nil {
		return false
	}
	_, found := slices.BinarySearch(t.namespaces, namespace)

	return found
}

// List returns the sorted trusted namespaces.
func (t *TrustedNamespaces) List() []string {
	if t == nil {
		return nil
	}

	return slices.Clone(t.namespaces)
}
