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

package predicates

import (
	"reflect"

	"github.com/go-logr/logr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/util/conditions"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	logs "github.com/projectsveltos/libsveltos/lib/logsettings"
	"github.com/projectsveltos/libsveltos/lib/pullmode"
)

type ClusterPredicate struct {
	Logger logr.Logger
}

func (p ClusterPredicate) Create(obj event.TypedCreateEvent[*clusterv1.Cluster]) bool {
	cluster := obj.Object

	log := p.Logger.WithValues("predicate", "createEvent",
		"namespace", cluster.Namespace,
		"cluster", cluster.Name,
	)

	// Only need to trigger a reconcile if the Cluster.Spec.Paused is false
	if cluster.Spec.Paused != nil && !(*cluster.Spec.Paused) {
		log.V(logs.LogVerbose).Info(
			"Cluster is not paused.",
		)
		return true
	}
	log.V(logs.LogVerbose).Info(
		`Cluster did not match expected conditions.`)
	return false
}

func (p ClusterPredicate) Update(obj event.TypedUpdateEvent[*clusterv1.Cluster]) bool {
	newCluster := obj.ObjectNew
	oldCluster := obj.ObjectOld

	log := p.Logger.WithValues("predicate", "updateEvent",
		"namespace", newCluster.Namespace,
		"cluster", newCluster.Name,
	)

	if oldCluster == nil {
		log.V(logs.LogVerbose).Info("Old Cluster is nil. Reconcile (Cluster)Profiles/(Cluster)Set.")
		return true
	}

	// a label change migth change which clusters match which clusterprofile
	if !reflect.DeepEqual(oldCluster.Labels, newCluster.Labels) {
		log.V(logs.LogVerbose).Info(
			"Cluster labels changed.",
		)
		return true
	}

	// if sharding is used, cluster sharding annotation must be copied over ClusterSummary
	if !reflect.DeepEqual(oldCluster.Annotations, newCluster.Annotations) {
		log.V(logs.LogVerbose).Info(
			"Cluster annotations changed.",
		)
		return true
	}

	// return true if Cluster.Spec.Paused has changed from true to false
	if oldCluster.Spec.Paused != nil && *oldCluster.Spec.Paused &&
		newCluster.Spec.Paused != nil && !*newCluster.Spec.Paused {

		log.V(logs.LogVerbose).Info(
			"Cluster was unpaused.")
		return true
	}

	if !conditions.IsTrue(oldCluster, clusterv1.ClusterControlPlaneInitializedCondition) &&
		conditions.IsTrue(newCluster, clusterv1.ClusterControlPlaneInitializedCondition) {

		log.V(logs.LogVerbose).Info(
			"Cluster ControlPlaneInitialized was set.")
		return true
	}

	if !ptr.Deref(oldCluster.Status.Initialization.InfrastructureProvisioned, false) &&
		ptr.Deref(newCluster.Status.Initialization.InfrastructureProvisioned, false) {

		log.V(logs.LogVerbose).Info(
			"Cluster Initialization.InfrastructureProvisioned changed.")
		return true
	}

	if !ptr.Deref(oldCluster.Status.Initialization.ControlPlaneInitialized, false) &&
		ptr.Deref(newCluster.Status.Initialization.ControlPlaneInitialized, false) {

		log.V(logs.LogVerbose).Info(
			"Cluster Initialization.ControlPlaneInitialized changed.")
		return true
	}

	// A cluster whose connection is down is skipped (it cannot be configured). Reprocess as soon as
	// the connection is restored.
	if isCAPIConnectionDown(oldCluster) && !isCAPIConnectionDown(newCluster) {
		log.V(logs.LogVerbose).Info("Cluster connection is not down anymore.")
		return true
	}

	if oldCluster.Status.Phase != string(clusterv1.ClusterPhaseDeleting) &&
		newCluster.Status.Phase == string(clusterv1.ClusterPhaseDeleting) {

		log.V(logs.LogVerbose).Info("Cluster is beng deleted.")
		return true
	}

	// otherwise, return false
	log.V(logs.LogVerbose).Info(
		`Cluster did not match expected conditions.`)
	return false
}

