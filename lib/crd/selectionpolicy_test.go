/*
Copyright 2022. projectsveltos.io. All rights reserved.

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

package crd_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/rand"
	"sigs.k8s.io/controller-runtime/pkg/client"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
)

const consumerKind = "ClusterProfile"

var _ = Describe("SelectionPolicy", func() {
	var clusterSet *libsveltosv1beta1.ClusterSet

	BeforeEach(func() {
		clusterSet = &libsveltosv1beta1.ClusterSet{
			ObjectMeta: metav1.ObjectMeta{Name: "set-" + rand.String(8)},
			Spec:       libsveltosv1beta1.Spec{MaxReplicas: 1},
		}
	})

	AfterEach(func() {
		Expect(client.IgnoreNotFound(testEnv.Delete(context.TODO(), clusterSet))).To(Succeed())
	})

	It("defaults selectionPolicy to Pack", func() {
		Expect(testEnv.Create(context.TODO(), clusterSet)).To(Succeed())

		current := &libsveltosv1beta1.ClusterSet{}
		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())
		Expect(current.Spec.SelectionPolicy).To(Equal(libsveltosv1beta1.SelectionPolicyPack))
	})

	It("rejects an unknown selectionPolicy", func() {
		clusterSet.Spec.SelectionPolicy = libsveltosv1beta1.SelectionPolicy("Random")
		Expect(testEnv.Create(context.TODO(), clusterSet)).ToNot(Succeed())
	})

	It("does not allow changing the default Pack to Spread", func() {
		Expect(testEnv.Create(context.TODO(), clusterSet)).To(Succeed())

		current := &libsveltosv1beta1.ClusterSet{}
		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())
		current.Spec.SelectionPolicy = libsveltosv1beta1.SelectionPolicySpread
		err := testEnv.Update(context.TODO(), current)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("selectionPolicy is immutable"))
	})

	It("does not allow changing Spread to Pack, but allows changing maxReplicas", func() {
		clusterSet.Spec.SelectionPolicy = libsveltosv1beta1.SelectionPolicySpread
		Expect(testEnv.Create(context.TODO(), clusterSet)).To(Succeed())

		current := &libsveltosv1beta1.ClusterSet{}
		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())

		current.Spec.MaxReplicas = 3
		Expect(testEnv.Update(context.TODO(), current)).To(Succeed())

		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())
		current.Spec.SelectionPolicy = libsveltosv1beta1.SelectionPolicyPack
		err := testEnv.Update(context.TODO(), current)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("selectionPolicy is immutable"))
	})

	It("stores consumerAssignments in the status, keeping an empty entry distinct from a missing one", func() {
		clusterSet.Spec.SelectionPolicy = libsveltosv1beta1.SelectionPolicySpread
		Expect(testEnv.Create(context.TODO(), clusterSet)).To(Succeed())

		current := &libsveltosv1beta1.ClusterSet{}
		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())

		cluster := corev1.ObjectReference{
			Kind: "SveltosCluster", APIVersion: libsveltosv1beta1.GroupVersion.String(),
			Namespace: "default", Name: "cluster1",
		}
		current.Status.ConsumerAssignments = []libsveltosv1beta1.ConsumerAssignment{
			{Kind: consumerKind, Name: "with-cluster", ClusterRefs: []corev1.ObjectReference{cluster}},
			{Kind: consumerKind, Name: "without-cluster"},
		}
		Expect(testEnv.Status().Update(context.TODO(), current)).To(Succeed())

		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())
		Expect(current.Status.ConsumerAssignments).To(HaveLen(2))
		Expect(current.Status.ConsumerAssignments[0].ClusterRefs).To(HaveLen(1))
		Expect(current.Status.ConsumerAssignments[1].Name).To(Equal("without-cluster"))
		Expect(current.Status.ConsumerAssignments[1].ClusterRefs).To(BeEmpty())
	})
})
