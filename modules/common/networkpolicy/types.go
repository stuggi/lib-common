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

package networkpolicy

import (
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// NetworkPolicy -
type NetworkPolicy struct {
	Name        string
	Namespace   string
	Labels      map[string]string
	Annotations map[string]string
	PodSelector metav1.LabelSelector
	PolicyTypes []networkingv1.PolicyType
	Ingress     []networkingv1.NetworkPolicyIngressRule
	Egress      []networkingv1.NetworkPolicyEgressRule
	Timeout     time.Duration
}

// ProtocolPtr returns a pointer to p, for inline use in NetworkPolicyPort literals.
func ProtocolPtr(p corev1.Protocol) *corev1.Protocol { return &p }

// PortPtr returns a pointer to an IntOrString wrapping port, for inline use
// in NetworkPolicyPort literals.
func PortPtr(port int32) *intstr.IntOrString {
	p := intstr.FromInt32(port)
	return &p
}
