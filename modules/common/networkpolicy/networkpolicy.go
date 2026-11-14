/*
Copyright 2026 Red Hat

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

// Package networkpolicy provides utilities for managing Kubernetes NetworkPolicy resources
package networkpolicy

import (
	"context"
	"fmt"
	"slices"

	"github.com/openstack-k8s-operators/lib-common/modules/common/helper"
	"github.com/openstack-k8s-operators/lib-common/modules/common/util"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8s_errors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// normalizedPolicyTypes returns n.PolicyTypes if explicitly set, otherwise
// computes the same default the Kubernetes API server itself applies when
// PolicyTypes is omitted: Ingress is always included, and Egress is added
// only when Egress rules are present. Normalizing here keeps the value we
// send explicit and stable, so CreateOrPatch never fights the API server's
// own defaulting (which would otherwise turn an omitted PolicyTypes into a
// persisted non-nil value, that this mutator would then overwrite back to
// nil on every subsequent reconcile, producing a perpetual no-op Patch).
func (n *NetworkPolicy) normalizedPolicyTypes() []networkingv1.PolicyType {
	if len(n.PolicyTypes) > 0 {
		return n.PolicyTypes
	}
	policyTypes := []networkingv1.PolicyType{networkingv1.PolicyTypeIngress}
	if len(n.Egress) > 0 {
		policyTypes = append(policyTypes, networkingv1.PolicyTypeEgress)
	}
	return policyTypes
}

// normalizedPorts returns a copy of ports with a nil Protocol defaulted to
// TCP, mirroring the Kubernetes API server's own defaulting. A nil slice is
// preserved as nil, and the input slice is left untouched.
func normalizedPorts(ports []networkingv1.NetworkPolicyPort) []networkingv1.NetworkPolicyPort {
	normalizedPorts := slices.Clone(ports)
	for i := range normalizedPorts {
		if normalizedPorts[i].Protocol == nil {
			normalizedPorts[i].Protocol = ProtocolPtr(corev1.ProtocolTCP)
		}
	}
	return normalizedPorts
}

// normalizedIngress returns a copy of the NetworkPolicy's ingress rules with
// a nil Protocol on any port defaulted to TCP - the same default the
// Kubernetes API server applies. Working on a copy (and preserving nil
// slices) leaves the receiver unchanged, while sending an explicit value
// keeps CreateOrPatch stable: without it the API server would persist the
// defaulted TCP, and the mutator would write nil back on every reconcile,
// producing a perpetual no-op Patch.
func (n *NetworkPolicy) normalizedIngress() []networkingv1.NetworkPolicyIngressRule {
	normalizedIngress := slices.Clone(n.Ingress)
	for i := range normalizedIngress {
		normalizedIngress[i].Ports = normalizedPorts(normalizedIngress[i].Ports)
	}
	return normalizedIngress
}

// normalizedEgress returns a copy of the NetworkPolicy's egress rules with a
// nil Protocol on any port defaulted to TCP, with the same copy/no-mutation
// semantics as normalizedIngress.
func (n *NetworkPolicy) normalizedEgress() []networkingv1.NetworkPolicyEgressRule {
	normalizedEgress := slices.Clone(n.Egress)
	for i := range normalizedEgress {
		normalizedEgress[i].Ports = normalizedPorts(normalizedEgress[i].Ports)
	}
	return normalizedEgress
}

// CreateOrPatch - creates or patches a NetworkPolicy, reconciles after Xs if
// object won't exist.
func (n *NetworkPolicy) CreateOrPatch(
	ctx context.Context,
	h *helper.Helper,
) (ctrl.Result, error) {
	networkPolicy := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      n.Name,
			Namespace: n.Namespace,
		},
	}

	op, err := controllerutil.CreateOrPatch(ctx, h.GetClient(), networkPolicy, func() error {
		networkPolicy.Labels = util.MergeStringMaps(n.Labels, networkPolicy.Labels)
		networkPolicy.Annotations = util.MergeStringMaps(n.Annotations, networkPolicy.Annotations)

		networkPolicy.Spec = networkingv1.NetworkPolicySpec{
			PodSelector: n.PodSelector,
			PolicyTypes: n.normalizedPolicyTypes(),
			Ingress:     n.normalizedIngress(),
			Egress:      n.normalizedEgress(),
		}

		return controllerutil.SetControllerReference(h.GetBeforeObject(), networkPolicy, h.GetScheme())
	})
	if err != nil {
		if k8s_errors.IsNotFound(err) {
			h.GetLogger().Info(fmt.Sprintf("NetworkPolicy %s not found, reconcile in %s", n.Name, n.Timeout))
			return ctrl.Result{RequeueAfter: n.Timeout}, nil
		}
		return ctrl.Result{}, err
	}
	if op != controllerutil.OperationResultNone {
		h.GetLogger().Info(fmt.Sprintf("NetworkPolicy %s - %s", n.Name, op))
	}

	return ctrl.Result{}, nil
}

// Delete - delete a NetworkPolicy.
func (n *NetworkPolicy) Delete(
	ctx context.Context,
	h *helper.Helper,
) error {
	networkPolicy := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      n.Name,
			Namespace: n.Namespace,
		},
	}
	err := h.GetClient().Delete(ctx, networkPolicy)
	if err != nil && !k8s_errors.IsNotFound(err) {
		return fmt.Errorf("error deleting NetworkPolicy %s: %w", n.Name, err)
	}
	return nil
}
