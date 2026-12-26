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

// ConsumerAssignment lists the clusters assigned to one consumer of a (Cluster)Set
// with the Spread selection policy.
type ConsumerAssignment struct {
	// Kind is the kind of the consumer, for instance ClusterProfile or Profile
	Kind string `json:"kind"`

	// Namespace of the consumer. Empty if the consumer is cluster scoped, for instance a ClusterProfile
	// +optional
	Namespace string `json:"namespace,omitempty"`

	// Name of the consumer
	Name string `json:"name"`

	// ClusterRefs are the clusters assigned to this consumer.
	// An entry with no clusters means the (Cluster)Set processed this consumer and no
	// cluster is available for it. A consumer with no entry has not been processed yet.
	// +optional
	ClusterRefs []corev1.ObjectReference `json:"clusterRefs,omitempty"`
}

// Status defines the observed state of ClusterSet/Set
type Status struct {
	// MatchingClusterRefs reference all the clusters currently matching
	// ClusterSet/Set ClusterSelector
	MatchingClusterRefs []corev1.ObjectReference `json:"matchingClusterRefs,omitempty"`

	// SelectedClusters reference all the cluster currently selected among
	// all the ones matching
	// It is only used when SelectionPolicy is Pack. With Spread it is always empty and
	// ConsumerAssignments is the source of truth.
	SelectedClusterRefs []corev1.ObjectReference `json:"selectedClusterRefs,omitempty"`

	// ConsumerAssignments contains, for each consumer, the clusters assigned to it.
	// It is only used when SelectionPolicy is Spread.
	// +optional
	ConsumerAssignments []ConsumerAssignment `json:"consumerAssignments,omitempty"`
}
