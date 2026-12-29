/*
Copyright 2024. projectsveltos.io. All rights reserved.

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

package v1beta1

import (
	corev1 "k8s.io/api/core/v1"
)

// SelectionPolicy defines how clusters are selected for the consumers of a (Cluster)Set.
// +kubebuilder:validation:Enum=Pack;Spread
type SelectionPolicy string

const (
	// SelectionPolicyPack minimizes the number of clusters used. The (Cluster)Set selects
	// MaxReplicas clusters once and every consumer is deployed to those same clusters.
	SelectionPolicyPack SelectionPolicy = "Pack"

	// SelectionPolicySpread distributes consumers uniformly across all the healthy matching
	// clusters. Each consumer gets MaxReplicas clusters, picking the least loaded ones first.
	SelectionPolicySpread SelectionPolicy = "Spread"
)

type Spec struct {
	// ClusterSelector identifies clusters to associate to
	// +optional
	ClusterSelector Selector `json:"clusterSelector,omitempty"`

	// ClusterRefs identifies clusters to associate to.
	// +optional
	ClusterRefs []corev1.ObjectReference `json:"clusterRefs,omitempty"`

	// MaxReplicas specifies the maximum number of clusters to be selected
	// from the pool matching the clusterSelector.
	// When SelectionPolicy is Pack, it is the size of the single selection shared by all
	// consumers. When SelectionPolicy is Spread, it is the number of clusters assigned to
	// each consumer, picked from the whole pool.
	MaxReplicas int `json:"maxReplicas,omitempty"`

	// SelectionPolicy defines how clusters are selected for the consumers (ClusterProfiles,
	// Profiles) referencing this (Cluster)Set.
	// Pack (default) selects MaxReplicas clusters once: every consumer is deployed to the
	// same clusters, so the fewest possible clusters are used.
	// Spread distributes consumers uniformly across all the healthy matching clusters.
	// A consumer keeps its clusters for as long as they are healthy and matching; nothing
	// is rebalanced when a new cluster appears.
	// EventTrigger can only reference a ClusterSet with the Pack policy.
	// This field is immutable.
	// +kubebuilder:default:=Pack
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="selectionPolicy is immutable"
	// +optional
	SelectionPolicy SelectionPolicy `json:"selectionPolicy,omitempty"`

	// RestrictToAccessibleClusters, when set to true and the ServiceAccount labels
	// (projectsveltos.io/serviceaccount-name and projectsveltos.io/serviceaccount-namespace) are set,
	// makes Sveltos first find all the matching clusters, then discard the ones the ServiceAccount
	// is not allowed to get (Kubernetes RBAC, evaluated in the management cluster).
	// If the ServiceAccount labels are not set (or are empty), no cluster is selected.
	// Changes to the permissions of the ServiceAccount are detected when the (Cluster)Set is
	// periodically re-evaluated, not immediately.
	// +kubebuilder:default:=false
	// +optional
	RestrictToAccessibleClusters bool `json:"restrictToAccessibleClusters,omitempty"`
}
