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

	"github.com/openstack-k8s-operators/lib-common/modules/common/helper"
	"github.com/openstack-k8s-operators/lib-common/modules/common/util"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8s_errors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// normalizePorts defaults a nil Protocol to TCP, the same default the
// Kubernetes API server applies.
func normalizePorts(ports []networkingv1.NetworkPolicyPort) {
	for i := range ports {
		if ports[i].Protocol == nil {
			ports[i].Protocol = ptr.To(corev1.ProtocolTCP)
		}
	}
}

// normalizeSpec applies the defaults the Kubernetes API server itself applies
// when PolicyTypes is omitted (Ingress always, Egress only when Egress rules
// are present) and when a port's Protocol is nil (TCP). Sending the explicit
// values keeps CreateOrPatch stable: without them the API server would persist
// the defaults, and this mutator would write the unset values back on every
// reconcile, producing a perpetual no-op Patch. The passed spec must already
// be a copy owned by the caller.
func normalizeSpec(spec *networkingv1.NetworkPolicySpec) {
	if len(spec.PolicyTypes) == 0 {
		spec.PolicyTypes = []networkingv1.PolicyType{networkingv1.PolicyTypeIngress}
		if len(spec.Egress) > 0 {
			spec.PolicyTypes = append(spec.PolicyTypes, networkingv1.PolicyTypeEgress)
		}
	}
	for i := range spec.Ingress {
		normalizePorts(spec.Ingress[i].Ports)
	}
	for i := range spec.Egress {
		normalizePorts(spec.Egress[i].Ports)
	}
}

// CreateOrPatch - creates or patches a NetworkPolicy, reconciles after Xs if
// object won't exist.
func (n *NetworkPolicy) CreateOrPatch(
	ctx context.Context,
	h *helper.Helper,
) (ctrl.Result, error) {
	networkPolicy := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      n.networkPolicy.Name,
			Namespace: n.networkPolicy.Namespace,
		},
	}

	op, err := controllerutil.CreateOrPatch(ctx, h.GetClient(), networkPolicy, func() error {
		networkPolicy.Labels = util.MergeStringMaps(n.networkPolicy.Labels, networkPolicy.Labels)
		networkPolicy.Annotations = util.MergeStringMaps(n.networkPolicy.Annotations, networkPolicy.Annotations)

		// operate on a copy, leaving the desired object untouched
		networkPolicy.Spec = *n.networkPolicy.Spec.DeepCopy()
		normalizeSpec(&networkPolicy.Spec)

		return controllerutil.SetControllerReference(h.GetBeforeObject(), networkPolicy, h.GetScheme())
	})
	if err != nil {
		if k8s_errors.IsNotFound(err) {
			h.GetLogger().Info(fmt.Sprintf("NetworkPolicy %s not found, reconcile in %s", networkPolicy.Name, n.timeout))
			return ctrl.Result{RequeueAfter: n.timeout}, nil
		}
		return ctrl.Result{}, err
	}
	if op != controllerutil.OperationResultNone {
		h.GetLogger().Info(fmt.Sprintf("NetworkPolicy %s - %s", networkPolicy.Name, op))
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
			Name:      n.networkPolicy.Name,
			Namespace: n.networkPolicy.Namespace,
		},
	}
	err := h.GetClient().Delete(ctx, networkPolicy)
	if err != nil && !k8s_errors.IsNotFound(err) {
		return fmt.Errorf("error deleting NetworkPolicy %s/%s: %w", n.networkPolicy.Namespace, n.networkPolicy.Name, err)
	}
	return nil
}