// ClusterSetPredicate predicates for CAPI Cluster used by (Cluster)Set controllers.
// On top of what ClusterPredicate reacts to (including the connection being restored), a (Cluster)Set
// must also react when the connection to a Cluster goes down (RemoteConnectionProbe becomes false):
// a selected cluster which cannot be reached is replaced with another healthy one.
// (Cluster)Profiles and ClusterSummaries must not react to it: a cluster whose connection is down keeps
// matching its profiles, and the next reconciliation would find it still unreachable.
type ClusterSetPredicate struct {
	ClusterPredicate
}

func (p ClusterSetPredicate) Update(obj event.TypedUpdateEvent[*clusterv1.Cluster]) bool {
	if p.ClusterPredicate.Update(obj) {
		return true
	}

	newCluster := obj.ObjectNew
	oldCluster := obj.ObjectOld
	if oldCluster == nil || newCluster == nil {
		return false
	}

	if !isCAPIConnectionDown(oldCluster) && isCAPIConnectionDown(newCluster) {
		p.Logger.WithValues("predicate", "updateEvent",
			"namespace", newCluster.Namespace, "cluster", newCluster.Name).
			V(logs.LogVerbose).Info("Cluster connection is down.")
		return true
	}

	return false
}

// isCAPIConnectionDown returns true if RemoteConnectionProbe is false. A missing or unknown
// condition is not considered down.
func isCAPIConnectionDown(cluster *clusterv1.Cluster) bool {
	return conditions.IsFalse(cluster, clusterv1.ClusterRemoteConnectionProbeCondition)
}

func (p ClusterPredicate) Delete(obj event.TypedDeleteEvent[*clusterv1.Cluster]) bool {
	log := p.Logger.WithValues("predicate", "deleteEvent",
		"namespace", obj.Object.GetNamespace(),
		"cluster", obj.Object.GetName(),
	)
	log.V(logs.LogVerbose).Info(
		"Cluster deleted.")
	return true
}

func (c ClusterPredicate) Generic(obj event.TypedGenericEvent[*clusterv1.Cluster]) bool {
	log := c.Logger.WithValues("predicate", "genericEvent",
		"namespace", obj.Object.GetNamespace(),
		"cluster", obj.Object.GetName(),
	)
	log.V(logs.LogVerbose).Info(
		`Cluster did not match expected conditions. \
				Will not attempt to reconcile associated (Cluster)Profiles/(Cluster)Set.`)
	return false
}

// isConnectionRestored returns true if the connection to the SveltosCluster was down and it is not anymore.
// Status.Ready stays true while the connection is down, so a Status.Ready comparison does not catch it. A
// cluster whose connection is down is not ready to be configured (clusterproxy.IsClusterReadyToBeConfigured):
// reconcile when the connection is back, so what was skipped meanwhile is processed.
func isConnectionRestored(oldCluster, newCluster *libsveltosv1beta1.SveltosCluster) bool {
	return oldCluster.Status.ConnectionStatus == libsveltosv1beta1.ConnectionDown &&
		newCluster.Status.ConnectionStatus != libsveltosv1beta1.ConnectionDown
}

