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
	"errors"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

const (
	// PolicyTemplateAnnotation is the annotation that must be set on a policy when the
	// policy is a template and needs variable substitution.
	PolicyTemplateAnnotation = "projectsveltos.io/template"

	// PolicyLuaAnnotation is the annotation that must be set on a policy when the
	// policy contains Lua script.
	PolicyLuaAnnotation = "projectsveltos.io/lua"

	// ValidateHealthCheckNameAnnotation carries a ValidateHealth check's Name onto the Job
	// resolved for it. addon-controller sets it when resolving a JobCheck for a pull-mode
	// ConfigurationGroup (see ConfigurationGroupSpec's *CheckJobs fields), since the
	// map[string]string those checks travel in is keyed by the Job's own namespace/name, not
	// the check's Name; sveltos-applier reads it back to build a failure message consistent
	// with the one push-mode's HealthCheckError produces (which includes the check Name).
	ValidateHealthCheckNameAnnotation = "validatehealth.projectsveltos.io/check-name"
)

const (
	// DeployedBySveltosAnnotation is an annotation Sveltos adds to
	// EventSource/HealthCheck/Classifier/ResourceSummary instances deployed
	// by sveltos in managed clusters. Those resources, once deployed in a
	// managed cluster, are evaluated by sveltos services (sveltos-agent and
	// drift-detection-manager) running in the managed cluster
	DeployedBySveltosAnnotation = "projectsveltos.io/deployed-by-sveltos"
)

const (
	// ServiceAccountNameLabel can be set on various Sveltos resources (ClusterProfile/EventSource/...)
	// to indicate which admin (represented by a ServiceAccount) is creating it (service account name).
	// ServiceAccountNameLabel used along with RoleRequest is Sveltos solution for multi tenancy.
	ServiceAccountNameLabel = "projectsveltos.io/serviceaccount-name"

	// ServiceAccountNamespaceLabel can be set on various Sveltos resources (ClusterProfile/EventSource/...)
	// to indicate which admin (represented by a ServiceAccount) is creating it (service account namespace).
	// ServiceAccountNamespaceLabel used along with RoleRequest is Sveltos solution for multi tenancy.
	ServiceAccountNamespaceLabel = "projectsveltos.io/serviceaccount-namespace"

	// ManagedClusterServiceAccountNamespaceAnnotation is set by Sveltos on resources (EventSource/HealthCheck/...)
	// it deploys in a managed cluster on behalf of a tenant admin (see ServiceAccountNameLabel).
	// Its value is the namespace, in that managed cluster, of the ServiceAccount representing the tenant admin.
	// If not set, the Sveltos namespace is assumed.
	ManagedClusterServiceAccountNamespaceAnnotation = "projectsveltos.io/managed-cluster-serviceaccount-namespace"
)

// ReferencedResourceKind is a string representation of allowed kind of resources
// that can be referenced in a ClusterProfile
type ReferencedResourceKind string

// Define the ReferencedResourceKind constants.
const (
	SecretReferencedResourceKind    ReferencedResourceKind = "Secret"
	ConfigMapReferencedResourceKind ReferencedResourceKind = "ConfigMap"
)

const (
	// ClusterProfileSecretType is the only accepted type of secret in resources.
	ClusterProfileSecretType corev1.SecretType = "addons.projectsveltos.io/cluster-profile"
)

var (
	// ErrSecretTypeNotSupported signals that a Secret is not supported.
	ErrSecretTypeNotSupported = errors.New("unsupported secret type")
)

type Selector struct {
	metav1.LabelSelector `json:",inline"`
}

// ToSelector converts ClusterSelector to labels.Selector
func (cs *Selector) ToSelector() (labels.Selector, error) {
	return metav1.LabelSelectorAsSelector(&cs.LabelSelector)
}

// +kubebuilder:validation:Enum:=Provisioning;Provisioned;Failed;FailedNonRetriable;Removing;Removed
type SveltosFeatureStatus string

