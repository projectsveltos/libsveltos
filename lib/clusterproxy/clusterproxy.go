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

package clusterproxy

import (
	"context"
	"fmt"
	"os"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/util/conditions"
	utilkubeconfig "sigs.k8s.io/cluster-api/util/kubeconfig"
	"sigs.k8s.io/controller-runtime/pkg/client"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	logs "github.com/projectsveltos/libsveltos/lib/logsettings"
)

const (
	//nolint: gosec // CAPI secret postfix
	capiKubeconfigSecretNamePostfix = "-kubeconfig"

	//nolint: gosec // Sveltos secret postfix
	sveltosKubeconfigSecretNamePostfix = "-sveltos-kubeconfig"
)

// GetCAPIKubernetesRestConfig returns rest.Config for a CAPI Cluster clusterNamespace/clusterName
// c is the client to access management cluster
func GetCAPIKubernetesRestConfig(ctx context.Context, logger logr.Logger, c client.Client,
	clusterNamespace, clusterName string) (*rest.Config, error) {

	kubeconfigContent, err := GetCAPISecretData(ctx, logger, c, clusterNamespace, clusterName)
	if err != nil {
		return nil, err
	}

	config, err := restConfigFromKubeconfig(kubeconfigContent)
	if err != nil {
		logger.Error(err, "failed to build rest config from kubeconfig")
		return nil, err
	}

	applyRestConfigLimits(config)

	return config, nil
}

// GetCAPIKubernetesClient returns a client to access CAPI Cluster clusterNamespace/clusterName
// c is the client to access management cluster
func GetCAPIKubernetesClient(ctx context.Context, logger logr.Logger, c client.Client,
	s *runtime.Scheme, clusterNamespace, clusterName string) (client.Client, error) {

	config, err := GetCAPIKubernetesRestConfig(ctx, logger, c, clusterNamespace, clusterName)
	if err != nil {
		return nil, err
	}
	logger.V(logs.LogVerbose).Info("return new client")
	return client.New(config, client.Options{Scheme: s})
}

// GetCAPISecretData verifies Cluster exists and returns the content of secret containing
// the kubeconfig for CAPI cluster
func GetCAPISecretData(ctx context.Context, logger logr.Logger, c client.Client,
	clusterNamespace, clusterName string) ([]byte, error) {

	logger.WithValues("namespace", clusterNamespace, "cluster", clusterName)
	logger.V(logs.LogVerbose).Info("Get secret")
	key := client.ObjectKey{
		Namespace: clusterNamespace,
		Name:      clusterName,
	}

	cluster := clusterv1.Cluster{}
	if err := c.Get(ctx, key, &cluster); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("Cluster does not exist")
			return nil, errors.Wrap(err,
				fmt.Sprintf("Cluster %s/%s does not exist",
					clusterNamespace,
					clusterName,
				))
		}
		return nil, err
	}

	return utilkubeconfig.FromSecret(ctx, c, key)
}

// GetSveltosKubernetesRestConfig returns rest.Config for a Sveltos Cluster clusterNamespace/clusterName
// c is the client to access management cluster
func GetSveltosKubernetesRestConfig(ctx context.Context, logger logr.Logger, c client.Client,
	clusterNamespace, clusterName string) (*rest.Config, error) {

	cluster := &libsveltosv1beta1.SveltosCluster{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: clusterNamespace, Name: clusterName}, cluster); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("SveltosCluster does not exist")
			return nil, errors.Wrap(err,
				fmt.Sprintf("SveltosCluster %s/%s does not exist", clusterNamespace, clusterName))
		}
		return nil, err
	}

	if cluster.Spec.WorkloadIdentity != nil {
		return getWorkloadIdentityRestConfig(ctx, c, clusterNamespace, clusterName,
			cluster.Spec.WorkloadIdentity, logger)
	}

	if cluster.Spec.PullMode {
		return nil, nil
	}

	kubeconfigContent, err := GetSveltosSecretData(ctx, logger, c, clusterNamespace, clusterName)
	if err != nil {
		return nil, err
	}

	config, err := restConfigFromKubeconfig(kubeconfigContent)
	if err != nil {
		logger.Error(err, "failed to build rest config from kubeconfig")
		return nil, err
	}

	applyRestConfigLimits(config)

	return config, nil
}

