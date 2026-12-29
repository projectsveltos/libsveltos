/*
Copyright 2026. projectsveltos.io. All rights reserved.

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

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/rand"
	"sigs.k8s.io/controller-runtime/pkg/client"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
)

var _ = Describe("RestrictToAccessibleClusters", func() {
	It("defaults restrictToAccessibleClusters to false in a ClusterSet", func() {
		clusterSet := &libsveltosv1beta1.ClusterSet{
			ObjectMeta: metav1.ObjectMeta{Name: "set-" + rand.String(8)},
			Spec:       libsveltosv1beta1.Spec{MaxReplicas: 1},
		}
		Expect(testEnv.Create(context.TODO(), clusterSet)).To(Succeed())
		defer func() {
			Expect(client.IgnoreNotFound(testEnv.Delete(context.TODO(), clusterSet))).To(Succeed())
		}()

		current := &libsveltosv1beta1.ClusterSet{}
		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())
		Expect(current.Spec.RestrictToAccessibleClusters).To(BeFalse())
	})

	It("keeps restrictToAccessibleClusters when set in a ClusterSet", func() {
		clusterSet := &libsveltosv1beta1.ClusterSet{
			ObjectMeta: metav1.ObjectMeta{Name: "set-" + rand.String(8)},
			Spec:       libsveltosv1beta1.Spec{MaxReplicas: 1, RestrictToAccessibleClusters: true},
		}
		Expect(testEnv.Create(context.TODO(), clusterSet)).To(Succeed())
		defer func() {
			Expect(client.IgnoreNotFound(testEnv.Delete(context.TODO(), clusterSet))).To(Succeed())
		}()

		current := &libsveltosv1beta1.ClusterSet{}
		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKey{Name: clusterSet.Name}, current)).To(Succeed())
		Expect(current.Spec.RestrictToAccessibleClusters).To(BeTrue())
	})

	It("keeps restrictToAccessibleClusters when set in a Set", func() {
		set := &libsveltosv1beta1.Set{
			ObjectMeta: metav1.ObjectMeta{Name: "set-" + rand.String(8), Namespace: metav1.NamespaceDefault},
			Spec:       libsveltosv1beta1.Spec{MaxReplicas: 1, RestrictToAccessibleClusters: true},
		}
		Expect(testEnv.Create(context.TODO(), set)).To(Succeed())
		defer func() {
			Expect(client.IgnoreNotFound(testEnv.Delete(context.TODO(), set))).To(Succeed())
		}()

		current := &libsveltosv1beta1.Set{}
		Expect(testEnv.GetAPIReader().Get(context.TODO(), client.ObjectKeyFromObject(set), current)).To(Succeed())
		Expect(current.Spec.RestrictToAccessibleClusters).To(BeTrue())
	})
})
