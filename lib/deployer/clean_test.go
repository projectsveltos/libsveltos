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

package deployer_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2/textlogger"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/deployer"
)

var _ = Describe("Clean utils", func() {
	It("handleResourceDelete leaves policies on Cluster when mode is LeavePolicies", func() {
		randomKey := randomString()
		randomValue := randomString()
		depl := &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: randomString(),
				Name:      randomString(),
				Annotations: map[string]string{
					deployer.ReferenceKindAnnotation:      randomString(),
					deployer.ReferenceNameAnnotation:      randomString(),
					deployer.ReferenceNamespaceAnnotation: randomString(),
					randomKey:                             randomValue,
				},
				Labels: map[string]string{
					randomKey: randomValue,
				},
			},
		}
		Expect(addTypeInformationToObject(scheme, depl)).To(Succeed())

		initObjects := []client.Object{depl}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		leavePolicies := true
		Expect(deployer.HandleResourceDelete(ctx, c, depl, leavePolicies,
			textlogger.NewLogger(textlogger.NewConfig()))).To(Succeed())

		currentDepl := &appsv1.Deployment{}
		Expect(c.Get(context.TODO(), types.NamespacedName{Namespace: depl.Namespace, Name: depl.Name}, currentDepl)).To(Succeed())
		Expect(len(currentDepl.Annotations)).To(Equal(1))
		v, ok := currentDepl.Annotations[randomKey]
		Expect(ok).To(BeTrue())
		Expect(v).To(Equal(randomValue))
		Expect(len(currentDepl.Labels)).To(Equal(1))
		v, ok = currentDepl.Labels[randomKey]
		Expect(ok).To(BeTrue())
		Expect(v).To(Equal(randomValue))
	})

	It("handleResourceDelete removes policies from Cluster when mode is not set to leave policies", func() {
		randomKey := randomString()
		randomValue := randomString()
		depl := &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: randomString(),
				Name:      randomString(),
				Annotations: map[string]string{
					deployer.ReferenceKindAnnotation:      randomString(),
					deployer.ReferenceNameAnnotation:      randomString(),
					deployer.ReferenceNamespaceAnnotation: randomString(),
					randomKey:                             randomValue,
				},
			},
		}
		Expect(addTypeInformationToObject(scheme, depl)).To(Succeed())

		initObjects := []client.Object{depl}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		leavePolicies := false
		Expect(deployer.HandleResourceDelete(ctx, c, depl, leavePolicies,
			textlogger.NewLogger(textlogger.NewConfig()))).To(Succeed())

		currentDepl := &appsv1.Deployment{}
		err := c.Get(context.TODO(), types.NamespacedName{Namespace: depl.Namespace, Name: depl.Name}, currentDepl)
		Expect(err).ToNot(BeNil())
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
	})

	It("UndeployStaleResource leaves a resource controlled by another object", func() {
		profile := &unstructured.Unstructured{}
		profile.SetAPIVersion("config.projectsveltos.io/v1beta1")
		profile.SetKind("Profile")
		profile.SetName(randomString())

		namespace := randomString()
		stale := func(owners ...metav1.OwnerReference) *corev1.Service {
			return &corev1.Service{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:       namespace,
					Name:            randomString(),
					OwnerReferences: owners,
					Annotations: map[string]string{
						deployer.ReferenceKindAnnotation:      randomString(),
						deployer.ReferenceNameAnnotation:      randomString(),
						deployer.ReferenceNamespaceAnnotation: randomString(),
						deployer.OwnerKind:                    profile.GetKind(),
						deployer.OwnerName:                    profile.GetName(),
					},
				},
			}
		}
		owner := metav1.OwnerReference{APIVersion: "rabbitmq.com/v1beta1", Kind: "RabbitmqCluster",
			Name: randomString(), UID: types.UID(randomString())}
		controller := owner
		isController := true
		controller.Controller = &isController

		deployed := stale()
		owned := stale(owner)
		controlled := stale(controller)
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(deployed, owned, controlled).Build()

		for _, svc := range []*corev1.Service{deployed, owned, controlled} {
			Expect(addTypeInformationToObject(scheme, svc)).To(Succeed())
			content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(svc)
			Expect(err).To(BeNil())

			_, err = deployer.UndeployStaleResource(context.TODO(), "", "", c, profile, false, false,
				unstructured.Unstructured{Object: content}, map[string]libsveltosv1beta1.Resource{},
				textlogger.NewLogger(textlogger.NewConfig()))
			Expect(err).To(BeNil())
		}

		current := &corev1.ServiceList{}
		Expect(c.List(context.TODO(), current, client.InNamespace(namespace))).To(Succeed())
		Expect(len(current.Items)).To(Equal(1))
		Expect(current.Items[0].Name).To(Equal(controlled.Name))
	})

	It("canDelete returns false when ClusterProfile is not referencing the policies anymore", func() {
		depl := &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: randomString(),
				Name:      randomString(),
			},
		}
		Expect(addTypeInformationToObject(scheme, depl)).To(Succeed())

		Expect(deployer.CanDelete(depl, map[string]libsveltosv1beta1.Resource{})).To(BeTrue())

		name := deployer.GetPolicyInfo(&libsveltosv1beta1.Resource{
			Kind:      depl.GetObjectKind().GroupVersionKind().Kind,
			Group:     depl.GetObjectKind().GroupVersionKind().Group,
			Name:      depl.GetName(),
			Namespace: depl.GetNamespace(),
		})
		Expect(deployer.CanDelete(depl, map[string]libsveltosv1beta1.Resource{name: {}})).To(BeFalse())
	})
})