const (
	// SveltosStatusProvisioning indicates that sveltos feature is being
	// provisioned in the workload cluster
	SveltosStatusProvisioning = SveltosFeatureStatus("Provisioning")

	// SveltosStatusProvisioned indicates that sveltos has been
	// provisioned in the workload cluster
	SveltosStatusProvisioned = SveltosFeatureStatus("Provisioned")

	// SveltosStatusFailed indicates that configuring sveltos feature
	// in the workload cluster failed
	SveltosStatusFailed = SveltosFeatureStatus("Failed")

	// SveltosStatusFailedNonRetriable indicates that configuring sveltos feature
	// in the workload cluster failed with a non retriable error
	SveltosStatusFailedNonRetriable = SveltosFeatureStatus("FailedNonRetriable")

	// SveltosStatusRemoving indicates that sveltos feature is being
	// removed
	SveltosStatusRemoving = SveltosFeatureStatus("Removing")

	// SveltosStatusRemoved indicates that sveltos feature is removed
	SveltosStatusRemoved = SveltosFeatureStatus("Removed")
)

type ClusterInfo struct {
	// Cluster references the Cluster
	Cluster corev1.ObjectReference `json:"cluster"`

	// Hash represents the hash of the resource currently deployed
	// in the Cluster
	Hash []byte `json:"hash"`

	// Status represents the state of the feature in the workload cluster
	// +optional
	Status SveltosFeatureStatus `json:"status,omitempty"`

	// FailureMessage provides more information about the error.
	// +optional
	FailureMessage *string `json:"failureMessage,omitempty"`
}

// Operation specifies
// +kubebuilder:validation:Enum:=Equal;Different;Has;DoesNotHave
type Operation string

const (
	// OperationEqual will verify equality. Corresponds to ==
	OperationEqual = Operation("Equal")

	// OperationDifferent will verify difference. Corresponds to !=
	OperationDifferent = Operation("Different")

	// OperationHas will verify key is present
	OperationHas = Operation("Has")

	// OperationDoesNotHave will verify key is not present
	OperationDoesNotHave = Operation("DoesNotHave")
)

type LabelFilter struct {
	// Key is the label key
	Key string `json:"key"`

	// Operation is the comparison operation
	Operation Operation `json:"operation"`

	// Value is the label value
	// +optional
	Value string `json:"value,omitempty"`
}

// CELRule defines a named CEL rule used in EvaluateCEL.
type CELRule struct {
	// Name is a human-readable identifier for the rule.
	Name string `json:"name"`

	// Rule is the CEL (Common Expression Language) expression to evaluate.
	// It must return a bool
	Rule string `json:"rule"`
}

// ResourceSelector defines what resources are a match
type ResourceSelector struct {
	// Group of the resource deployed in the Cluster.
	Group string `json:"group"`

	// Version of the resource deployed in the Cluster.
	Version string `json:"version"`

	// Kind of the resource deployed in the Cluster.
	// +kubebuilder:validation:MinLength=1
	Kind string `json:"kind"`

	// LabelFilters allows to filter resources based on current labels.
	// +optional
	LabelFilters []LabelFilter `json:"labelFilters,omitempty"`

	// Selector is a standard Kubernetes label selector. Resources are selected
	// if their labels match the selector. This field uses the standard
	// Kubernetes label matching syntax (e.g., {"environment": "production"}).
	// If both LabelFilters and Selector are specified, the requirements from
	// both are logically ANDed.
	// +optional
	Selector *metav1.LabelSelector `json:"selector,omitempty"`

	// Namespace of the resource deployed in the  Cluster.
	// Empty for resources scoped at cluster level.
	// For namespaced resources, an empty string "" indicates all namespaces.
	// +optional
	Namespace string `json:"namespace,omitempty"`

	// Name of the resource deployed in the  Cluster.
	// +optional
	Name string `json:"name,omitempty"`

	// Evaluate contains a function "evaluate" in lua language.
	// The function will be passed one of the object selected based on
	// above criteria.
	// Must return struct with field "matching" representing whether
	// object is a match and an optional "message" field.
	// +optional
	Evaluate string `json:"evaluate,omitempty"`

	// EvaluateCEL contains a list of named CEL (Common Expression Language) rules.
	// Each rule will be evaluated in order against each object selected based on
	// the criteria defined above. Each rule's expression must return a boolean value
	// indicating whether the object is a match.
	//
	// Evaluation stops at the first rule that returns true; subsequent
	// rules will not be evaluated.
	// +optional
	EvaluateCEL []CELRule `json:"evaluateCEL,omitempty"`

	// IncludeDeletingResources indicates whether resources with a non-zero
	// metadata.deletionTimestamp should still be considered for a match.
	// By default, such resources are excluded. Set this to true to react
	// while a resource is being deleted but still exists, for instance to
	// run cleanup logic before it is fully removed.
	// +kubebuilder:default:=false
	// +optional
	IncludeDeletingResources bool `json:"includeDeletingResources,omitempty"`
}