// GetSveltosKubernetesClient returns a client to access Sveltos Cluster clusterNamespace/clusterName
// c is the client to access management cluster
func GetSveltosKubernetesClient(ctx context.Context, logger logr.Logger, c client.Client,
	s *runtime.Scheme, clusterNamespace, clusterName string) (client.Client, error) {

	config, err := GetSveltosKubernetesRestConfig(ctx, logger, c, clusterNamespace, clusterName)
	if err != nil {
		return nil, err
	}
	logger.V(logs.LogVerbose).Info("return new client")
	return client.New(config, client.Options{Scheme: s})
}

// GetSveltosSecretNameAndKey returns the name of the Secret containing the Kubeconfig
// for the SveltosCluster. If a key is specified, returns the name of the key to use.
func GetSveltosSecretNameAndKey(ctx context.Context, logger logr.Logger, c client.Client,
	clusterNamespace, clusterName string) (secretName, secretkey string, err error) {

	logger.WithValues("namespace", clusterNamespace, "cluster", clusterName)
	logger.V(logs.LogVerbose).Info("Get secret name")
	key := client.ObjectKey{
		Namespace: clusterNamespace,
		Name:      clusterName,
	}

	cluster := libsveltosv1beta1.SveltosCluster{}
	if err := c.Get(ctx, key, &cluster); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("SveltosCluster does not exist")
			return "", "", errors.Wrap(err,
				fmt.Sprintf("SveltosCluster %s/%s does not exist",
					clusterNamespace,
					clusterName,
				))
		}
		return "", "", err
	}

	secretName = cluster.Spec.KubeconfigName
	if secretName == "" {
		secretName = fmt.Sprintf("%s%s", cluster.Name, sveltosKubeconfigSecretNamePostfix)
	}

	return secretName, cluster.Spec.KubeconfigKeyName, nil
}

// GetSveltosSecretData verifies Cluster exists and returns the content of secret containing
// the kubeconfig for Sveltos cluster.
func GetSveltosSecretData(ctx context.Context, logger logr.Logger, c client.Client,
	clusterNamespace, clusterName string) ([]byte, error) {

	logger.WithValues("namespace", clusterNamespace, "cluster", clusterName)
	logger.V(logs.LogVerbose).Info("Get secret")
	secretName, secretKey, err := GetSveltosSecretNameAndKey(ctx, logger, c, clusterNamespace, clusterName)
	if err != nil {
		return nil, err
	}

	data, err := getSecretData(ctx, logger, c, clusterNamespace, secretName, secretKey)
	return data, err
}

// UpdateSveltosSecretData updates the content of the secret containing the
// the kubeconfig for Sveltos cluster
func UpdateSveltosSecretData(ctx context.Context, logger logr.Logger, c client.Client,
	clusterNamespace, clusterName, kubeconfig, kubeconfigKey string) error {

	logger.WithValues("namespace", clusterNamespace, "cluster", clusterName)
	logger.V(logs.LogVerbose).Info("Get secret")
	key := client.ObjectKey{
		Namespace: clusterNamespace,
		Name:      clusterName,
	}

	cluster := libsveltosv1beta1.SveltosCluster{}
	if err := c.Get(ctx, key, &cluster); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("SveltosCluster does not exist")
			return errors.Wrap(err,
				fmt.Sprintf("SveltosCluster %s/%s does not exist",
					clusterNamespace,
					clusterName,
				))
		}
		return err
	}

	secretName := cluster.Spec.KubeconfigName
	if secretName == "" {
		secretName = fmt.Sprintf("%s%s", cluster.Name, sveltosKubeconfigSecretNamePostfix)
	}

	secret := &corev1.Secret{}
	secretKey := client.ObjectKey{
		Namespace: clusterNamespace,
		Name:      secretName,
	}

	if err := c.Get(ctx, secretKey, secret); err != nil {
		logger.Error(err, "failed to get secret")
		return errors.Wrap(err,
			fmt.Sprintf("Failed to get secret %s/%s",
				clusterNamespace, secretName))
	}

	if secret.Data == nil {
		secret.Data = map[string][]byte{}
	}
	secret.Data[kubeconfigKey] = []byte(kubeconfig)

	return c.Update(ctx, secret)
}

