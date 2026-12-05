/*
Copyright 2023. projectsveltos.io. All rights reserved.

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

package roles

import (
	"context"
	"crypto/sha256"
	"fmt"
	"reflect"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/k8s_utils"
)

const (
	clusterNameLabel = "projectsveltos.io/role-cluster"

	serviceAccountNameLabel = "projectsveltos.io/role-service-account-name"

	serviceAccountNamespaceLabel = "projectsveltos.io/role-service-account-namespace"

	key = "kubeconfig"

	roleRequestLabelOK = "ok"
)

// Platform admin can create RoleRequests to grant other admins
// permission in managed cluster.
// When RoleRequest is created, Sveltos deploys ClusterRoles/Roles
// with corresponding ClusterRoleBindings/RoleBindings and ServiceAccounts
// in managed clusters.
// Finally, Kubeconfig for each Cluster/ServiceAccount is taken and stored
// in the management cluster in a Secret.
//
// Here there are utilities to work with those secrets.

// GetSecret returns the secret to be used to store kubeconfig for serviceAccountName
// in cluster. It returns nil if it does not exist yet.
func GetSecret(ctx context.Context, c client.Client,
	clusterNamespace, clusterName, serviceAccountNamespace, serviceAccountName string,
	clusterType libsveltosv1beta1.ClusterType) (*corev1.Secret, error) {

	secretList := &corev1.SecretList{}
	err := c.List(ctx, secretList, getListOptionsForSecret(clusterNamespace, clusterName,
		serviceAccountNamespace, serviceAccountName)...)
	if err != nil {
		return nil, err
	}

	switch len(secretList.Items) {
	case 0:
		return nil, nil
	case 1:
		return &secretList.Items[0], nil
	default:
		return nil, fmt.Errorf("found more than one existing secret for %s in cluster %s/%s",
			serviceAccountName, clusterNamespace, clusterName)
	}
}

// CreateSecret returns the secret to be used to store kubeconfig for serviceAccountNamespace/serviceAccountName
// in cluster. It does create it if it does not exist yet.
// If Secret already exists, updates Data section if necessary (kubeconfig is different)
func CreateSecret(ctx context.Context, c client.Client,
	clusterNamespace, clusterName, serviceAccountNamespace, serviceAccountName string,
	clusterType libsveltosv1beta1.ClusterType, kubeconfig []byte, owner client.Object) (*corev1.Secret, error) {

	secretList := &corev1.SecretList{}
	err := c.List(ctx, secretList, getListOptionsForSecret(clusterNamespace, clusterName,
		serviceAccountNamespace, serviceAccountName)...)
	if err != nil {
		return nil, err
	}

	switch len(secretList.Items) {
	case 0:
		return createSecret(ctx, c, clusterNamespace, clusterName, serviceAccountNamespace,
			serviceAccountName, kubeconfig, owner)
	case 1:
		if shouldUpdate(&secretList.Items[0], kubeconfig, owner) {
			return updateSecret(ctx, c, &secretList.Items[0], kubeconfig, owner)
		}
		return &secretList.Items[0], nil
	default:
		return nil, fmt.Errorf("found more than one existing secret for %s in cluster %s/%s",
			serviceAccountName, clusterNamespace, clusterName)
	}
}

// DeleteSecret finds Secret used to store kubeconfig for serviceAccountNamespace/serviceAccountName in cluster.
// Removes owner as one of the OwnerReferences for secret. If no more OwnerReferences are left, deletes secret.
func DeleteSecret(ctx context.Context, c client.Client,
	clusterNamespace, clusterName, serviceAccountNamespace, serviceAccountName string,
	clusterType libsveltosv1beta1.ClusterType, owner client.Object) error {

	secretList := &corev1.SecretList{}
	err := c.List(ctx, secretList, getListOptionsForSecret(clusterNamespace, clusterName,
		serviceAccountNamespace, serviceAccountName)...)
	if err != nil {
		return nil
	}

	for i := range secretList.Items {
		k8s_utils.RemoveOwnerReference(&secretList.Items[i], owner)

		if len(secretList.Items[i].GetOwnerReferences()) != 0 {
			err = c.Update(ctx, &secretList.Items[i])
			if err != nil {
				return err
			}
			// Other resources are still deploying this very same policy
			continue
		}

		err = c.Delete(ctx, &secretList.Items[i])
		if err != nil {
			return err
		}
	}

	return nil
}

// ListSecretForOwner returns all Secrets created for a specific RoleRequests.
func ListSecretForOwner(ctx context.Context, c client.Client, owner client.Object) ([]corev1.Secret, error) {
	listOption := []client.ListOption{
		client.MatchingLabels{
			libsveltosv1beta1.RoleRequestLabel: roleRequestLabelOK,
		},
	}

	secretList := &corev1.SecretList{}
	err := c.List(ctx, secretList, listOption...)
	if err != nil {
		return nil, err
	}

	results := make([]corev1.Secret, 0)

	for i := range secretList.Items {
		secret := &secretList.Items[i]
		if k8s_utils.IsOwnerReference(secret, owner) {
			results = append(results, *secret)
		}
	}

	return results, nil
}

// ListSecrets returns all Secrets created for RoleRequests.
func ListSecrets(ctx context.Context, c client.Client) ([]corev1.Secret, error) {
	listOption := []client.ListOption{
		client.MatchingLabels{
			libsveltosv1beta1.RoleRequestLabel: roleRequestLabelOK,
		},
	}

	secretList := &corev1.SecretList{}
	err := c.List(ctx, secretList, listOption...)
	if err != nil {
		return nil, err
	}

	results := make([]corev1.Secret, 0)

	for i := range secretList.Items {
		secret := &secretList.Items[i]
		results = append(results, *secret)
	}

	return results, nil
}

// GetKubeconfig returns the kubeconfig for a given serviceAccount in a given cluster.
// Returns nil if kubeconfig is not found. Returns an error if any occurred.
func GetKubeconfig(ctx context.Context, c client.Client,
	clusterNamespace, clusterName, serviceAccountNamespace, serviceAccountName string,
	clusterType libsveltosv1beta1.ClusterType) ([]byte, error) {

	secretList := &corev1.SecretList{}
	err := c.List(ctx, secretList, getListOptionsForSecret(clusterNamespace, clusterName, serviceAccountNamespace, serviceAccountName)...)
	if err != nil {
		return nil, err
	}

	switch len(secretList.Items) {
	case 0:
		return nil, nil
	case 1:
		if secretList.Items[0].Data == nil {
			return nil, nil
		}
		kubeconfig, ok := secretList.Items[0].Data[key]
		if !ok {
			return nil, nil
		}
		return kubeconfig, nil
	default:
		return nil, fmt.Errorf("found more than one existing secret for %s in cluster %s/%s",
			serviceAccountName, clusterNamespace, clusterName)
	}
}

// GetServiceAccountNameInManagedCluster given:
// -namespace
// -name
// of a ServiceAccount in the management cluster that created a Sveltos resource,
// returns the name of the ServiceAccount in the managed cluster.
func GetServiceAccountNameInManagedCluster(namespace, name string) string {
	// A RoleRequest contains the Namespace/Name of the ServiceAccount in the management
	// cluster for which a RoleRequest was issued (request to grant permission in managed clusters).
	// When processing a RoleRequest, Sveltos creates a ServiceAccount in the managed cluster.
	// Such ServiceAccount is created in the namespace.
	// This method returns the name of the ServiceAccount in the managed cluster (name cannot
	// match the one in the management cluster to avoid clashes)
	return fmt.Sprintf("%s--%s", namespace, name)
}

// GetManagedClusterServiceAccountNamespace returns the namespace, in the managed clusters, where the
// ServiceAccount for roleRequest is created. If the RoleRequest does not set one, defaultNamespace
// (the Sveltos namespace) is returned.
func GetManagedClusterServiceAccountNamespace(roleRequest *libsveltosv1beta1.RoleRequest,
	defaultNamespace string) string {

	if roleRequest.Spec.ManagedClusterServiceAccountNamespace != "" {
		return roleRequest.Spec.ManagedClusterServiceAccountNamespace
	}
	return defaultNamespace
}

// GetServiceAccountNamespaceInManagedCluster returns the namespace, in cluster, of the ServiceAccount
// representing the tenant admin serviceAccountNamespace/serviceAccountName (a ServiceAccount in the
// management cluster).
// The namespace is the one of a RoleRequest for that tenant admin which is currently deployed (status is
// Provisioning or Provisioned) in cluster. RoleRequests reporting a failure for cluster, including the ones
// asking for a namespace different from the one already in use, are ignored.
// If multiple RoleRequests are deployed, the oldest one is used.
// If none is deployed, defaultNamespace (the Sveltos namespace) is returned.
func GetServiceAccountNamespaceInManagedCluster(ctx context.Context, c client.Client,
	cluster *corev1.ObjectReference, serviceAccountNamespace, serviceAccountName, defaultNamespace string,
) (string, error) {

	roleRequestList := &libsveltosv1beta1.RoleRequestList{}
	if err := c.List(ctx, roleRequestList); err != nil {
		return "", err
	}

	var oldest *libsveltosv1beta1.RoleRequest
	for i := range roleRequestList.Items {
		rr := &roleRequestList.Items[i]
		if rr.Spec.ServiceAccountNamespace != serviceAccountNamespace ||
			rr.Spec.ServiceAccountName != serviceAccountName {

			continue
		}
		if !isDeployedInCluster(rr, cluster) {
			continue
		}
		if oldest == nil || isOlder(rr, oldest) {
			oldest = rr
		}
	}

	if oldest == nil {
		return defaultNamespace, nil
	}
	return GetManagedClusterServiceAccountNamespace(oldest, defaultNamespace), nil
}

// isDeployedInCluster returns true if roleRequest is being deployed or is deployed in cluster
func isDeployedInCluster(roleRequest *libsveltosv1beta1.RoleRequest, cluster *corev1.ObjectReference) bool {
	for i := range roleRequest.Status.ClusterInfo {
		cInfo := &roleRequest.Status.ClusterInfo[i]
		if cInfo.Cluster.Namespace != cluster.Namespace ||
			cInfo.Cluster.Name != cluster.Name ||
			cInfo.Cluster.APIVersion != cluster.APIVersion ||
			cInfo.Cluster.Kind != cluster.Kind {

			continue
		}
		return cInfo.Status == libsveltosv1beta1.SveltosStatusProvisioning ||
			cInfo.Status == libsveltosv1beta1.SveltosStatusProvisioned
	}
	return false
}

func isOlder(a, b *libsveltosv1beta1.RoleRequest) bool {
	if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
		return a.CreationTimestamp.Before(&b.CreationTimestamp)
	}
	return a.Name < b.Name
}

func getSha256(text string) string {
	h := sha256.New()
	h.Write([]byte(text))
	hash := h.Sum(nil)
	return fmt.Sprintf("%x", hash)
}

func createSecret(ctx context.Context, c client.Client,
	namespace, clusterName, serviceAccountNamespace, serviceAccountName string,
	kubeconfig []byte, ownerReference metav1.Object) (*corev1.Secret, error) {

	var config string
	config += clusterName
	config += serviceAccountNamespace
	config += serviceAccountName
	name := fmt.Sprintf("sveltos-%s", getSha256(config))

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      name,
			Labels: map[string]string{
				clusterNameLabel:                   clusterName,
				serviceAccountNameLabel:            serviceAccountName,
				serviceAccountNamespaceLabel:       serviceAccountNamespace,
				libsveltosv1beta1.RoleRequestLabel: roleRequestLabelOK,
			},
		},
		Data: map[string][]byte{
			key: kubeconfig,
		},
	}

	if err := controllerutil.SetOwnerReference(ownerReference, secret, c.Scheme()); err != nil {
		return nil, err
	}

	if err := c.Create(ctx, secret); err != nil {
		return nil, err
	}

	return secret, nil
}

func getListOptionsForSecret(clusterNamespace, clusterName, serviceAccountNamespace, serviceAccountName string,
) []client.ListOption {

	return []client.ListOption{
		client.InNamespace(clusterNamespace),
		client.MatchingLabels{
			clusterNameLabel:             clusterName,
			serviceAccountNameLabel:      serviceAccountName,
			serviceAccountNamespaceLabel: serviceAccountNamespace,
		},
	}
}

// shouldUpdate returns true if secret needs to be updated, which happens
// when:
// - kubeconfig stored in the secret and the new kubeconfig are different;
// - owner is currently not one of the secret's ownerReferences
func shouldUpdate(secret *corev1.Secret, kubeconfig []byte, owner client.Object) bool {
	if !k8s_utils.IsOwnerReference(secret, owner) {
		return true
	}

	if secret.Data == nil {
		return true
	}

	return !reflect.DeepEqual(secret.Data[key], kubeconfig)
}

// updateSecret updates secret data section
func updateSecret(ctx context.Context, c client.Client, secret *corev1.Secret,
	kubeconfig []byte, owner client.Object) (*corev1.Secret, error) {

	k8s_utils.AddOwnerReference(secret, owner)

	secret.Data = map[string][]byte{
		key: kubeconfig,
	}

	err := c.Update(ctx, secret)
	return secret, err
}
