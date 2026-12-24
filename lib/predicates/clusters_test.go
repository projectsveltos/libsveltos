/*
Copyright 2025. projectsveltos.io. All rights reserved.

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

package predicates_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2/textlogger"
	"sigs.k8s.io/controller-runtime/pkg/event"

	"github.com/projectsveltos/libsveltos/lib/predicates"
	"github.com/projectsveltos/libsveltos/lib/pullmode"

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
)

const (
	pausedAnnotationValue = "true"
	departmentLabelKey    = "department"
	engLabelValue         = "eng"

	probeStillFailingMessage = "still failing"
)

var _ = Describe("ClusterProfile Predicates: SvelotsClusterPredicates", func() {
	var logger logr.Logger
	var cluster *libsveltosv1beta1.SveltosCluster

	BeforeEach(func() {
		logger = textlogger.NewLogger(textlogger.NewConfig())
		cluster = &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      upstreamClusterNamePrefix + randomString(),
				Namespace: namespacePrefix + randomString(),
			},
		}
	})

	It("Create reprocesses when sveltos Cluster is unpaused", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Spec.Paused = false

		e := event.CreateEvent{
			Object: cluster,
		}

		result := clusterPredicate.Create(e)
		Expect(result).To(BeTrue())
	})
	It("Create does not reprocess when sveltos Cluster is paused", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Spec.Paused = true
		cluster.Annotations = map[string]string{clusterv1.PausedAnnotation: pausedAnnotationValue}

		e := event.CreateEvent{
			Object: cluster,
		}

		result := clusterPredicate.Create(e)
		Expect(result).To(BeFalse())
	})
	It("Delete does reprocess ", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		e := event.DeleteEvent{
			Object: cluster,
		}

		result := clusterPredicate.Delete(e)
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when sveltos Cluster paused changes from true to false", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Spec.Paused = false

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}
		oldCluster.Spec.Paused = true
		oldCluster.Annotations = map[string]string{clusterv1.PausedAnnotation: pausedAnnotationValue}

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeTrue())
	})
	It("Update does not reprocess when sveltos Cluster paused changes from false to true", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Spec.Paused = true
		cluster.Annotations = map[string]string{clusterv1.PausedAnnotation: pausedAnnotationValue}
		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}
		oldCluster.Spec.Paused = false
		oldCluster.Annotations = cluster.Annotations

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeFalse())
	})
	It("Update does not reprocess when sveltos Cluster paused has not changed", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Spec.Paused = false
		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}
		oldCluster.Spec.Paused = false

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeFalse())
	})
	It("Update reprocesses when sveltos Cluster labels change", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Labels = map[string]string{departmentLabelKey: engLabelValue}

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
				Labels:    map[string]string{},
			},
		}

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when sveltos Cluster annotation change", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Annotations = map[string]string{libsveltosv1beta1.ShardAnnotation: "shard1"}

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
				Labels:    map[string]string{},
			},
		}

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when sveltos Cluster Status Ready changes", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Status.Ready = true

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
				Labels:    map[string]string{},
			},
			Status: libsveltosv1beta1.SveltosClusterStatus{
				Ready: false,
			},
		}

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when sveltos Cluster connection is not down anymore", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Status.Ready = true
		cluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionHealthy

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
				Labels:    map[string]string{},
			},
			Status: libsveltosv1beta1.SveltosClusterStatus{
				Ready:            true,
				ConnectionStatus: libsveltosv1beta1.ConnectionDown,
			},
		}

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeTrue())
	})
	It("Update does not reprocess when sveltos Cluster connection goes down or its status does not change", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		cluster.Status.Ready = true
		cluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionDown

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
			Status: libsveltosv1beta1.SveltosClusterStatus{
				Ready:            true,
				ConnectionStatus: libsveltosv1beta1.ConnectionHealthy,
			},
		}

		// Healthy -> Down
		result := clusterPredicate.Update(event.UpdateEvent{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())

		// Down -> Down
		oldCluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionDown
		result = clusterPredicate.Update(event.UpdateEvent{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())
	})
	It("SveltosClusterSetPredicates reprocesses when sveltos Cluster connection goes down", func() {
		clusterPredicate := predicates.SveltosClusterSetPredicates(logger)

		cluster.Status.Ready = true
		cluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionDown

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
			Status: libsveltosv1beta1.SveltosClusterStatus{
				Ready:            true,
				ConnectionStatus: libsveltosv1beta1.ConnectionHealthy,
			},
		}

		// Healthy -> Down
		result := clusterPredicate.Update(event.UpdateEvent{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())

		// Empty -> Down
		oldCluster.Status.ConnectionStatus = ""
		result = clusterPredicate.Update(event.UpdateEvent{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("SveltosClusterSetPredicates does not reprocess when sveltos Cluster connection stays down", func() {
		clusterPredicate := predicates.SveltosClusterSetPredicates(logger)

		cluster.Status.Ready = true
		cluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionDown

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
			Status: libsveltosv1beta1.SveltosClusterStatus{
				Ready:            true,
				ConnectionStatus: libsveltosv1beta1.ConnectionDown,
			},
		}

		// Down -> Down
		result := clusterPredicate.Update(event.UpdateEvent{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())
	})
	It("SveltosClusterSetPredicates reprocesses when sveltos Cluster connection is not down anymore", func() {
		clusterPredicate := predicates.SveltosClusterSetPredicates(logger)

		cluster.Status.Ready = true
		cluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionHealthy

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
			Status: libsveltosv1beta1.SveltosClusterStatus{
				Ready:            true,
				ConnectionStatus: libsveltosv1beta1.ConnectionDown,
			},
		}

		result := clusterPredicate.Update(event.UpdateEvent{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when sveltos Cluster starts being deleted", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		now := metav1.Now()
		cluster.DeletionTimestamp = &now

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when agent in sveltos Cluster goes from healthy to healthy", func() {
		clusterPredicate := predicates.SveltosClusterPredicates(logger)

		failureErr := pullmode.AgentHeartbeatTimeoutError{}
		failureMsg := failureErr.Error()

		oldCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}
		oldCluster.Status.FailureMessage = &failureMsg

		e := event.UpdateEvent{
			ObjectNew: cluster,
			ObjectOld: oldCluster,
		}

		result := clusterPredicate.Update(e)
		Expect(result).To(BeTrue())
	})
})

var _ = Describe("ClusterProfile Predicates: ClusterPredicates", func() {
	var logger logr.Logger
	var cluster *clusterv1.Cluster

	BeforeEach(func() {
		logger = textlogger.NewLogger(textlogger.NewConfig())
		cluster = &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      upstreamClusterNamePrefix + randomString(),
				Namespace: namespacePrefix + randomString(),
			},
		}
	})

	It("Create reprocesses when v1Cluster is unpaused", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		paused := false
		cluster.Spec.Paused = &paused

		result := clusterPredicate.Create(event.TypedCreateEvent[*clusterv1.Cluster]{Object: cluster})
		Expect(result).To(BeTrue())
	})
	It("Create does not reprocess when v1Cluster is paused", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		paused := true
		cluster.Spec.Paused = &paused
		cluster.Annotations = map[string]string{clusterv1.PausedAnnotation: pausedAnnotationValue}

		result := clusterPredicate.Create(event.TypedCreateEvent[*clusterv1.Cluster]{Object: cluster})
		Expect(result).To(BeFalse())
	})
	It("Delete does reprocess ", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		result := clusterPredicate.Delete(event.TypedDeleteEvent[*clusterv1.Cluster]{Object: cluster})
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when v1Cluster paused changes from true to false", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		paused := false
		cluster.Spec.Paused = &paused

		oldCluster := &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}

		paused = true
		oldCluster.Spec.Paused = &paused
		oldCluster.Annotations = map[string]string{clusterv1.PausedAnnotation: pausedAnnotationValue}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("Update does not reprocess when v1Cluster paused changes from false to true", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		paused := true
		cluster.Spec.Paused = &paused
		cluster.Annotations = map[string]string{clusterv1.PausedAnnotation: pausedAnnotationValue}
		oldCluster := &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}

		paused = false
		oldCluster.Spec.Paused = &paused
		oldCluster.Annotations = cluster.Annotations

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())
	})
	It("Update does not reprocess when v1Cluster paused has not changed", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		paused := false
		cluster.Spec.Paused = &paused
		oldCluster := &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
			},
		}
		paused = true
		oldCluster.Spec.Paused = &paused

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())
	})
	It("Update reprocesses when v1Cluster labels change", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		cluster.Labels = map[string]string{departmentLabelKey: engLabelValue}

		oldCluster := &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
				Labels:    map[string]string{},
			},
		}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("Update reprocesses when v1Cluster annotation change", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		cluster.Labels = map[string]string{libsveltosv1beta1.ShardAnnotation: "shard-production"}

		oldCluster := &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cluster.Name,
				Namespace: cluster.Namespace,
				Labels:    map[string]string{},
			},
		}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("ClusterPredicate reprocesses when v1Cluster RemoteConnectionProbe is restored", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		oldCluster := cluster.DeepCopy()
		oldCluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse},
		}
		cluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionTrue},
		}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("ClusterPredicate does not reprocess when v1Cluster RemoteConnectionProbe goes false", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		oldCluster := cluster.DeepCopy()
		oldCluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionTrue},
		}
		cluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse},
		}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())
	})
	It("ClusterPredicate does not reprocess when v1Cluster RemoteConnectionProbe stays false", func() {
		clusterPredicate := predicates.ClusterPredicate{Logger: logger}

		oldCluster := cluster.DeepCopy()
		oldCluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse},
		}
		cluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse, Message: probeStillFailingMessage},
		}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())
	})
	It("ClusterSetPredicate reprocesses when v1Cluster RemoteConnectionProbe goes false", func() {
		clusterPredicate := predicates.ClusterSetPredicate{ClusterPredicate: predicates.ClusterPredicate{Logger: logger}}

		oldCluster := cluster.DeepCopy()
		oldCluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionTrue},
		}
		cluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse},
		}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())

		// Condition not present before
		oldCluster.Status.Conditions = nil
		result = clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("ClusterSetPredicate also reprocesses when v1Cluster RemoteConnectionProbe is restored", func() {
		clusterPredicate := predicates.ClusterSetPredicate{ClusterPredicate: predicates.ClusterPredicate{Logger: logger}}

		oldCluster := cluster.DeepCopy()
		oldCluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse},
		}
		cluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionTrue},
		}

		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeTrue())
	})
	It("ClusterSetPredicate does not reprocess when v1Cluster RemoteConnectionProbe does not change", func() {
		clusterPredicate := predicates.ClusterSetPredicate{ClusterPredicate: predicates.ClusterPredicate{Logger: logger}}

		oldCluster := cluster.DeepCopy()
		oldCluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse},
		}
		cluster.Status.Conditions = []metav1.Condition{
			{Type: clusterv1.ClusterRemoteConnectionProbeCondition, Status: metav1.ConditionFalse, Message: probeStillFailingMessage},
		}

		// False -> False
		result := clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())

		// True -> Unknown (neither is down)
		oldCluster.Status.Conditions[0].Status = metav1.ConditionTrue
		cluster.Status.Conditions[0].Status = metav1.ConditionUnknown
		result = clusterPredicate.Update(event.TypedUpdateEvent[*clusterv1.Cluster]{ObjectNew: cluster, ObjectOld: oldCluster})
		Expect(result).To(BeFalse())
	})
})