// IsClusterInPullMode returns true if cluster is in pull mode
func IsClusterInPullMode(ctx context.Context, c client.Client, clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType, logger logr.Logger) (bool, error) {

	if clusterType == libsveltosv1beta1.ClusterTypeSveltos {
		sveltosCluster := &libsveltosv1beta1.SveltosCluster{}
		err := c.Get(ctx, types.NamespacedName{Namespace: clusterNamespace, Name: clusterName}, sveltosCluster)
		if err != nil {
			logger.Info(fmt.Sprintf("Failed to get SveltosCluster %v", err))
			return false, err
		}

		return sveltosCluster.Spec.PullMode, nil
	}

	// Only SveltosCluster can be in pull mode
	return false, nil
}

// IsClusterReadyToBeConfigured returns true if cluster is ready to be configured.
// A cluster whose connection is down (SveltosCluster ConnectionStatus, CAPI Cluster RemoteConnectionProbe)
// is not ready to be configured.
func IsClusterReadyToBeConfigured(
	ctx context.Context, c client.Client, cluster *corev1.ObjectReference,
	logger logr.Logger,
) (bool, error) {

	if cluster.Kind == libsveltosv1beta1.SveltosClusterKind {
		return isSveltosClusterReadyToBeConfigured(ctx, c, cluster, logger)
	}

	return isCAPIClusterReadyToBeConfigured(ctx, c, cluster, logger)
}

// isSveltosClusterReadyToBeConfigured returns true if SveltosCluster Status.Ready is set to true
// and the connection from the management cluster to it is not down.
// Status.Ready stays true when the connection goes down, so ConnectionStatus must be checked as well:
// a cluster which cannot be reached cannot be configured.
func isSveltosClusterReadyToBeConfigured(
	ctx context.Context, c client.Client,
	cluster *corev1.ObjectReference, logger logr.Logger,
) (bool, error) {

	sveltosCluster := &libsveltosv1beta1.SveltosCluster{}
	err := c.Get(ctx, types.NamespacedName{Namespace: cluster.Namespace, Name: cluster.Name}, sveltosCluster)
	if err != nil {
		logger.Info(fmt.Sprintf("Failed to get SveltosCluster %v", err))
		return false, err
	}

	return isSveltosClusterStatusReady(sveltosCluster) && !isSveltosClusterConnectionDown(sveltosCluster), nil
}

// isSveltosClusterStatusReady returns true if SveltosCluster Status.Ready is set to true.
// It is what makes a SveltosCluster eligible to match (Cluster)Profiles. It intentionally ignores
// ConnectionStatus: a cluster that cannot be reached for a while must keep matching its profiles,
// otherwise its ClusterSummaries would be deleted and what was deployed withdrawn.
func isSveltosClusterStatusReady(sveltosCluster *libsveltosv1beta1.SveltosCluster) bool {
	return sveltosCluster.Status.Ready
}

// isSveltosClusterConnectionDown returns true if the connection from the management cluster to
// the SveltosCluster is down.
// It is always false for a SveltosCluster in pull mode: the management cluster does not connect to
// it, ConnectionStatus only mirrors the agent heartbeat, and callers already verify that
// (see pullmode.IsAgentTimeoutError).
func isSveltosClusterConnectionDown(sveltosCluster *libsveltosv1beta1.SveltosCluster) bool {
	if sveltosCluster.Spec.PullMode {
		return false
	}

	return sveltosCluster.Status.ConnectionStatus == libsveltosv1beta1.ConnectionDown
}

