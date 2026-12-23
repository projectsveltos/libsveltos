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

package clustercache_test

import (
	"fmt"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/clustercache"
)

var _ = Describe("Namespace cache", func() {
	It("tracks known namespaces per cluster and supports ForgetNamespace and empty namespace", func() {
		cacheMgr := clustercache.GetManager()
		nsA := "ns-a-" + randomString()
		nameA := "cluster-a-" + randomString()
		nameB := "cluster-b-" + randomString()
		defer cacheMgr.RemoveCluster(nsA, nameA, libsveltosv1beta1.ClusterTypeSveltos)
		defer cacheMgr.RemoveCluster(nsA, nameB, libsveltosv1beta1.ClusterTypeSveltos)

		Expect(cacheMgr.IsNamespaceKnown(nsA, nameA, libsveltosv1beta1.ClusterTypeSveltos, "")).To(BeTrue())
		Expect(cacheMgr.IsNamespaceKnown(nsA, nameA, libsveltosv1beta1.ClusterTypeSveltos, "app")).To(BeFalse())

		cacheMgr.MarkNamespaceKnown(nsA, nameA, libsveltosv1beta1.ClusterTypeSveltos, "app")
		Expect(cacheMgr.IsNamespaceKnown(nsA, nameA, libsveltosv1beta1.ClusterTypeSveltos, "app")).To(BeTrue())
		Expect(cacheMgr.IsNamespaceKnown(nsA, nameB, libsveltosv1beta1.ClusterTypeSveltos, "app")).To(BeFalse())

		cacheMgr.ForgetNamespace(nsA, nameA, libsveltosv1beta1.ClusterTypeSveltos, "app")
		Expect(cacheMgr.IsNamespaceKnown(nsA, nameA, libsveltosv1beta1.ClusterTypeSveltos, "app")).To(BeFalse())
	})

	It("expires cached namespaces after TTL and evicts on RemoveCluster", func() {
		restore := clustercache.SetNamespaceCacheTTLForTest(40 * time.Millisecond)
		defer restore()

		cacheMgr := clustercache.GetManager()
		clusterNS := "ns-ttl-" + randomString()
		clusterName := "cluster-ttl-" + randomString()
		defer cacheMgr.RemoveCluster(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi)

		cacheMgr.MarkNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi, "workloads")
		Expect(cacheMgr.IsNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi, "workloads")).To(BeTrue())

		Eventually(func() bool {
			return cacheMgr.IsNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi, "workloads")
		}, time.Second, 10*time.Millisecond).Should(BeFalse())

		cacheMgr.MarkNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi, "workloads")
		Expect(cacheMgr.IsNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi, "workloads")).To(BeTrue())

		cacheMgr.RemoveCluster(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi)
		Expect(cacheMgr.IsNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeCapi, "workloads")).To(BeFalse())
	})

	It("handles concurrent reads, writes, and evictions safely", func() {
		cacheMgr := clustercache.GetManager()
		clusterNS := "ns-race-" + randomString()
		clusterName := "cluster-race-" + randomString()
		defer cacheMgr.RemoveCluster(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeSveltos)

		const workers = 16
		var wg sync.WaitGroup
		for i := range workers {
			wg.Add(1)
			go func(id int) {
				defer GinkgoRecover()
				defer wg.Done()
				ns := fmt.Sprintf("ns-%d", id)
				for range 20 {
					cacheMgr.MarkNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeSveltos, ns)
					_ = cacheMgr.IsNamespaceKnown(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeSveltos, ns)
					if id%4 == 0 {
						cacheMgr.ForgetNamespace(clusterNS, clusterName, libsveltosv1beta1.ClusterTypeSveltos, ns)
					}
				}
			}(i)
		}
		wg.Wait()
	})
})