type PatchSelector struct {

	// Version of the API Group to select resources from.
	// Together with Group and Kind it is capable of unambiguously identifying and/or selecting resources.
	// https://github.com/kubernetes/community/blob/master/contributors/design-proposals/api-machinery/api-group.md
	// +optional
	Version string `json:"version,omitempty"`

	// Group is the API group to select resources from.
	// Together with Version and Kind it is capable of unambiguously identifying and/or selecting resources.
	// https://github.com/kubernetes/community/blob/master/contributors/design-proposals/api-machinery/api-group.md
	// +optional
	Group string `json:"group,omitempty"`

	// Kind of the API Group to select resources from.
	// Together with Group and Version it is capable of unambiguously
	// identifying and/or selecting resources.
	// https://github.com/kubernetes/community/blob/master/contributors/design-proposals/api-machinery/api-group.md
	// +optional
	Kind string `json:"kind,omitempty"`

	// Namespace to select resources from.
	// +optional
	Namespace string `json:"namespace,omitempty"`

	// Name to match resources with.
	// +optional
	Name string `json:"name,omitempty"`

	// AnnotationSelector is a string that follows the label selection expression
	// https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/#api
	// It matches with the resource annotations.
	// +optional
	AnnotationSelector string `json:"annotationSelector,omitempty"`

	// LabelSelector is a string that follows the label selection expression
	// https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/#api
	// It matches with the resource labels.
	// +optional
	LabelSelector string `json:"labelSelector,omitempty"`
}

// Patch contains an inline StrategicMerge or JSON6902 patch, and the target the patch should
// be applied to.
type Patch struct {
	// Patch contains an inline StrategicMerge patch or an inline JSON6902 patch with
	// an array of operation objects.
	// These values can be static or leverage Go templates for dynamic customization.
	// When expressed as templates, the values are filled in using information from
	// resources within the management cluster before deployment (Cluster and TemplateResourceRefs)
	// +required
	Patch string `json:"patch"`

	// Target points to the resources that the patch document should be applied to.
	// +optional
	Target *PatchSelector `json:"target,omitempty"`
}

type DriftExclusion struct {
	// Paths is a slice of JSON6902 paths to exclude from configuration drift evaluation.
	// +required
	Paths []string `json:"paths"`

	// Target points to the resources that the paths refers to.
	// +optional
	Target *PatchSelector `json:"target,omitempty"`
}

// +kubebuilder:validation:Enum:=Resources;Helm;Kustomize
type FeatureID string

const (
	// FeatureResources is the identifier for generic Resources feature
	FeatureResources = FeatureID("Resources")

	// FeatureHelm is the identifier for Helm feature
	FeatureHelm = FeatureID("Helm")

	// FeatureKustomize is the identifier for Kustomize feature
	FeatureKustomize = FeatureID("Kustomize")
)

// MetricSource identifies a Prometheus-compatible metrics endpoint.
// The endpoint must be reachable from wherever the check runs:
// in pull mode the agent runs inside the managed cluster, so a plain
// Kubernetes Service URL is sufficient (e.g. http://prometheus.monitoring.svc:9090);
// in push mode the addon-controller runs on the management cluster, so the
// endpoint must be reachable from outside the managed cluster.
type MetricSource struct {
	// URL is the base HTTP(S) address of the Prometheus-compatible endpoint
	// (e.g. http://prometheus.monitoring.svc:9090).
	// +kubebuilder:validation:MinLength=1
	URL string `json:"url"`

	// Path is the HTTP path for Prometheus instant queries.
	// Defaults to /api/v1/query when empty.
	// +optional
	Path string `json:"path,omitempty"`

	// SecretRef optionally references a Secret on the managed cluster containing
	// credentials to authenticate against the endpoint.
	// The Secret namespace and name must both be specified.
	// Supported keys: "token" (bearer token), "username" and "password" (basic auth).
	// +optional
	SecretRef *corev1.SecretReference `json:"secretRef,omitempty"`
}