// isCAPIClusterReadyToBeConfigured checks whether Cluster:
//   - ControlPlaneInitialized condition is set to true on Cluster object or
//     Status.Initialization.ControlPlaneInitialized is set to true, and
//   - the connection from the management cluster to it is not down.
//
// ControlPlaneInitialized is a one way signal and never reverts. RemoteConnectionProbe is
// what tells whether the workload cluster API server can be reached.
func isCAPIClusterReadyToBeConfigured(ctx context.Context, c client.Client,
	cluster *corev1.ObjectReference, logger logr.Logger) (bool, error) {

	capiCluster := &clusterv1.Cluster{}
	err := c.Get(ctx, types.NamespacedName{Namespace: cluster.Namespace, Name: cluster.Name}, capiCluster)
	if err != nil {
		logger.Info(fmt.Sprintf("Failed to get Cluster %v", err))
		return false, err
	}

	return isCAPIClusterReady(capiCluster) && !isCAPIClusterConnectionDown(capiCluster), nil
}

// isCAPIClusterConnectionDown returns true if the Cluster API controller reports it cannot reach the
// workload cluster API server (RemoteConnectionProbe condition is false).
// A missing condition (older Cluster API, or probe not run yet) or an unknown one is not down.
// It is used only to decide whether a cluster can be configured, never to decide whether a cluster
// matches (Cluster)Profiles: a cluster that cannot be reached for a while must keep matching, otherwise
// its ClusterSummaries would be deleted and what was deployed withdrawn (see isSveltosClusterStatusReady).
func isCAPIClusterConnectionDown(capiCluster *clusterv1.Cluster) bool {
	return conditions.IsFalse(capiCluster, clusterv1.ClusterRemoteConnectionProbeCondition)
}

func isCAPIClusterReady(capiCluster *clusterv1.Cluster) bool {
	if conditions.IsTrue(capiCluster, clusterv1.ClusterControlPlaneInitializedCondition) {
		return true
	}

	if capiCluster.Status.Initialization.ControlPlaneInitialized != nil {
		return *capiCluster.Status.Initialization.ControlPlaneInitialized
	}

	return false
}

// CreateKubeconfig creates a temporary file with the Kubeconfig to access CAPI cluster.
//
// Deprecated: building a client from a kubeconfig file makes client-go read any file the kubeconfig
// names (tokenFile, client-key, ...) and run any command it names (exec). This package no longer
// uses it: the rest.Config functions of this package parse and validate the content in memory.
func CreateKubeconfig(logger logr.Logger, kubeconfigContent []byte) (fileName string, closer func(), err error) {
	var tmpfile *os.File
	tmpfile, err = os.CreateTemp("", "kubeconfig")
	if err != nil {
		logger.Error(err, "failed to create temporary file")
		err = errors.Wrap(err, "os.CreateTemp")
		return fileName, closer, err
	}
	defer tmpfile.Close()

	_, err = tmpfile.Write(kubeconfigContent)
	if err != nil {
		logger.Error(err, "failed to write to temporary file")
		err = errors.Wrap(err, "failed to write to temporary file")
		return fileName, closer, err
	}

	fileName = tmpfile.Name()
	closer = func() { os.Remove(tmpfile.Name()) }

	return fileName, closer, err
}

func getSecretData(ctx context.Context, logger logr.Logger, c client.Client,
	clusterNamespace, secretName, secretKey string) ([]byte, error) {

	logger = logger.WithValues("secret", secretName, "key", secretKey)

	secret := &corev1.Secret{}
	key := client.ObjectKey{
		Namespace: clusterNamespace,
		Name:      secretName,
	}

	if err := c.Get(ctx, key, secret); err != nil {
		logger.Error(err, "failed to get secret")
		return nil, errors.Wrap(err,
			fmt.Sprintf("Failed to get secret %s/%s",
				clusterNamespace, secretName))
	}

	if secret.Data == nil {
		return nil, errors.New("data section is empty")
	}

	if secretKey != "" {
		content, ok := secret.Data[secretKey]
		if !ok {
			return nil, errors.New(fmt.Sprintf("data section does not contain key: %s", secretKey))
		}

		return content, nil
	}

	for k, content := range secret.Data {
		logger.V(logs.LogVerbose).Info("Reading secret", "key", k)
		return content, nil
	}

	return nil, nil
}