// SveltosClusterPredicates predicates for sveltos Cluster. ClusterProfileReconciler watches sveltos Cluster events
// and react to those by reconciling itself based on following predicates
func SveltosClusterPredicates(logger logr.Logger) predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			newCluster := e.ObjectNew.(*libsveltosv1beta1.SveltosCluster)
			oldCluster := e.ObjectOld.(*libsveltosv1beta1.SveltosCluster)
			log := logger.WithValues("predicate", "updateEvent",
				"namespace", newCluster.Namespace,
				"cluster", newCluster.Name,
			)

			if oldCluster == nil {
				log.V(logs.LogVerbose).Info("Old Cluster is nil. Reconcile (Cluster)Profiles/(Cluster)Set.")
				return true
			}

			// Cluster entering deletion is a metadata-only change (deletionTimestamp), so it
			// would otherwise be missed by the comparisons below. A cluster with a
			// CleanupGracePeriod set stays present-but-deleting for a while, and (Cluster)Profiles/
			// (Cluster)Set need to stop matching it as soon as that starts, not once it is gone.
			if oldCluster.DeletionTimestamp.IsZero() && !newCluster.DeletionTimestamp.IsZero() {
				log.V(logs.LogVerbose).Info(
					"Cluster is now marked for deletion.")
				return true
			}

			// return true if Cluster.Spec.Paused has changed from true to false
			if oldCluster.Spec.Paused && !newCluster.Spec.Paused {
				log.V(logs.LogVerbose).Info(
					"Cluster was unpaused.")
				return true
			}

			if oldCluster.Status.Ready != newCluster.Status.Ready {
				log.V(logs.LogVerbose).Info(
					"Cluster Status.Ready changed.")
				return true
			}

			if isConnectionRestored(oldCluster, newCluster) {
				log.V(logs.LogVerbose).Info("Cluster connection is not down anymore.")
				return true
			}

			// a label change migth change which clusters match which clusterprofile
			if !reflect.DeepEqual(oldCluster.Labels, newCluster.Labels) {
				log.V(logs.LogVerbose).Info(
					"Cluster labels changed.",
				)
				return true
			}

			// if sharding is used, cluster sharding annotation must be copied over ClusterSummary
			if !reflect.DeepEqual(oldCluster.Annotations, newCluster.Annotations) {
				log.V(logs.LogVerbose).Info(
					"Cluster annotations changed.",
				)
				return true
			}

			if pullmode.IsAgentTimeoutError(oldCluster) && !pullmode.IsAgentTimeoutError(newCluster) {
				log.V(logs.LogVerbose).Info(
					"Agent was unhealthy and it is not healthy. .",
				)
				return true
			}

			// otherwise, return false
			log.V(logs.LogVerbose).Info(
				`Cluster did not match expected conditions.  \
				Will not attempt to reconcile associated (Cluster)Profiles/(Cluster)Set.`)
			return false
		},
		CreateFunc: func(e event.CreateEvent) bool {
			cluster := e.Object.(*libsveltosv1beta1.SveltosCluster)
			log := logger.WithValues("predicate", "createEvent",
				"namespace", cluster.Namespace,
				"cluster", cluster.Name,
			)

			// Only need to trigger a reconcile if the Cluster.Spec.Paused is false
			if !cluster.Spec.Paused {
				log.V(logs.LogVerbose).Info(
					"Cluster is not paused.",
				)
				return true
			}
			log.V(logs.LogVerbose).Info(
				`Cluster did not match expected conditions. \
				Will not attempt to reconcile associated (Cluster)Profiles/(Cluster)Set.`)
			return false
		},
		DeleteFunc: func(e event.DeleteEvent) bool {
			log := logger.WithValues("predicate", "deleteEvent",
				"namespace", e.Object.GetNamespace(),
				"cluster", e.Object.GetName(),
			)
			log.V(logs.LogVerbose).Info(
				"Cluster deleted.")
			return true
		},
		GenericFunc: func(e event.GenericEvent) bool {
			log := logger.WithValues("predicate", "genericEvent",
				"namespace", e.Object.GetNamespace(),
				"cluster", e.Object.GetName(),
			)
			log.V(logs.LogVerbose).Info(
				`Cluster did not match expected conditions.`)
			return false
		},
	}
}

// isConnectionLost returns true if the connection to the SveltosCluster was not down and it is now.
func isConnectionLost(oldCluster, newCluster *libsveltosv1beta1.SveltosCluster) bool {
	return oldCluster.Status.ConnectionStatus != libsveltosv1beta1.ConnectionDown &&
		newCluster.Status.ConnectionStatus == libsveltosv1beta1.ConnectionDown
}

// SveltosClusterSetPredicates predicates for sveltos Cluster used by (Cluster)Set controllers.
// On top of what SveltosClusterPredicates reacts to, a (Cluster)Set must also react when the
// connection to a SveltosCluster goes down: a selected cluster which cannot be reached is
// replaced with another healthy one. (Cluster)Profiles must not react to it, as a cluster whose
// connection is down keeps matching its profiles (Status.Ready stays true).
func SveltosClusterSetPredicates(logger logr.Logger) predicate.Funcs {
	funcs := SveltosClusterPredicates(logger)
	sharedUpdateFunc := funcs.UpdateFunc

	funcs.UpdateFunc = func(e event.UpdateEvent) bool {
		if sharedUpdateFunc(e) {
			return true
		}

		oldCluster, ok := e.ObjectOld.(*libsveltosv1beta1.SveltosCluster)
		if !ok || oldCluster == nil {
			return false
		}
		newCluster, ok := e.ObjectNew.(*libsveltosv1beta1.SveltosCluster)
		if !ok {
			return false
		}

		if isConnectionLost(oldCluster, newCluster) {
			logger.V(logs.LogVerbose).Info("Cluster connection is down.",
				"namespace", newCluster.Namespace, "cluster", newCluster.Name)
			return true
		}

		return false
	}

	return funcs
}