// MetricQuery binds a PromQL instant-query result to a name the evaluation
// script can reference via the metrics table (e.g. metrics["errorRate"]).
type MetricQuery struct {
	// Name is the key under which the scalar result is available in the script.
	// Must be unique within the ValidateHealth entry.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Query is a PromQL instant-query expression.
	// +kubebuilder:validation:MinLength=1
	Query string `json:"query"`
}

// JobHealthCheck runs a Kubernetes Job in the managed cluster and treats the Job's
// Complete/Failed condition as the health check result, instead of observing
// declarative state already present in the cluster.
type JobHealthCheck struct {
	// JobRef references the Secret/ConfigMap containing the Job manifest to
	// deploy in the managed Cluster as this check.
	JobRef PolicyRef `json:"jobRef"`

	// Timeout is how long to wait for the Job to reach Complete or Failed
	// before treating the check as failed. Defaults to 5 minutes when unset.
	// +optional
	Timeout *metav1.Duration `json:"timeout,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="!has(self.jobCheck) || (!has(self.script) && !has(self.evaluateCEL))",message="jobCheck cannot be set together with script or evaluateCEL"
//
//nolint:lll // kubebuilder marker
type ValidateHealth struct {
	// Name is the name of this check
	Name string `json:"name"`

	// FeatureID is an identifier of the feature (Helm/Kustomize/Resources)
	// This field indicates when to run this check.
	// For instance:
	// - if set to Helm this check will be run after all helm
	// charts specified in the ClusterProfile are deployed.
	// - if set to Resources this check will be run after the content
	// of all the ConfigMaps/Secrets referenced by ClusterProfile in the
	// PolicyRef sections is deployed
	FeatureID FeatureID `json:"featureID"`

	// Group of the resource to fetch in the managed Cluster.
	// Required when Kind is set. Leave empty for metric-only checks.
	// +optional
	Group string `json:"group,omitempty"`

	// Version of the resource to fetch in the managed Cluster.
	// Required when Kind is set. Leave empty for metric-only checks.
	// +optional
	Version string `json:"version,omitempty"`

	// Kind of the resource to fetch in the managed Cluster.
	// Leave empty for metric-only checks.
	// +optional
	Kind string `json:"kind,omitempty"`

	// LabelFilters allows to filter resources based on current labels.
	// +optional
	LabelFilters []LabelFilter `json:"labelFilters,omitempty"`

	// Namespace of the resource to fetch in the managed Cluster.
	// Empty for resources scoped at cluster level.
	// +optional
	Namespace string `json:"namespace,omitempty"`

	// MetricSource identifies the Prometheus-compatible endpoint to query.
	// Required when MetricQueries is set.
	// +optional
	MetricSource *MetricSource `json:"metricSource,omitempty"`

	// MetricQueries lists the PromQL instant queries to execute against
	// MetricSource. Results are injected into the evaluation script as a
	// "metrics" map keyed by each query's Name field, value is the scalar
	// float result. Scripts access results via metrics["<name>"].
	// +optional
	MetricQueries []MetricQuery `json:"metricQueries,omitempty"`

	// Script is a text containing a lua script.
	// Must return struct with field "health"
	// representing whether object is a match (true or false)
	// +optional
	Script string `json:"script,omitempty"`

	// EvaluateCEL contains a list of named CEL (Common Expression Language) rules.
	// Each rule will be evaluated in order against each object selected based on
	// the criteria defined above. Each rule's expression must return a boolean value
	// indicating whether the object is a match.
	//
	// Evaluation stops at the first rule that returns true; subsequent
	// rules will not be evaluated.
	//
	// +optional
	EvaluateCEL []CELRule `json:"evaluateCEL,omitempty"`

	// JobCheck runs a Job in the managed cluster and uses its Complete/Failed
	// outcome as the check result. Mutually exclusive with Script and EvaluateCEL.
	// +optional
	JobCheck *JobHealthCheck `json:"jobCheck,omitempty"`
}

// +kubebuilder:validation:Enum:=Provisioning;Provisioned;Failed;FailedNonRetriable;Removing;Removed;AgentRemoving;Blocked
type FeatureStatus string

const (
	// FeatureStatusProvisioning indicates that feature is being
	// provisioned in the workload cluster
	FeatureStatusProvisioning = FeatureStatus("Provisioning")

	// FeatureStatusProvisioned indicates that feature has being
	// provisioned in the workload cluster
	FeatureStatusProvisioned = FeatureStatus("Provisioned")

	// FeatureStatusFailed indicates that configuring the feature
	// in the workload cluster failed
	FeatureStatusFailed = FeatureStatus("Failed")

	// FeatureStatusFailedNonRetriable indicates that configuring the feature
	// in the workload cluster failed with a non retriable error
	FeatureStatusFailedNonRetriable = FeatureStatus("FailedNonRetriable")

	// FeatureStatusRemoving indicates that feature is being
	// removed
	FeatureStatusRemoving = FeatureStatus("Removing")

	// FeatureStatusAgentRemoving indicates that feature is being
	// removed by agent when in pull mode
	FeatureStatusAgentRemoving = FeatureStatus("AgentRemoving")

	// FeatureStatusRemoved indicates that feature is removed
	FeatureStatusRemoved = FeatureStatus("Removed")

	// FeatureStatusBlocked indicates that removal of this feature is deferred:
	// a dependent ClusterSummary (DependsOn) has not been removed yet, or a
	// successor ClusterSummary (TransitionFrom) has not reached Provisioned yet.
	FeatureStatusBlocked = FeatureStatus("Blocked")
)

type FeatureDeploymentInfo struct {
	// FeatureID is an identifier of the feature whose status is reported
	FeatureID FeatureID `json:"featureID"`

	// DeployedGroupVersionKind contains all GroupVersionKinds deployed in either
	// the workload cluster or the management cluster because of this feature.
	// Each element has format kind.version.group
	// +optional
	DeployedGroupVersionKind []string `json:"deployedGroupVersionKind,omitempty"`
}

type Resource struct {
	// Name of the resource deployed in the Cluster.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Namespace of the resource deployed in the Cluster.
	// Empty for resources scoped at cluster level.
	// +optional
	Namespace string `json:"namespace,omitempty"`

	// Group of the resource deployed in the Cluster.
	Group string `json:"group"`

	// Kind of the resource deployed in the Cluster.
	// +kubebuilder:validation:MinLength=1
	Kind string `json:"kind"`

	// Version of the resource deployed in the Cluster.
	// +kubebuilder:validation:MinLength=1
	Version string `json:"version"`

	// IgnoreForConfigurationDrift indicates to not track resource
	// for configuration drift detection.
	// This field has a meaning only when mode is ContinuousWithDriftDetection
	// +kubebuilder:default:=false
	// +optional
	IgnoreForConfigurationDrift bool `json:"ignoreForConfigurationDrift,omitempty"`

	// LastAppliedTime identifies when this resource was last applied to the cluster.
	// +optional
	LastAppliedTime *metav1.Time `json:"lastAppliedTime,omitempty"`
}

type ResourceReport struct {
	// Resource contains information about Kubernetes Resource
	Resource Resource `json:"resource"`

	// Action represent the type of operation on the Kubernetes resource.
	// +kubebuilder:validation:Enum=No Action;Create;Update;Delete;Conflict;Error
	Action string `json:"action,omitempty"`

	// Message is for any message that needs to added to better
	// explain the action.
	// +optional
	Message string `json:"message,omitempty"`
}

type ResourceAction string

// Define the Action constants.
const (
	NoResourceAction       ResourceAction = "No Action"
	CreateResourceAction   ResourceAction = "Create"
	UpdateResourceAction   ResourceAction = "Update"
	DeleteResourceAction   ResourceAction = "Delete"
	ConflictResourceAction ResourceAction = "Conflict"
	ErrorResourceAction    ResourceAction = "Error"
)
