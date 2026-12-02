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
	"context"
	"errors"
	"testing"
	"time"

	. "github.com/onsi/gomega" // nolint:revive
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	k8s_errors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/openstack-k8s-operators/lib-common/modules/common/helper"
)

var timeout = 5 * time.Second

func TestNormalizeSpec(t *testing.T) {
	tests := []struct {
		name string
		spec networkingv1.NetworkPolicySpec
		want []networkingv1.PolicyType
	}{
		{
			name: "explicit PolicyTypes is returned unchanged",
			spec: networkingv1.NetworkPolicySpec{
				PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
				Ingress:     []networkingv1.NetworkPolicyIngressRule{{}},
			},
			want: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
		},
		{
			name: "omitted PolicyTypes with no rules defaults to Ingress",
			spec: networkingv1.NetworkPolicySpec{},
			want: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
		},
		{
			name: "omitted PolicyTypes with only Ingress rules defaults to Ingress",
			spec: networkingv1.NetworkPolicySpec{
				Ingress: []networkingv1.NetworkPolicyIngressRule{{}},
			},
			want: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
		},
		{
			name: "omitted PolicyTypes with Egress rules defaults to Ingress and Egress",
			spec: networkingv1.NetworkPolicySpec{
				Egress: []networkingv1.NetworkPolicyEgressRule{{}},
			},
			want: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			normalizeSpec(&tt.spec)
			g.Expect(tt.spec.PolicyTypes).To(Equal(tt.want))
		})
	}

	t.Run("nil rule and port slices stay nil", func(t *testing.T) {
		g := NewWithT(t)

		spec := networkingv1.NetworkPolicySpec{}
		normalizeSpec(&spec)
		g.Expect(spec.Ingress).To(BeNil())
		g.Expect(spec.Egress).To(BeNil())

		spec = networkingv1.NetworkPolicySpec{
			Ingress: []networkingv1.NetworkPolicyIngressRule{{}},
			Egress:  []networkingv1.NetworkPolicyEgressRule{{}},
		}
		normalizeSpec(&spec)
		g.Expect(spec.Ingress[0].Ports).To(BeNil())
		g.Expect(spec.Egress[0].Ports).To(BeNil())
	})

	t.Run("nil protocol defaults to TCP in ingress and egress", func(t *testing.T) {
		g := NewWithT(t)

		spec := networkingv1.NetworkPolicySpec{
			Ingress: []networkingv1.NetworkPolicyIngressRule{
				{Ports: []networkingv1.NetworkPolicyPort{{Port: ptr.To(intstr.FromInt32(9292))}}},
			},
			Egress: []networkingv1.NetworkPolicyEgressRule{
				{Ports: []networkingv1.NetworkPolicyPort{{Port: ptr.To(intstr.FromInt32(5000))}}},
			},
		}
		normalizeSpec(&spec)

		g.Expect(spec.Ingress[0].Ports[0].Protocol).ToNot(BeNil())
		g.Expect(*spec.Ingress[0].Ports[0].Protocol).To(Equal(corev1.ProtocolTCP))
		g.Expect(spec.Egress[0].Ports[0].Protocol).ToNot(BeNil())
		g.Expect(*spec.Egress[0].Ports[0].Protocol).To(Equal(corev1.ProtocolTCP))
	})

	t.Run("explicit protocols are preserved", func(t *testing.T) {
		g := NewWithT(t)

		spec := networkingv1.NetworkPolicySpec{
			Ingress: []networkingv1.NetworkPolicyIngressRule{
				{Ports: []networkingv1.NetworkPolicyPort{{Protocol: ptr.To(corev1.ProtocolUDP), Port: ptr.To(intstr.FromInt32(53))}}},
			},
			Egress: []networkingv1.NetworkPolicyEgressRule{
				{Ports: []networkingv1.NetworkPolicyPort{{Protocol: ptr.To(corev1.ProtocolUDP), Port: ptr.To(intstr.FromInt32(53))}}},
			},
		}
		normalizeSpec(&spec)

		g.Expect(*spec.Ingress[0].Ports[0].Protocol).To(Equal(corev1.ProtocolUDP))
		g.Expect(*spec.Egress[0].Ports[0].Protocol).To(Equal(corev1.ProtocolUDP))
	})
}

