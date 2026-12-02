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

package clusterproxy_test

import (
	"os"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/clusterproxy"
)

const (
	kubeconfigTestServer = "https://attacker.example.com:6443"
	kubeconfigTestToken  = "inline-token"
	kubeconfigTestName   = "test"

	// the controller's own service account token: what the attack reads
	//nolint:gosec // path of a file, not a credential
	controllerTokenFile = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	secretKey           = "kubeconfig"
)

// newTestKubeconfig returns a kubeconfig with one cluster, one user and one context, using only
// credentials embedded in the kubeconfig. Tests change it to add the field under test.
func newTestKubeconfig() *clientcmdapi.Config {
	config := clientcmdapi.NewConfig()

	config.Clusters[kubeconfigTestName] = &clientcmdapi.Cluster{
		Server:                   kubeconfigTestServer,
		CertificateAuthorityData: []byte("inline-ca"),
	}
	config.AuthInfos[kubeconfigTestName] = &clientcmdapi.AuthInfo{Token: kubeconfigTestToken}
	config.Contexts[kubeconfigTestName] = &clientcmdapi.Context{
		Cluster:  kubeconfigTestName,
		AuthInfo: kubeconfigTestName,
	}
	config.CurrentContext = kubeconfigTestName

	return config
}

func marshalKubeconfig(config *clientcmdapi.Config) []byte {
	data, err := clientcmd.Write(*config)
	Expect(err).To(BeNil())

	return data
}

var _ = Describe("Kubeconfig validation", func() {
	DescribeTable("refuses a kubeconfig that makes the controller read a local file or run a command",
		func(modify func(config *clientcmdapi.Config), field string) {
			config := newTestKubeconfig()
			modify(config)

			restConfig, err := clusterproxy.RestConfigFromKubeconfig(marshalKubeconfig(config))
			Expect(err).ToNot(BeNil())
			Expect(err.Error()).To(ContainSubstring(field))
			Expect(restConfig).To(BeNil())
		},
		Entry("user.tokenFile", func(config *clientcmdapi.Config) {
			config.AuthInfos[kubeconfigTestName].TokenFile = controllerTokenFile
		}, "tokenFile"),
		Entry("user.client-certificate", func(config *clientcmdapi.Config) {
			authInfo := config.AuthInfos[kubeconfigTestName]
			authInfo.ClientCertificate = "/etc/ssl/cert.pem"
			authInfo.ClientKeyData = []byte("inline-key")
		}, "client-certificate"),
		Entry("user.client-key", func(config *clientcmdapi.Config) {
			authInfo := config.AuthInfos[kubeconfigTestName]
			authInfo.ClientCertificateData = []byte("inline-cert")
			authInfo.ClientKey = "/etc/ssl/key.pem"
		}, "client-key"),
		Entry("user.exec", func(config *clientcmdapi.Config) {
			config.AuthInfos[kubeconfigTestName].Exec = &clientcmdapi.ExecConfig{
				APIVersion:      "client.authentication.k8s.io/v1",
				Command:         "/bin/sh",
				InteractiveMode: clientcmdapi.NeverExecInteractiveMode,
			}
		}, "exec"),
		Entry("user.auth-provider", func(config *clientcmdapi.Config) {
			config.AuthInfos[kubeconfigTestName].AuthProvider = &clientcmdapi.AuthProviderConfig{Name: "gcp"}
		}, "auth-provider"),
		Entry("cluster.certificate-authority", func(config *clientcmdapi.Config) {
			cluster := config.Clusters[kubeconfigTestName]
			cluster.CertificateAuthorityData = nil
			cluster.CertificateAuthority = "/etc/ssl/ca.pem"
		}, "certificate-authority"),
	)

	It("refuses a user that the current context does not use", func() {
		config := newTestKubeconfig()
		config.AuthInfos["unused"] = &clientcmdapi.AuthInfo{TokenFile: controllerTokenFile}

		_, err := clusterproxy.RestConfigFromKubeconfig(marshalKubeconfig(config))
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring(`user "unused"`))
	})

	It("refuses content that is not a kubeconfig", func() {
		_, err := clusterproxy.RestConfigFromKubeconfig([]byte("{not: [valid"))
		Expect(err).ToNot(BeNil())
	})

	It("accepts a kubeconfig with credentials embedded in it", func() {
		config := newTestKubeconfig()
		config.AuthInfos[kubeconfigTestName] = &clientcmdapi.AuthInfo{
			ClientCertificateData: []byte("inline-cert"),
			ClientKeyData:         []byte("inline-key"),
		}

		restConfig, err := clusterproxy.RestConfigFromKubeconfig(marshalKubeconfig(config))
		Expect(err).To(BeNil())
		Expect(restConfig.Host).To(Equal(kubeconfigTestServer))
		Expect(restConfig.TLSClientConfig.CAData).To(Equal([]byte("inline-ca")))
		Expect(restConfig.TLSClientConfig.CertData).To(Equal([]byte("inline-cert")))
		Expect(restConfig.TLSClientConfig.KeyData).To(Equal([]byte("inline-key")))
	})

	It("builds the same rest.Config as loading the kubeconfig from a file", func() {
		data := marshalKubeconfig(newTestKubeconfig())

		tmpFile, err := os.CreateTemp("", "kubeconfig")
		Expect(err).To(BeNil())
		defer os.Remove(tmpFile.Name())
		_, err = tmpFile.Write(data)
		Expect(err).To(BeNil())
		Expect(tmpFile.Close()).To(Succeed())

		fromFile, err := clientcmd.BuildConfigFromFlags("", tmpFile.Name())
		Expect(err).To(BeNil())

		fromBytes, err := clusterproxy.RestConfigFromKubeconfig(data)
		Expect(err).To(BeNil())

		Expect(fromBytes.Host).To(Equal(fromFile.Host))
		Expect(fromBytes.BearerToken).To(Equal(fromFile.BearerToken))
		Expect(fromBytes.TLSClientConfig).To(Equal(fromFile.TLSClientConfig))
	})

	It("GetSveltosKubernetesRestConfig refuses a kubeconfig Secret that reads the controller's token", func() {
		const namespace = "tenant-a"

		config := newTestKubeconfig()
		config.AuthInfos[kubeconfigTestName].Token = ""
		config.AuthInfos[kubeconfigTestName].TokenFile = controllerTokenFile

		sveltosCluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: kubeconfigTestName},
		}
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: namespace,
				Name:      kubeconfigTestName + clusterproxy.SveltosKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{secretKey: marshalKubeconfig(config)},
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects([]client.Object{sveltosCluster, secret}...).Build()

		restConfig, err := clusterproxy.GetSveltosKubernetesRestConfig(ctx, logr.Discard(), c, namespace, kubeconfigTestName)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("tokenFile"))
		Expect(restConfig).To(BeNil())
	})
})
