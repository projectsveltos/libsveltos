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

package clusterproxy

import (
	"fmt"
	"sort"

	"github.com/pkg/errors"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// restConfigFromKubeconfig builds a rest.Config from the content of a kubeconfig.
//
// The content comes from a Secret, so it may be written by whoever can create Secrets in the
// namespace of a cluster. client-go would honor fields that make the controller read a file of its
// own pod (tokenFile, client-certificate, client-key, certificate-authority) or run a command
// (exec, auth-provider), and send the result to the server named in the kubeconfig. A kubeconfig
// using any of them is refused. Credentials must be embedded in the kubeconfig (token,
// client-certificate-data, client-key-data, certificate-authority-data).
//
// The kubeconfig is parsed in memory: nothing is written to disk.
func restConfigFromKubeconfig(kubeconfigContent []byte) (*rest.Config, error) {
	config, err := clientcmd.Load(kubeconfigContent)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load kubeconfig")
	}

	if err := validateKubeconfig(config); err != nil {
		return nil, err
	}

	clientConfig := clientcmd.NewDefaultClientConfig(*config, &clientcmd.ConfigOverrides{})
	restConfig, err := clientConfig.ClientConfig()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build rest config from kubeconfig")
	}

	return restConfig, nil
}

// validateKubeconfig returns an error if the kubeconfig makes client-go read a local file or run a
// command. Every user and cluster is checked, not only the ones the current context points to.
func validateKubeconfig(config *clientcmdapi.Config) error {
	// Sorted so the error is deterministic when more than one entry is invalid
	for _, name := range sortedKeys(config.AuthInfos) {
		if err := validateAuthInfo(name, config.AuthInfos[name]); err != nil {
			return err
		}
	}

	for _, name := range sortedKeys(config.Clusters) {
		if err := validateCluster(name, config.Clusters[name]); err != nil {
			return err
		}
	}

	return nil
}

func validateAuthInfo(name string, authInfo *clientcmdapi.AuthInfo) error {
	if authInfo == nil {
		return nil
	}

	if authInfo.TokenFile != "" {
		return forbiddenKubeconfigFieldError("user", name, "tokenFile")
	}
	if authInfo.ClientCertificate != "" {
		return forbiddenKubeconfigFieldError("user", name, "client-certificate")
	}
	if authInfo.ClientKey != "" {
		return forbiddenKubeconfigFieldError("user", name, "client-key")
	}
	if authInfo.Exec != nil {
		return forbiddenKubeconfigFieldError("user", name, "exec")
	}
	if authInfo.AuthProvider != nil {
		return forbiddenKubeconfigFieldError("user", name, "auth-provider")
	}

	return nil
}

func validateCluster(name string, cluster *clientcmdapi.Cluster) error {
	if cluster == nil {
		return nil
	}

	if cluster.CertificateAuthority != "" {
		return forbiddenKubeconfigFieldError("cluster", name, "certificate-authority")
	}

	return nil
}

func forbiddenKubeconfigFieldError(kind, name, field string) error {
	return fmt.Errorf("kubeconfig %s %q uses %q, which is not allowed: "+
		"it makes the controller read a local file or run a command; "+
		"embed the credentials in the kubeconfig instead", kind, name, field)
}

func sortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	return keys
}