func TestNetworkPolicyCreateOrPatch(t *testing.T) {
	g := NewWithT(t)
	ctx := context.Background()
	owner := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "owner", Namespace: "namespace", UID: "owner-uid"}}

	client := fake.NewClientBuilder().WithScheme(scheme.Scheme).Build()
	h, err := helper.NewHelper(owner, client, nil, scheme.Scheme, ctrl.Log)
	g.Expect(err).NotTo(HaveOccurred())

	desired := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "foo",
			Namespace: "namespace",
			Labels:    map[string]string{"foo": "bar"},
		},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{
				MatchLabels: map[string]string{"service": "servicename"},
			},
			// PolicyTypes and Protocol deliberately omitted: CreateOrPatch
			// must apply the API-server defaults before writing the spec.
			Ingress: []networkingv1.NetworkPolicyIngressRule{
				{
					From: []networkingv1.NetworkPolicyPeer{
						{PodSelector: &metav1.LabelSelector{}},
					},
					Ports: []networkingv1.NetworkPolicyPort{
						{Port: ptr.To(intstr.FromInt32(9292))},
					},
				},
			},
		},
	}
	np := NewNetworkPolicy(desired, timeout)

	// create network policy
	_, err = np.CreateOrPatch(ctx, h)
	g.Expect(err).NotTo(HaveOccurred())

	created := &networkingv1.NetworkPolicy{}
	g.Expect(client.Get(ctx, types.NamespacedName{Name: "foo", Namespace: "namespace"}, created)).To(Succeed())
	g.Expect(created.Labels).To(Equal(map[string]string{"foo": "bar"}))
	g.Expect(created.Spec.PodSelector.MatchLabels).To(Equal(map[string]string{"service": "servicename"}))
	g.Expect(created.Spec.PolicyTypes).To(Equal([]networkingv1.PolicyType{networkingv1.PolicyTypeIngress}))
	g.Expect(created.Spec.Ingress).To(HaveLen(1))
	g.Expect(created.Spec.Ingress[0].Ports).To(HaveLen(1))
	g.Expect(created.Spec.Ingress[0].Ports[0].Protocol).ToNot(BeNil())
	g.Expect(*created.Spec.Ingress[0].Ports[0].Protocol).To(Equal(corev1.ProtocolTCP))
	// normalizing must not mutate the caller's desired object
	g.Expect(desired.Spec.Ingress[0].Ports[0].Protocol).To(BeNil())
	g.Expect(created.OwnerReferences).To(HaveLen(1))
	g.Expect(created.OwnerReferences[0].Name).To(Equal("owner"))

	// reapplying an unchanged desired object must not patch
	_, err = np.CreateOrPatch(ctx, h)
	g.Expect(err).NotTo(HaveOccurred())

	noop := &networkingv1.NetworkPolicy{}
	g.Expect(client.Get(ctx, types.NamespacedName{Name: "foo", Namespace: "namespace"}, noop)).To(Succeed())
	g.Expect(noop.ResourceVersion).To(Equal(created.ResourceVersion))
	// the defaults must survive a re-apply, otherwise every reconcile would
	// patch them away
	g.Expect(noop.Spec.PolicyTypes).To(Equal([]networkingv1.PolicyType{networkingv1.PolicyTypeIngress}))
	g.Expect(noop.Spec.Ingress[0].Ports[0].Protocol).To(Equal(ptr.To(corev1.ProtocolTCP)))

	// update: change the PodSelector and reconcile again
	desired.Spec.PodSelector = metav1.LabelSelector{
		MatchLabels: map[string]string{"service": "servicename", "owner": "ownername"},
	}
	_, err = np.CreateOrPatch(ctx, h)
	g.Expect(err).NotTo(HaveOccurred())

	updated := &networkingv1.NetworkPolicy{}
	g.Expect(client.Get(ctx, types.NamespacedName{Name: "foo", Namespace: "namespace"}, updated)).To(Succeed())
	g.Expect(updated.Spec.PodSelector.MatchLabels).To(Equal(map[string]string{"service": "servicename", "owner": "ownername"}))
}

func TestNetworkPolicyMetadataMerge(t *testing.T) {
	g := NewWithT(t)
	ctx := context.Background()
	owner := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "owner", Namespace: "namespace", UID: "owner-uid"}}

	client := fake.NewClientBuilder().WithScheme(scheme.Scheme).Build()
	h, err := helper.NewHelper(owner, client, nil, scheme.Scheme, ctrl.Log)
	g.Expect(err).NotTo(HaveOccurred())

	// simulate an existing object carrying metadata the desired object
	// does not set
	existing := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "foo",
			Namespace:   "namespace",
			Labels:      map[string]string{"foo": "old", "live": "only"},
			Annotations: map[string]string{"anno": "old", "live": "only"},
		},
	}
	g.Expect(client.Create(ctx, existing)).To(Succeed())

	np := NewNetworkPolicy(&networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "foo",
			Namespace:   "namespace",
			Labels:      map[string]string{"foo": "bar"},
			Annotations: map[string]string{"anno": "new"},
		},
	}, timeout)
	_, err = np.CreateOrPatch(ctx, h)
	g.Expect(err).NotTo(HaveOccurred())

	merged := &networkingv1.NetworkPolicy{}
	g.Expect(client.Get(ctx, types.NamespacedName{Name: "foo", Namespace: "namespace"}, merged)).To(Succeed())
	// desired values win; existing keys the desired object does not set live on
	g.Expect(merged.Labels).To(Equal(map[string]string{"foo": "bar", "live": "only"}))
	g.Expect(merged.Annotations).To(Equal(map[string]string{"anno": "new", "live": "only"}))
}

func TestNetworkPolicyErrors(t *testing.T) {
	ctx := context.Background()
	owner := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "owner", Namespace: "namespace", UID: "owner-uid"}}

	newHelper := func(t *testing.T, funcs interceptor.Funcs) *helper.Helper {
		t.Helper()
		g := NewWithT(t)
		c := fake.NewClientBuilder().WithScheme(scheme.Scheme).WithInterceptorFuncs(funcs).Build()
		h, err := helper.NewHelper(owner, c, nil, scheme.Scheme, ctrl.Log)
		g.Expect(err).NotTo(HaveOccurred())
		return h
	}

	desired := func() *networkingv1.NetworkPolicy {
		return &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: "foo", Namespace: "namespace"}}
	}

	t.Run("NotFound while creating requeues after the timeout", func(t *testing.T) {
		g := NewWithT(t)
		h := newHelper(t, interceptor.Funcs{
			Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
				return k8s_errors.NewNotFound(networkingv1.Resource("networkpolicies"), "foo")
			},
		})

		res, err := NewNetworkPolicy(desired(), timeout).CreateOrPatch(ctx, h)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(res.RequeueAfter).To(Equal(timeout))
	})

	t.Run("other create errors are returned", func(t *testing.T) {
		g := NewWithT(t)
		h := newHelper(t, interceptor.Funcs{
			Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
				return errors.New("boom")
			},
		})

		_, err := NewNetworkPolicy(desired(), timeout).CreateOrPatch(ctx, h)
		g.Expect(err).To(MatchError("boom"))
	})

	t.Run("delete error names the object", func(t *testing.T) {
		g := NewWithT(t)
		h := newHelper(t, interceptor.Funcs{
			Delete: func(context.Context, client.WithWatch, client.Object, ...client.DeleteOption) error {
				return errors.New("boom")
			},
		})

		err := NewNetworkPolicy(desired(), timeout).Delete(ctx, h)
		g.Expect(err).To(MatchError(ContainSubstring("namespace/foo")))
	})

	t.Run("delete ignores NotFound", func(t *testing.T) {
		g := NewWithT(t)
		h := newHelper(t, interceptor.Funcs{
			Delete: func(context.Context, client.WithWatch, client.Object, ...client.DeleteOption) error {
				return k8s_errors.NewNotFound(networkingv1.Resource("networkpolicies"), "foo")
			},
		})

		g.Expect(NewNetworkPolicy(desired(), timeout).Delete(ctx, h)).To(Succeed())
	})
}

func TestNetworkPolicyDelete(t *testing.T) {
	g := NewWithT(t)
	ctx := context.Background()
	owner := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "owner", Namespace: "namespace", UID: "owner-uid"}}

	client := fake.NewClientBuilder().WithScheme(scheme.Scheme).Build()
	h, err := helper.NewHelper(owner, client, nil, scheme.Scheme, ctrl.Log)
	g.Expect(err).NotTo(HaveOccurred())

	np := NewNetworkPolicy(&networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "foo",
			Namespace: "namespace",
		},
	}, timeout)
	_, err = np.CreateOrPatch(ctx, h)
	g.Expect(err).NotTo(HaveOccurred())

	g.Expect(np.Delete(ctx, h)).To(Succeed())

	deleted := &networkingv1.NetworkPolicy{}
	err = client.Get(ctx, types.NamespacedName{Name: "foo", Namespace: "namespace"}, deleted)
	g.Expect(k8s_errors.IsNotFound(err)).To(BeTrue())

	// deleting again is idempotent
	g.Expect(np.Delete(ctx, h)).To(Succeed())
}
